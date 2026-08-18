package images

import (
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/nfnt/resize"

	"lunaspire/src/common/db"
	"lunaspire/src/common/env"
	"lunaspire/src/common/response"
	"lunaspire/src/common/types"
)

const (
	MaxWidth  = 4096
	MaxHeight = 4096
)

func ImageResizeHandler(w http.ResponseWriter, r *http.Request) {
	filename := chi.URLParam(r, "filename")
	if filename == "" {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": "Filename parameter is required",
			"status":  http.StatusBadRequest,
		})
		return
	}

	atIndex := strings.LastIndex(filename, "@")
	if atIndex == -1 {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": "Invalid format, expected {hash}@{width}x{height}.{ext}",
			"status":  http.StatusBadRequest,
		})
		return
	}

	hash := filename[:atIndex]
	dimAndExt := filename[atIndex+1:]

	dotIndex := strings.LastIndex(dimAndExt, ".")
	if dotIndex == -1 {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": "Missing file extension in image request",
			"status":  http.StatusBadRequest,
		})
		return
	}

	dimStr := dimAndExt[:dotIndex]
	extStr := strings.ToLower(dimAndExt[dotIndex+1:])

	dims := strings.Split(strings.ToLower(dimStr), "x")
	if len(dims) != 2 {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": "Invalid dimensions format, expected {width}x{height}",
			"status":  http.StatusBadRequest,
		})
		return
	}

	width, errW := strconv.Atoi(dims[0])
	height, errH := strconv.Atoi(dims[1])
	if errW != nil || errH != nil {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": "Width and height must be integers",
			"status":  http.StatusBadRequest,
		})
		return
	}

	if width < 0 || width > MaxWidth {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": fmt.Sprintf("Width must be between 0 and %d", MaxWidth),
			"status":  http.StatusBadRequest,
		})
		return
	}

	if height < 0 || height > MaxHeight {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": fmt.Sprintf("Height must be between 0 and %d", MaxHeight),
			"status":  http.StatusBadRequest,
		})
		return
	}

	if width == 0 && height == 0 {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": "At least one dimension (width or height) must be greater than 0",
			"status":  http.StatusBadRequest,
		})
		return
	}
	shard1, shard2 := "00", "00"
	if len(hash) >= 4 {
		shard1, shard2 = hash[:2], hash[2:4]
	}

	cacheDir := filepath.Join("public", "cache", shard1, shard2)
	cacheFilename := fmt.Sprintf("%s_%dx%d.%s", hash, width, height, extStr)
	cachePath := filepath.Join(cacheDir, cacheFilename)

	if _, err := os.Stat(cachePath); err == nil {
		serveImageFile(w, r, cachePath, extStr)
		return
	}

	cdnFile, err := db.GetPublicCDNByHash(hash)
	if err != nil || cdnFile == nil {
		msg := "Image not found"
		if env.IsDev() && err != nil {
			msg = err.Error()
		}
		response.JSON(w, http.StatusNotFound, map[string]interface{}{
			"message": msg,
			"status":  http.StatusNotFound,
		})
		return
	}

	if !strings.HasPrefix(cdnFile.Mimetype, "image/") {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{
			"message": "File is not an image",
			"status":  http.StatusBadRequest,
		})
		return
	}

	if _, err := os.Stat(cdnFile.StoragePath); os.IsNotExist(err) {
		response.JSON(w, http.StatusNotFound, map[string]interface{}{
			"message": "Physical image file not found",
			"status":  http.StatusNotFound,
		})
		return
	}

	srcFile, err := os.Open(cdnFile.StoragePath)
	if err != nil {
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{
			"message": "Failed to open original image",
			"status":  http.StatusInternalServerError,
		})
		return
	}
	defer srcFile.Close()

	srcImg, _, err := image.Decode(srcFile)
	if err != nil {
		msg := "Failed to decode image"
		if env.IsDev() {
			msg = err.Error()
		}
		response.JSON(w, http.StatusUnprocessableEntity, map[string]interface{}{
			"message": msg,
			"status":  http.StatusUnprocessableEntity,
		})
		return
	}

	resizedImg := resize.Resize(uint(width), uint(height), srcImg, resize.Bilinear)

	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{
			"message": "Failed to create cache directory",
			"status":  http.StatusInternalServerError,
		})
		return
	}

	outFile, err := os.Create(cachePath)
	if err != nil {
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{
			"message": "Failed to save cached image",
			"status":  http.StatusInternalServerError,
		})
		return
	}

	if extStr == "png" {
		err = png.Encode(outFile, resizedImg)
	} else {
		err = jpeg.Encode(outFile, resizedImg, &jpeg.Options{Quality: 85})
	}
	_ = outFile.Close()

	if err != nil {
		_ = os.Remove(cachePath)
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{
			"message": "Failed to encode image",
			"status":  http.StatusInternalServerError,
		})
		return
	}

	serveImageFile(w, r, cachePath, extStr)
}

func serveImageFile(w http.ResponseWriter, r *http.Request, path, ext string) {
	if ext == "png" {
		w.Header().Set("Content-Type", "image/png")
	} else {
		w.Header().Set("Content-Type", "image/jpeg")
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, path)
}

var Routes = []types.RouteOptions{
	{
		Method:  "GET",
		Path:    "/img/{filename}",
		Handler: ImageResizeHandler,
	},
}
