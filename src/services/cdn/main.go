package cdn

import (
	"context"
	"lunaspire/src/common/response"
	"lunaspire/src/router"
	"net/http"
)

func JWTAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("token")
		if token == "" {
			response.JSON(w, http.StatusUnauthorized, map[string]string{"error": "Token is required"})
			return
		}

		filePath := "tempfilepath, token = " + token

		ctx := context.WithValue(r.Context(), "file_path", filePath)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func DownloadHandler(w http.ResponseWriter, r *http.Request) {
	filePath := r.Context().Value("file_path").(string)
	response.JSON(w, http.StatusOK, map[string]string{"message": "This is the CDN download endpoint.", "file_path": filePath})
}

var Routes = []router.RouteOptions{
	{
		Method:      "GET",
		Path:        "/cdn/download",
		Middlewares: []router.Middleware{JWTAuthMiddleware},
		Handler:     DownloadHandler,
	},
}
