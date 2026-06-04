package cdn

import (
	"fmt"
	"lunaspire/src/common/cas"
	"lunaspire/src/common/db"
	"lunaspire/src/common/env"
	"lunaspire/src/common/response"
	"lunaspire/src/common/types"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func DownloadHandler(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{"message": "Token is required", "status": http.StatusUnauthorized})
		return
	}

	decoded, err := CheckDownloadToken(token)
	if err != nil {
		status := http.StatusUnauthorized
		msg := "Invalid token"
		if env.IsDev() {
			msg = err.Error()
		}
		response.JSON(w, status, map[string]interface{}{"message": msg, "status": status})
		return
	}

	CDNfile, err := db.GetCDNUnscopedByID(decoded.CDNFileId)
	if err != nil {
		status := http.StatusNotFound
		msg := "File record not found"
		if env.IsDev() {
			msg = err.Error()
		}
		response.JSON(w, status, map[string]interface{}{"message": msg, "status": status})
		return
	}

	if CDNfile.DeletedAt.Valid {
		response.JSON(w, http.StatusGone, map[string]interface{}{
			"message": "This file has been deleted",
			"reason":  CDNfile.DeleteReason,
			"status":  http.StatusGone,
		})
		return
	}

	if _, err := os.Stat(CDNfile.StoragePath); os.IsNotExist(err) {
		response.JSON(w, http.StatusNotFound, map[string]interface{}{"message": "Physical file not found", "status": http.StatusNotFound})
		return
	}

	finalName := CDNfile.OriginalName
	if CDNfile.Visibility == "public" {
		ext := filepath.Ext(CDNfile.StoragePath)
		if ext == "" {
			ext = filepath.Ext(CDNfile.OriginalName)
		}
		finalName = fmt.Sprintf("%s%s", CDNfile.Filehash, ext)
	}

	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", finalName))
	if CDNfile.Mimetype != "" {
		w.Header().Set("Content-Type", CDNfile.Mimetype)
	}

	if err := db.IncrementDNCount(CDNfile.ID); err != nil {
		fmt.Printf("Failed to increment download count for ID %d: %v", CDNfile.ID, err)
	}

	http.ServeFile(w, r, CDNfile.StoragePath)
}

func UploadHandler(w http.ResponseWriter, r *http.Request) {

	// SIZE LIMIT
	limitStr := env.Get("FILESIZE_LIMIT", "100")

	limitInt, err := strconv.Atoi(limitStr)
	if err != nil {
		limitInt = 100
	}

	var size_limit int64 = int64(limitInt) << 20 // to MB

	if err := r.ParseMultipartForm(size_limit); err != nil {
		fmt.Println(err)
		if env.IsDev() {
			response.JSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		} else {
			response.JSON(w, http.StatusBadRequest, map[string]interface{}{"message": "File too big or bad request", "status": http.StatusBadRequest})
		}
		return
	}

	// TOKEN DECODING

	token := r.FormValue("token")
	if token == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{"message": "Token is required", "status": http.StatusUnauthorized})
		return
	}

	decoded, err := CheckUploadToken(token)
	if err != nil {
		if env.IsDev() {
			response.JSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		} else {
			response.JSON(w, http.StatusBadRequest, map[string]interface{}{"message": "File too big or bad request", "status": http.StatusBadRequest})
		}
		return
	}

	if decoded.IssuedAt == nil {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{
			"message": "Token must have an 'iat' field",
		})
		return
	}

	var iat int64 = 0
	if decoded.IssuedAt != nil {
		iat = decoded.IssuedAt.Unix()
	}

	token_fingerprint := fmt.Sprintf("%d-%s", iat, decoded.Guard)

	exists, err := db.GetCDNByFingerprint(token_fingerprint)

	if err == nil && exists != nil {
		response.JSON(w, http.StatusConflict, map[string]interface{}{
			"message": "Token already used",
			"status":  http.StatusConflict,
		})
		return
	}

	// READING FILE

	file, handler, err := r.FormFile("file")
	if err != nil {
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{"message": "Error reading file", "status": http.StatusInternalServerError})
		return
	}
	defer file.Close()

	casFile := &cas.CASFile{Content: file, Header: handler, Visibility: decoded.Visibility}

	// IS MIMETYPE ACCEPTABLE
	mimetype, _ := casFile.GetMimetype()
	if decoded.AcceptMimetype != nil {
		pattern := *decoded.AcceptMimetype

		if !isMimeAllowed(mimetype, pattern) {
			response.JSON(w, http.StatusUnsupportedMediaType, map[string]interface{}{"message": "Media is unacceptable", "mimetype": mimetype, "status": http.StatusUnsupportedMediaType})
			return
		}
	}

	// IF HAS IMAGE OPTIONS
	if decoded.ImageOptions != nil {
		if !strings.HasPrefix(mimetype, "image/") {
			response.JSON(w, http.StatusUnsupportedMediaType, map[string]interface{}{
				"message": "Image options provided but file is not an image",
				"status":  http.StatusUnsupportedMediaType,
			})
			return
		}

		if err := ProcessImage(casFile, *decoded.ImageOptions); err != nil {
			msg := "Image processing failed"
			if env.IsDev() {
				msg = err.Error()
			}
			response.JSON(w, http.StatusUnprocessableEntity, map[string]interface{}{
				"message": msg,
				"status":  http.StatusUnprocessableEntity,
			})
			return
		}

		mimetype, _ = casFile.GetMimetype()
	}

	fileHash, _ := casFile.Hash()
	filepath, _, err := casFile.SaveToDisk()
	if err != nil {
		if env.IsDev() {
			response.JSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		} else {
			response.JSON(w, http.StatusBadRequest, map[string]interface{}{"message": "Error when saving file", "status": http.StatusBadRequest})
		}
		return
	}

	newDBEntry := &db.LunaspireCDN{
		ObjectID: decoded.Object, UserID: decoded.User,
		Visibility: decoded.Visibility, OriginalName: handler.Filename,
		Size: handler.Size, StoragePath: filepath, Filehash: fileHash,
		Mimetype: mimetype, TokenFingerprint: token_fingerprint,
	}

	newEntry, err := db.CreateCDN(newDBEntry)

	if err != nil {
		if env.IsDev() {
			response.JSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		} else {
			response.JSON(w, http.StatusInternalServerError, map[string]interface{}{"message": "Database error", "status": http.StatusInternalServerError})
		}
	}

	tokenUnsigned := &UploadConfirmationTokenClaims{
		Guard:     decoded.Guard,
		CDNFileId: newEntry.ID,
	}

	responseToken, _ := SignUploadConfirmationToken(tokenUnsigned)

	finalResponse := map[string]interface{}{
		"confirm_token": responseToken,
		"decoded":       tokenUnsigned,
	}

	if newDBEntry.Visibility == "public" {
		finalResponse["filepath"] = newDBEntry.StoragePath
	}

	response.JSON(w, http.StatusAccepted, finalResponse)
}

func BatchFileInfoHandler(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{"message": "Token is required", "status": 401})
		return
	}

	decoded, err := CheckGetInfoToken(token)
	if err != nil {
		msg := "Invalid token"
		if env.IsDev() {
			msg = err.Error()
		}
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{"message": msg, "status": 401})
		return
	}

	if decoded.SearchField == "" || len(decoded.SearchValues) == 0 {
		response.JSON(w, http.StatusOK, map[string]interface{}{"message": "ok", "status": 200, "info": []interface{}{}})
		return
	}

	allowedSearchFields := map[string]string{
		"id":            "id",
		"filehash":      "filehash",
		"object_id":     "object_id",
		"user_id":       "user_id",
		"original_name": "original_name",
		"mimetype":      "mimetype",
	}

	dbColumn, allowed := allowedSearchFields[strings.TrimSpace(decoded.SearchField)]
	if !allowed {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{"message": "Searching by this field is not allowed", "status": 400})
		return
	}

	var queryValues interface{}

	if dbColumn == "id" {
		var uintIDs []uint
		for _, val := range decoded.SearchValues {
			if id, err := strconv.ParseUint(strings.TrimSpace(val), 10, 64); err == nil {
				uintIDs = append(uintIDs, uint(id))
			}
		}
		if len(uintIDs) == 0 {
			response.JSON(w, http.StatusOK, map[string]interface{}{"message": "ok", "status": 200, "info": []interface{}{}})
			return
		}
		queryValues = uintIDs
	} else {
		queryValues = decoded.SearchValues
	}

	files, err := db.GetCDNUnscopedByField(dbColumn, queryValues)
	if err != nil {
		msg := "Error fetching records"
		if env.IsDev() {
			msg = err.Error()
		}
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{"message": msg, "status": 500})
		return
	}

	var result []map[string]interface{}
	requestedFields := []string{}
	if decoded.Send != "" {
		requestedFields = strings.Split(decoded.Send, ";")
	}

	for _, file := range files {
		allFields := map[string]interface{}{
			"id":            file.ID,
			"downloads":     file.DnCount,
			"object_id":     file.ObjectID,
			"user_id":       file.UserID,
			"mimetype":      file.Mimetype,
			"size":          file.Size,
			"original_name": file.OriginalName,
			"visibility":    file.Visibility,
			"created_at":    file.CreatedAt,
			"deleted_at":    file.DeletedAt,
			"delete_reason": file.DeleteReason,
			"path":          file.StoragePath,
			"hash":          file.Filehash,
		}

		filtered := make(map[string]interface{})
		if len(requestedFields) > 0 {
			for _, field := range requestedFields {
				field = strings.TrimSpace(field)
				if val, ok := allFields[field]; ok {
					filtered[field] = val
				}
			}
		} else {
			for k, v := range allFields {
				filtered[k] = v
			}
		}

		if file.DeletedAt.Valid {
			delete(filtered, "path")
		} else {
			delete(filtered, "deleted_at")
			delete(filtered, "delete_reason")
		}

		if file.Visibility == "private" {
			delete(filtered, "path")
		}

		filtered["id"] = file.ID

		result = append(result, filtered)
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"message": "ok",
		"status":  http.StatusOK,
		"info":    result,
	})
}

func BatchDeleteHandler(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{"message": "Token is required", "status": 401})
		return
	}

	decoded, err := CheckDeleteToken(token)
	if err != nil {
		msg := "Invalid token"
		if env.IsDev() {
			msg = err.Error()
		}
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{"message": msg, "status": 401})
		return
	}

	files, err := db.GetCDNByIDs(decoded.CDNFileIds)
	if err != nil {
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{"message": "Failed to fetch files for deletion", "status": 500})
		return
	}

	var successIDs []uint
	var failedIDs []map[string]interface{}

	for _, file := range files {
		err := db.DeleteFile(file.ID, decoded.Reason)
		if err != nil {
			errmsg := "DB update failed"
			if env.IsDev() {
				errmsg = err.Error()
			}
			failedIDs = append(failedIDs, map[string]interface{}{"id": file.ID, "error": errmsg})
			continue
		}

		err = cas.DeleteFromDisk(file.StoragePath)
		if err != nil {
			fmt.Printf("Warning: physical file not deleted for ID %d: %v\n", file.ID, err)
		}

		successIDs = append(successIDs, file.ID)
	}

	statusCode := http.StatusOK
	if len(failedIDs) > 0 {
		statusCode = http.StatusMultiStatus
	}

	response.JSON(w, statusCode, map[string]interface{}{
		"message": "Batch deletion completed",
		"status":  statusCode,
		"deleted": successIDs,
		"failed":  failedIDs,
	})
}

var Routes = []types.RouteOptions{
	{
		Method:  "GET",
		Path:    "/cdn/download",
		Handler: DownloadHandler,
	},
	{
		Method:  "GET",
		Path:    "/cdn/info",
		Handler: BatchFileInfoHandler,
	},
	{
		Method:  "DELETE",
		Path:    "/cdn/delete",
		Handler: BatchDeleteHandler,
	},
	{
		Method:  "POST",
		Path:    "/cdn/upload",
		Handler: UploadHandler,
	},
}
