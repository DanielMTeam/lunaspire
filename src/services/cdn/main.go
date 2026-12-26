package cdn

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"lunaspire/src/common/cas"
	"lunaspire/src/common/db"
	"lunaspire/src/common/env"
	"lunaspire/src/common/jwt"
	"lunaspire/src/common/response"
	"lunaspire/src/common/types"
	"lunaspire/src/services/images"

	"gorm.io/gorm"
)

const (
	defaultMaxUploadMB = 100
	multipartMemoryCap = int64(8 << 20) // keep at most 8mb in ram before spooling to disk
	multipartOverhead  = int64(1 << 20) // slack for multipart headers and fields
)

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (sr *statusRecorder) WriteHeader(code int) {
	if !sr.wroteHeader {
		sr.status = code
		sr.wroteHeader = true
	}
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(b []byte) (int, error) {
	if !sr.wroteHeader {
		sr.status = http.StatusOK
		sr.wroteHeader = true
	}
	return sr.ResponseWriter.Write(b)
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

func formatContentDisposition(filename string) string {
	disp := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	if disp == "" {
		return "attachment"
	}
	return disp
}

func shouldCountDownload(r *http.Request, status int) bool {
	if status == http.StatusOK {
		return true
	}
	if status == http.StatusPartialContent {
		rng := strings.TrimSpace(r.Header.Get("Range"))
		return strings.HasPrefix(rng, "bytes=0-")
	}
	return false
}

func isDuplicateKeyError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "duplicate key") || strings.Contains(msg, "SQLSTATE 23505") || strings.Contains(msg, "UNIQUE constraint")
}

func sanitizeFilename(name string) string {
	base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if base == "." || base == "/" || base == "" {
		return "file"
	}
	return base
}

func DownloadHandler(w http.ResponseWriter, r *http.Request) {
	token := jwt.ExtractToken(r)
	if token == "" {
		response.Error(w, http.StatusUnauthorized, "Token is required")
		return
	}

	decoded, err := CheckDownloadToken(token)
	if err != nil {
		response.DevError(w, http.StatusUnauthorized, "Invalid token", err)
		return
	}

	CDNfile, err := db.GetCDNUnscopedByID(decoded.CDNFileId)
	if err != nil {
		response.DevError(w, http.StatusNotFound, "File record not found", err)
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

	info, err := os.Stat(CDNfile.StoragePath)
	if err != nil || info.IsDir() {
		response.Error(w, http.StatusNotFound, "Physical file not found")
		return
	}

	finalName := sanitizeFilename(CDNfile.OriginalName)
	if CDNfile.Visibility == cas.VisibilityPublic {
		ext := filepath.Ext(CDNfile.StoragePath)
		if ext == "" {
			ext = filepath.Ext(finalName)
		}
		finalName = fmt.Sprintf("%s%s", CDNfile.Filehash, ext)
	}

	w.Header().Set("Content-Disposition", formatContentDisposition(finalName))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if CDNfile.Mimetype != "" {
		w.Header().Set("Content-Type", CDNfile.Mimetype)
	}

	// clear write deadline so slow clients can finish big downloads
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	http.ServeFile(rec, r, CDNfile.StoragePath)

	if shouldCountDownload(r, rec.status) {
		if err := db.IncrementDNCount(CDNfile.ID); err != nil {
			fmt.Printf("Failed to increment download count for ID %d: %v\n", CDNfile.ID, err)
		}
	}
}

func validateUploadTokenAndReplay(w http.ResponseWriter, token string) (*UploadTokenClaims, string, bool) {
	decoded, err := CheckUploadToken(token)
	if err != nil {
		response.DevError(w, http.StatusUnauthorized, "Invalid token", err)
		return nil, "", false
	}

	if decoded.IssuedAt == nil {
		response.Error(w, http.StatusUnauthorized, "Token must have an 'iat' field")
		return nil, "", false
	}

	if decoded.Visibility == "" {
		decoded.Visibility = cas.VisibilityPrivate
	} else if decoded.Visibility != cas.VisibilityPrivate && decoded.Visibility != cas.VisibilityPublic {
		response.Error(w, http.StatusBadRequest, "Invalid visibility mode")
		return nil, "", false
	}

	tokenFingerprint := fmt.Sprintf("%d-%s", decoded.IssuedAt.Unix(), decoded.Guard)

	exists, err := db.GetCDNByFingerprint(tokenFingerprint)
	if err == nil && exists != nil {
		response.Error(w, http.StatusConflict, "Token already used")
		return nil, "", false
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		response.DevError(w, http.StatusInternalServerError, "Database error", err)
		return nil, "", false
	}

	return decoded, tokenFingerprint, true
}

func UploadHandler(w http.ResponseWriter, r *http.Request) {
	limitStr := env.Get("FILESIZE_LIMIT", strconv.Itoa(defaultMaxUploadMB))
	limitInt, err := strconv.Atoi(limitStr)
	if err != nil || limitInt <= 0 {
		limitInt = defaultMaxUploadMB
	}
	sizeLimit := int64(limitInt) << 20

	// auth before reading the body when token is in header or query
	var decoded *UploadTokenClaims
	var tokenFingerprint string
	if preToken := jwt.ExtractToken(r); preToken != "" {
		var ok bool
		decoded, tokenFingerprint, ok = validateUploadTokenAndReplay(w, preToken)
		if !ok {
			return
		}
	}

	// cap total request body before multipart parsing
	r.Body = http.MaxBytesReader(w, r.Body, sizeLimit+multipartOverhead)

	maxMem := sizeLimit
	if maxMem > multipartMemoryCap {
		maxMem = multipartMemoryCap
	}

	if err := r.ParseMultipartForm(maxMem); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			response.Error(w, http.StatusRequestEntityTooLarge, "File exceeds maximum allowed size")
			return
		}
		response.DevError(w, http.StatusBadRequest, "File too big or bad request", err)
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	// fallback for callers still sending token inside multipart form
	if decoded == nil {
		token := r.FormValue("token")
		if token == "" {
			response.Error(w, http.StatusUnauthorized, "Token is required")
			return
		}
		var ok bool
		decoded, tokenFingerprint, ok = validateUploadTokenAndReplay(w, token)
		if !ok {
			return
		}
	}

	file, handler, err := r.FormFile("file")
	if err != nil {
		response.Error(w, http.StatusBadRequest, "Error reading file")
		return
	}
	defer file.Close()

	if handler.Size > sizeLimit {
		response.Error(w, http.StatusRequestEntityTooLarge, "File exceeds maximum allowed size")
		return
	}

	casFile := &cas.CASFile{Content: file, Header: handler, Visibility: decoded.Visibility}

	// check mimetype against accept pattern
	mimetype, err := casFile.GetMimetype()
	if err != nil {
		response.Error(w, http.StatusBadRequest, "Failed to detect media type")
		return
	}
	if decoded.AcceptMimetype != nil {
		pattern := *decoded.AcceptMimetype

		if !isMimeAllowed(mimetype, pattern) {
			response.JSON(w, http.StatusUnsupportedMediaType, map[string]interface{}{
				"message":  "Media is unacceptable",
				"mimetype": mimetype,
				"status":   http.StatusUnsupportedMediaType,
			})
			return
		}
	}

	if decoded.ImageOptions != nil {
		if !strings.HasPrefix(mimetype, "image/") {
			response.Error(w, http.StatusUnsupportedMediaType, "Image options provided but file is not an image")
			return
		}

		if err := ProcessImage(casFile, *decoded.ImageOptions); err != nil {
			response.DevError(w, http.StatusUnprocessableEntity, "Image processing failed", err)
			return
		}

		mimetype, _ = casFile.GetMimetype()
	}

	fileHash, err := casFile.Hash()
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "Error hashing file")
		return
	}
	savedPath, _, savedSize, err := casFile.SaveToDisk()
	if err != nil {
		response.DevError(w, http.StatusBadRequest, "Error when saving file", err)
		return
	}

	newDBEntry := &db.LunaspireCDN{
		ObjectID:         decoded.Object,
		UserID:           decoded.User,
		Visibility:       decoded.Visibility,
		OriginalName:     sanitizeFilename(handler.Filename),
		Size:             savedSize,
		StoragePath:      savedPath,
		Filehash:         fileHash,
		Mimetype:         mimetype,
		TokenFingerprint: tokenFingerprint,
	}

	newEntry, err := db.CreateCDN(newDBEntry)
	if err != nil {
		// drop the blob only if nothing else references it
		if refs, countErr := db.CountLiveRefsByStoragePath(savedPath); countErr == nil && refs == 0 {
			_ = cas.DeleteFromDisk(savedPath)
		}
		if isDuplicateKeyError(err) {
			response.Error(w, http.StatusConflict, "Token already used")
			return
		}
		response.DevError(w, http.StatusInternalServerError, "Database error", err)
		return
	}

	tokenUnsigned := &UploadConfirmationTokenClaims{
		Guard:     decoded.Guard,
		CDNFileId: newEntry.ID,
	}

	responseToken, err := SignUploadConfirmationToken(tokenUnsigned)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "Failed to sign confirmation token")
		return
	}

	finalResponse := map[string]interface{}{
		"confirm_token": responseToken,
		"decoded":       tokenUnsigned,
	}

	if newEntry.Visibility == cas.VisibilityPublic {
		finalResponse["filepath"] = newEntry.StoragePath
	}

	response.JSON(w, http.StatusAccepted, finalResponse)
}

func BatchFileInfoHandler(w http.ResponseWriter, r *http.Request) {
	token := jwt.ExtractToken(r)
	if token == "" {
		response.Error(w, http.StatusUnauthorized, "Token is required")
		return
	}

	decoded, err := CheckGetInfoToken(token)
	if err != nil {
		response.DevError(w, http.StatusUnauthorized, "Invalid token", err)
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
		response.Error(w, http.StatusBadRequest, "Searching by this field is not allowed")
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
		response.DevError(w, http.StatusInternalServerError, "Error fetching records", err)
		return
	}

	result := make([]map[string]interface{}, 0, len(files))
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

		if file.Visibility != cas.VisibilityPublic {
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
	token := jwt.ExtractToken(r)
	if token == "" {
		response.Error(w, http.StatusUnauthorized, "Token is required")
		return
	}

	decoded, err := CheckDeleteToken(token)
	if err != nil {
		response.DevError(w, http.StatusUnauthorized, "Invalid token", err)
		return
	}

	files, err := db.GetCDNByIDs(decoded.CDNFileIds)
	if err != nil {
		response.Error(w, http.StatusInternalServerError, "Failed to fetch files for deletion")
		return
	}

	var successIDs []uint
	var failedIDs []map[string]interface{}

	for _, file := range files {
		res, err := db.DeleteFile(file.ID, decoded.Reason)
		if err != nil {
			errmsg := "DB update failed"
			if env.IsDev() {
				errmsg = err.Error()
			}
			failedIDs = append(failedIDs, map[string]interface{}{"id": file.ID, "error": errmsg})
			continue
		}

		if res.DeleteBlob && res.StoragePath != "" {
			if err := cas.DeleteFromDisk(res.StoragePath); err != nil {
				fmt.Printf("Warning: physical file not deleted for ID %d: %v\n", file.ID, err)
			}
		}
		if res.DeleteCache && res.Filehash != "" {
			if err := images.RemoveCacheForHash(res.Filehash); err != nil {
				fmt.Printf("Warning: image cache not deleted for ID %d: %v\n", file.ID, err)
			}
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
