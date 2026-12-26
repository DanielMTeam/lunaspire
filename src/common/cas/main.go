package cas

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type CASFile struct {
	Content    multipart.File
	Header     *multipart.FileHeader
	Checksum   string
	Mimetype   string
	Visibility string
}

const (
	VisibilityPublic  = "public"
	VisibilityPrivate = "private"
)

// guards dir creation, rename, and empty-dir cleanup against races
var diskMu sync.Mutex

// allow-list for public/ so sniffed html/xml can't be served inline
var publicExtAllowList = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".jfif": true,
	".png":  true,
	".gif":  true,
	".webp": true,
	".bmp":  true,
	".ico":  true,
}

func IsSafePublicImageExt(ext string) bool {
	return publicExtAllowList[strings.ToLower(ext)]
}

func (c *CASFile) GetMimetype() (string, error) {
	if c.Mimetype != "" {
		return c.Mimetype, nil
	}
	if _, err := c.Content.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	buffer := make([]byte, 512)
	n, _ := io.ReadFull(c.Content, buffer)
	c.Mimetype = http.DetectContentType(buffer[:n])

	_, err := c.Content.Seek(0, io.SeekStart)
	return c.Mimetype, err
}

func (c *CASFile) Hash() (string, error) {
	if c.Checksum != "" {
		return c.Checksum, nil
	}

	if _, err := c.Content.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	hash := sha256.New()
	if _, err := io.Copy(hash, c.Content); err != nil {
		return "", err
	}

	c.Checksum = hex.EncodeToString(hash.Sum(nil))
	return c.Checksum, nil
}

func (c *CASFile) getExtension() string {
	mType, _ := c.GetMimetype()
	ext := ""
	switch strings.ToLower(strings.TrimSpace(mType)) {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/gif":
		ext = ".gif"
	case "image/webp":
		ext = ".webp"
	default:
		exts, _ := mime.ExtensionsByType(mType)
		if len(exts) > 0 {
			ext = strings.ToLower(exts[0])
		} else if c.Header != nil {
			if origExt := strings.ToLower(filepath.Ext(c.Header.Filename)); origExt != "" {
				ext = origExt
			}
		}
	}

	if ext == "" {
		ext = ".bin"
	}

	if c.Visibility == VisibilityPublic && !IsSafePublicImageExt(ext) {
		return ".bin"
	}

	return ext
}

// writes blob atomically and returns path, mimetype, and actual byte size
func (c *CASFile) SaveToDisk() (string, string, int64, error) {
	hash, err := c.Hash()
	if err != nil {
		return "", "", 0, err
	}

	mimetype, err := c.GetMimetype()
	if err != nil {
		return "", "", 0, fmt.Errorf("mimetype fail: %w", err)
	}
	ext := c.getExtension()

	shard1, shard2 := hash[:2], hash[2:4]

	baseDir := "storage"
	if c.Visibility == VisibilityPublic {
		baseDir = "public"
	}
	targetDir := filepath.Join(baseDir, shard1, shard2)
	fullPath := filepath.Join(targetDir, hash+ext)

	// keep the lock only around stat/mkdir/temp creation so slow io.Copy doesn't block everyone
	diskMu.Lock()
	if info, err := os.Stat(fullPath); err == nil {
		diskMu.Unlock()
		return filepath.ToSlash(fullPath), mimetype, info.Size(), nil
	}
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		diskMu.Unlock()
		return "", "", 0, fmt.Errorf("failed to create directory: %w", err)
	}
	tmpFile, err := os.CreateTemp(targetDir, ".upload-*")
	diskMu.Unlock()
	if err != nil {
		return "", "", 0, err
	}

	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			diskMu.Lock()
			_ = os.Remove(tmpPath)
			cleanEmptyDirs(tmpPath)
			diskMu.Unlock()
		}
	}()

	if _, err := c.Content.Seek(0, io.SeekStart); err != nil {
		_ = tmpFile.Close()
		return "", "", 0, err
	}

	written, err := io.Copy(tmpFile, c.Content)
	if err != nil {
		_ = tmpFile.Close()
		return "", "", 0, err
	}
	if err := tmpFile.Close(); err != nil {
		return "", "", 0, err
	}

	diskMu.Lock()
	defer diskMu.Unlock()

	if info, err := os.Stat(fullPath); err == nil {
		return filepath.ToSlash(fullPath), mimetype, info.Size(), nil
	}
	if err := os.Rename(tmpPath, fullPath); err != nil {
		return "", "", 0, err
	}
	cleanupTmp = false

	return filepath.ToSlash(fullPath), mimetype, written, nil
}

func DeleteFromDisk(path string) error {
	diskMu.Lock()
	defer diskMu.Unlock()

	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}

	err := os.Remove(path)
	if err != nil {
		return fmt.Errorf("failed to delete file: %w", err)
	}

	cleanEmptyDirs(path)

	return nil
}

func cleanEmptyDirs(filePath string) {
	dir := filepath.Dir(filePath)
	parent := filepath.Dir(dir)

	if err := os.Remove(dir); err == nil {
		_ = os.Remove(parent)
	}
}
