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

func FileInfoHandler(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{"message": "Token is required", "status": http.StatusUnauthorized})
		return
	}

	decoded, err := CheckGetInfoToken(token)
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

	allFields := map[string]interface{}{
		"id":            CDNfile.ID,
		"downloads":     CDNfile.DnCount,
		"object_id":     CDNfile.ObjectID,
		"user_id":       CDNfile.UserID,
		"mimetype":      CDNfile.Mimetype,
		"size":          CDNfile.Size,
		"original_name": CDNfile.OriginalName,
		"visibility":    CDNfile.Visibility,
		"created_at":    CDNfile.CreatedAt,
		"deleted_at":    CDNfile.DeletedAt,
		"delete_reason": CDNfile.DeleteReason,
		"path":          CDNfile.StoragePath,
	}

	filteredInfo := make(map[string]interface{})

	if decoded.Send != "" {
		requestedFields := strings.Split(decoded.Send, ";")
		for _, field := range requestedFields {
			field = strings.TrimSpace(field)
			if val, ok := allFields[field]; ok {
				filteredInfo[field] = val
			}

		}
	} else {
		// recreating to avoid pointer/reference just in case
		for k, v := range allFields {
			filteredInfo[k] = v
		}
	}

	if CDNfile.DeletedAt.Valid {
		delete(filteredInfo, "path")
	} else {
		delete(filteredInfo, "deleted_at")
		delete(filteredInfo, "delete_reason")
	}

	if CDNfile.Visibility == "private" {
		delete(filteredInfo, "path")
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{"message": "ok", "status": http.StatusOK, "info": filteredInfo})
}

func DeleteFileHandler(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{"message": "Token is required", "status": http.StatusUnauthorized})
		return
	}

	decoded, err := CheckDeleteToken(token)
	if err != nil {
		status := http.StatusUnauthorized
		msg := "Invalid token"
		if env.IsDev() {
			msg = err.Error()
		}
		response.JSON(w, status, map[string]interface{}{"message": msg, "status": status})
		return
	}

	CDNfile, err := db.GetCDNByID(decoded.CDNFileId)
	if err != nil {
		status := http.StatusNotFound
		msg := "File record not found"
		if env.IsDev() {
			msg = err.Error()
		}
		response.JSON(w, status, map[string]interface{}{"message": msg, "status": status})
		return
	}

	if _, err := os.Stat(CDNfile.StoragePath); os.IsNotExist(err) {
		response.JSON(w, http.StatusNotFound, map[string]interface{}{"message": "Physical file not found", "status": http.StatusNotFound})
		return
	}

	err = db.DeleteFile(CDNfile.ID, decoded.Reason)
	if err != nil {
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{"message": "DB deletion failed", "status": 500})
		return
	}

	err = cas.DeleteFromDisk(CDNfile.StoragePath)
	if err != nil {
		fmt.Printf("Warning: physical file not deleted: %v\n", err)
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{
		"message": "File and all its duplicates deleted successfully; Reason appended",
		"status":  http.StatusOK,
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
		Handler: FileInfoHandler,
	},
	{
		Method:  "DELETE",
		Path:    "/cdn/delete",
		Handler: DeleteFileHandler,
	},
	{
		Method:  "POST",
		Path:    "/cdn/upload",
		Handler: UploadHandler,
	},
}
