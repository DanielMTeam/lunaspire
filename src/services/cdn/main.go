package cdn

import (
	"fmt"
	"io"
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

	http.ServeFile(w, r, CDNfile.StoragePath)
}

func UploadHandler(w http.ResponseWriter, r *http.Request) {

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

	if db.IsTokenUsed(iat, decoded.Guard) {
		response.JSON(w, http.StatusConflict, map[string]interface{}{
			"message": "Token already used",
			"status":  http.StatusConflict,
		})
		return
	}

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
	if r.FormValue("mime_type") == "" {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{"message": "Field 'mime_type' is required", "status": http.StatusBadRequest})
		return
	}

	// READING FILE
	file, handler, err := r.FormFile("file")
	if err != nil {
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{"message": "Error reading file", "status": http.StatusInternalServerError})
		return
	}
	defer file.Close()

	// sniffing: detect real mime type (protection against renamed HTML/JS, aka XSS)
	buff := make([]byte, 512)
	n, err := file.Read(buff)
	if err != nil && err != io.EOF {
		fmt.Println("error of read for sniffing:", err)
	}

	if _, err := file.Seek(0, 0); err != nil {
		fmt.Println("file seek error:", err)
	}

	realMime := http.DetectContentType(buff[:n])

	casFile := &cas.CASFile{Content: file, Header: handler, Visibility: decoded.Visibility}

	casFile.SaveToDisk()

	if decoded.AcceptMimetype != nil {
		pattern := *decoded.AcceptMimetype

		if !isMimeAllowed(realMime, pattern) {
			response.JSON(w, http.StatusUnsupportedMediaType, map[string]interface{}{
				"message":  "Media is unacceptable",
				"mimetype": realMime,
				"status":   http.StatusUnsupportedMediaType,
			})
			return
		}
	}

	// IF HAS IMAGE OPTIONS
	if decoded.ImageOptions != nil {
		if !strings.HasPrefix(realMime, "image/") {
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
		// if picture was processed, realMime may have changed
		realMime, _ = casFile.GetMimetype()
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
		Mimetype: realMime, TokenFingerprint: token_fingerprint,
	}

	newEntry, err := db.CreateCDN(newDBEntry)

	if err != nil {
		if env.IsDev() {
			response.JSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		} else {
			response.JSON(w, http.StatusInternalServerError, map[string]interface{}{"message": "Database error", "status": http.StatusInternalServerError})
		}
	}

	db.MarkTokenUsed(iat, decoded.Guard)

	tokenUnsigned := &UploadConfirmationTokenClaims{
		Type:      "cdn-confirm",
		Guard:     decoded.Guard,
		CDNFileId: newEntry.ID,
	}

	responseToken, _ := SignUploadConfirmationToken(tokenUnsigned)

	cleanPath := strings.TrimPrefix(newDBEntry.StoragePath, "public/")
	cleanPath = strings.TrimPrefix(cleanPath, "/")

	finalResponse := map[string]interface{}{
		"confirm_token": responseToken,
		"decoded":       tokenUnsigned,
		"filepath":      cleanPath,
	}

	if newDBEntry.Visibility == "public" {
		finalResponse["filepath"] = newDBEntry.StoragePath
	}

	response.JSON(w, http.StatusAccepted, finalResponse)
}

var Routes = []types.RouteOptions{
	{
		Method:  "GET",
		Path:    "/cdn/download",
		Handler: DownloadHandler,
	},
	{
		Method:  "POST",
		Path:    "/cdn/upload",
		Handler: UploadHandler,
	},
}
