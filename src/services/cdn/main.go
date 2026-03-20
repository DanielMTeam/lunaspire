package cdn

import (
	"fmt"
	"lunaspire/src/common/env"
	"lunaspire/src/common/response"
	"lunaspire/src/router"
	"net/http"
	"strconv"
)

func DownloadHandler(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]string{"error": "Token is required"})
		return
	}

	decoded, err := CheckDownloadToken(token)
	if err != nil {
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{"message": "Invalid token", "status": http.StatusUnauthorized})
		return
	}

	filePath := decoded.FileHash
	response.JSON(w, http.StatusOK, map[string]string{"message": "This is the CDN download endpoint.", "file_path": filePath})
}

func UploadHandler(w http.ResponseWriter, r *http.Request) {

	// SIZE LIMIT
	limitStr := env.Get("FILESIZE_LIMIT", "100")

	limitInt, err := strconv.Atoi(limitStr)
	if err != nil {
		limitInt = 100
	}

	var size_limit int64 = int64(limitInt) << 20 // 100 MB

	if err := r.ParseMultipartForm(size_limit); err != nil {
		response.JSON(w, http.StatusBadRequest, map[string]string{"error": "File too big or bad request"})
		return
	}

	// TOKEN DECODING

	token := r.FormValue("token")
	if token == "" {
		response.JSON(w, http.StatusUnauthorized, map[string]string{"error": "Token is required"})
		return
	}

	decoded, err := CheckUploadToken(token)
	if err != nil {
		// Временно выводим реальную ошибку в консоль сервера
		fmt.Println("JWT Error:", err)
		response.JSON(w, http.StatusUnauthorized, map[string]interface{}{"error": err.Error()})
		return
	}

	// READING FILE

	file, handler, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "Ошибка при чтении файла", http.StatusBadRequest)
		return
	}
	defer file.Close()

	response.JSON(w, http.StatusAccepted, map[string]interface{}{
		"filename": handler.Filename, "filesize": handler.Size,
		"guard": decoded.Guard, "project": decoded.Project, "user": decoded.User,
	})
}

var Routes = []router.RouteOptions{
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
