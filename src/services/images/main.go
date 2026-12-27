package images

import (
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/nfnt/resize"
	_ "golang.org/x/image/webp"

	"lunaspire/src/common/db"
	"lunaspire/src/common/env"
	"lunaspire/src/common/metrics"
	"lunaspire/src/common/response"
	"lunaspire/src/common/types"
)

const (
	MaxWidth                = 4096
	MaxHeight               = 4096
	maxSafeDimension        = 5000
	maxSafePixels           = int64(20_000_000)
	defaultMaxCacheVariants = 32
)

var (
	sha256HexRe = regexp.MustCompile(`^[0-9a-f]{64}$`)
	allowedExts = map[string]bool{
		"jpg":  true,
		"jpeg": true,
		"png":  true,
	}
	resizeSem               = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)))
	maxCacheVariantsPerHash = loadMaxCacheVariants()
)

func loadMaxCacheVariants() int {
	n, err := strconv.Atoi(strings.TrimSpace(env.Get("IMAGE_CACHE_MAX_VARIANTS", strconv.Itoa(defaultMaxCacheVariants))))
	if err != nil || n <= 0 {
		return defaultMaxCacheVariants
	}
	return n
}

func ValidateImageConfig(cfg image.Config) error {
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxSafeDimension || cfg.Height > maxSafeDimension ||
		int64(cfg.Width)*int64(cfg.Height) > maxSafePixels {
		return fmt.Errorf("image too large: %dx%d, max acceptable pixels: %d", cfg.Width, cfg.Height, maxSafePixels)
	}
	return nil
}

func isValidHash(hash string) bool {
	return sha256HexRe.MatchString(hash)
}

func isValidExt(ext string) bool {
	return allowedExts[ext]
}

// deletes all cached resized variants for the given hash
func RemoveCacheForHash(hash string) error {
	if !isValidHash(hash) {
		return nil
	}
	cacheDir := filepath.Join("public", "cache", hash[:2], hash[2:4])
	pattern := filepath.Join(cacheDir, hash+"_*")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return err
	}
	var firstErr error
	for _, m := range matches {
		if err := os.Remove(m); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}
	_ = os.Remove(cacheDir)
	_ = os.Remove(filepath.Dir(cacheDir))
	return firstErr
}

type cachedEntry struct {
	path    string
	modTime time.Time
}

func pruneHashCache(cacheDir, hash string, maxKeep int) {
	if maxKeep <= 0 {
		return
	}
	matches, err := filepath.Glob(filepath.Join(cacheDir, hash+"_*"))
	if err != nil || len(matches) < maxKeep {
		return
	}
	entries := make([]cachedEntry, 0, len(matches))
	for _, m := range matches {
		info, err := os.Stat(m)
		if err != nil || info.IsDir() {
			continue
		}
		entries = append(entries, cachedEntry{path: m, modTime: info.ModTime()})
	}
	if len(entries) < maxKeep {
		return
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].modTime.Before(entries[j].modTime)
	})
	toRemove := len(entries) - maxKeep + 1
	for i := 0; i < toRemove; i++ {
		_ = os.Remove(entries[i].path)
	}
}

func ImageResizeHandler(w http.ResponseWriter, r *http.Request) {
	filename := chi.URLParam(r, "filename")
	if filename == "" {
		response.Error(w, http.StatusBadRequest, "Filename parameter is required")
		return
	}

	atIndex := strings.LastIndex(filename, "@")
	if atIndex == -1 {
		response.Error(w, http.StatusBadRequest, "Invalid format, expected {hash}@{width}x{height}.{ext}")
		return
	}

	hash := filename[:atIndex]
	if !isValidHash(hash) {
		response.Error(w, http.StatusBadRequest, "Invalid image hash")
		return
	}

	dimAndExt := filename[atIndex+1:]
	dotIndex := strings.LastIndex(dimAndExt, ".")
	if dotIndex == -1 {
		response.Error(w, http.StatusBadRequest, "Missing file extension in image request")
		return
	}

	dimStr := dimAndExt[:dotIndex]
	extStr := strings.ToLower(dimAndExt[dotIndex+1:])
	if !isValidExt(extStr) {
		response.Error(w, http.StatusBadRequest, "Unsupported image extension; allowed: jpg, jpeg, png")
		return
	}
	if extStr == "jpeg" {
		extStr = "jpg"
	}

	dims := strings.Split(strings.ToLower(dimStr), "x")
	if len(dims) != 2 {
		response.Error(w, http.StatusBadRequest, "Invalid dimensions format, expected {width}x{height}")
		return
	}

	width, errW := strconv.Atoi(dims[0])
	height, errH := strconv.Atoi(dims[1])
	if errW != nil || errH != nil {
		response.Error(w, http.StatusBadRequest, "Width and height must be integers")
		return
	}

	if width < 0 || width > MaxWidth {
		response.Error(w, http.StatusBadRequest, fmt.Sprintf("Width must be between 0 and %d", MaxWidth))
		return
	}

	if height < 0 || height > MaxHeight {
		response.Error(w, http.StatusBadRequest, fmt.Sprintf("Height must be between 0 and %d", MaxHeight))
		return
	}

	if width == 0 && height == 0 {
		response.Error(w, http.StatusBadRequest, "At least one dimension (width or height) must be greater than 0")
		return
	}

	// check db before serving from cache so deleted images stop being served
	cdnFile, err := db.GetPublicCDNByHash(hash)
	if err != nil || cdnFile == nil {
		response.DevError(w, http.StatusNotFound, "Image not found", err)
		return
	}

	if !strings.HasPrefix(cdnFile.Mimetype, "image/") {
		response.Error(w, http.StatusBadRequest, "File is not an image")
		return
	}

	shard1, shard2 := hash[:2], hash[2:4]
	cacheDir := filepath.Join("public", "cache", shard1, shard2)
	cacheFilename := fmt.Sprintf("%s_%dx%d.%s", hash, width, height, extStr)
	cachePath := filepath.Join(cacheDir, cacheFilename)

	if _, err := os.Stat(cachePath); err == nil {
		metrics.IncImageCacheHit()
		serveImageFile(w, r, cachePath, extStr)
		return
	}

	if _, err := os.Stat(cdnFile.StoragePath); os.IsNotExist(err) {
		response.Error(w, http.StatusNotFound, "Physical image file not found")
		return
	}

	// cap concurrent decodes/resizes so parallel requests don't spike ram
	select {
	case resizeSem <- struct{}{}:
		metrics.AddActiveResizes(1)
		defer func() {
			metrics.AddActiveResizes(-1)
			<-resizeSem
		}()
	case <-r.Context().Done():
		return
	}

	srcFile, err := os.Open(cdnFile.StoragePath)
	if err != nil {
		metrics.IncImageResizeError()
		response.Error(w, http.StatusInternalServerError, "Failed to open original image")
		return
	}
	defer srcFile.Close()

	cfg, _, err := image.DecodeConfig(srcFile)
	if err != nil {
		metrics.IncImageResizeError()
		response.DevError(w, http.StatusUnprocessableEntity, "Failed to decode image header", err)
		return
	}

	if err := ValidateImageConfig(cfg); err != nil {
		metrics.IncImageResizeError()
		response.Error(w, http.StatusUnprocessableEntity, "Image dimensions exceed allowed limits")
		return
	}

	// clamp dimensions to avoid upscaling and collapse oversized requests into one cache entry
	targetW, targetH := width, height
	if targetW > cfg.Width {
		targetW = cfg.Width
	}
	if targetH > cfg.Height {
		targetH = cfg.Height
	}
	if targetW != width || targetH != height {
		cacheFilename = fmt.Sprintf("%s_%dx%d.%s", hash, targetW, targetH, extStr)
		cachePath = filepath.Join(cacheDir, cacheFilename)
		if _, err := os.Stat(cachePath); err == nil {
			metrics.IncImageCacheHit()
			serveImageFile(w, r, cachePath, extStr)
			return
		}
	}

	if _, err := srcFile.Seek(0, 0); err != nil {
		metrics.IncImageResizeError()
		response.Error(w, http.StatusInternalServerError, "Failed to seek original image")
		return
	}

	srcImg, _, err := image.Decode(srcFile)
	if err != nil {
		metrics.IncImageResizeError()
		response.DevError(w, http.StatusUnprocessableEntity, "Failed to decode image", err)
		return
	}

	resizedImg := resize.Resize(uint(targetW), uint(targetH), srcImg, resize.Bilinear)

	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		metrics.IncImageResizeError()
		response.Error(w, http.StatusInternalServerError, "Failed to create cache directory")
		return
	}

	pruneHashCache(cacheDir, hash, maxCacheVariantsPerHash)

	// write to temp file and rename so concurrent readers never see truncated output
	tmpFile, err := os.CreateTemp(cacheDir, ".tmp-*")
	if err != nil {
		metrics.IncImageResizeError()
		response.Error(w, http.StatusInternalServerError, "Failed to save cached image")
		return
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if extStr == "png" {
		err = png.Encode(tmpFile, resizedImg)
	} else {
		err = jpeg.Encode(tmpFile, resizedImg, &jpeg.Options{Quality: 85})
	}
	closeErr := tmpFile.Close()
	if err == nil {
		err = closeErr
	}

	if err != nil {
		metrics.IncImageResizeError()
		response.Error(w, http.StatusInternalServerError, "Failed to encode image")
		return
	}

	if err := os.Rename(tmpPath, cachePath); err != nil {
		metrics.IncImageResizeError()
		response.Error(w, http.StatusInternalServerError, "Failed to finalize cached image")
		return
	}
	cleanupTmp = false

	metrics.IncImageCacheMiss()
	serveImageFile(w, r, cachePath, extStr)
}

func serveImageFile(w http.ResponseWriter, r *http.Request, path, ext string) {
	if ext == "png" {
		w.Header().Set("Content-Type", "image/png")
	} else {
		w.Header().Set("Content-Type", "image/jpeg")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, path)
}

func Stats() types.ResizerStats {
	counters := metrics.GetImageCounters()
	return types.ResizerStats{
		MaxConcurrency:     cap(resizeSem),
		MaxVariantsPerHash: maxCacheVariantsPerHash,
		ActiveWorkers:      counters.ActiveResizes,
		CacheHits:          counters.CacheHits,
		CacheMisses:        counters.CacheMisses,
		ResizeErrors:       counters.ResizeErrors,
	}
}

// ClearAllCache removes all cached resized images and shard directories inside
// public/cache while keeping the root public/cache directory itself intact.
func ClearAllCache() (removedFiles int, freedBytes int64, err error) {
	cacheRoot := filepath.Join("public", "cache")
	info, statErr := os.Stat(cacheRoot)
	if os.IsNotExist(statErr) {
		return 0, 0, nil
	}
	if statErr != nil {
		return 0, 0, statErr
	}
	if !info.IsDir() {
		return 0, 0, fmt.Errorf("cache root is not a directory")
	}

	absRoot, err := filepath.Abs(cacheRoot)
	if err != nil {
		return 0, 0, err
	}

	_ = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || path == absRoot {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			if fi, fiErr := d.Info(); fiErr == nil {
				freedBytes += fi.Size()
				removedFiles++
			}
		}
		return nil
	})

	entries, err := os.ReadDir(absRoot)
	if err != nil {
		return 0, 0, err
	}
	var firstErr error
	for _, entry := range entries {
		target := filepath.Join(absRoot, entry.Name())
		absTarget, absErr := filepath.Abs(target)
		if absErr != nil {
			continue
		}
		rel, relErr := filepath.Rel(absRoot, absTarget)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			continue
		}
		if rmErr := os.RemoveAll(absTarget); rmErr != nil && firstErr == nil {
			firstErr = rmErr
		}
	}
	return removedFiles, freedBytes, firstErr
}

var Routes = []types.RouteOptions{
	{
		Method:  "GET",
		Path:    "/img/{filename}",
		Handler: ImageResizeHandler,
	},
}
