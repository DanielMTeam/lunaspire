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
)

type CASFile struct {
	Content    multipart.File
	Header     *multipart.FileHeader
	checksum   string
	Visibility string
}

const (
	VisibilityPublic  = "public"
	VisibilityPrivate = "private"
)

func (c *CASFile) Hash() (string, error) {
	if c.checksum != "" {
		return c.checksum, nil
	}

	hash := sha256.New()
	if _, err := c.Content.Seek(0, io.SeekStart); err != nil {
		return "", err
	}

	if _, err := io.Copy(hash, c.Content); err != nil {
		return "", err
	}

	c.checksum = hex.EncodeToString(hash.Sum(nil))
	return c.checksum, nil
}

func (c *CASFile) SaveToDisk() (string, string, error) {
	hash, err := c.Hash()
	if err != nil {
		return "", "", err
	}

	if _, err := c.Content.Seek(0, io.SeekStart); err != nil {
		return "", "", err
	}

	buffer := make([]byte, 512)
	n, _ := c.Content.Read(buffer)
	mimetype := http.DetectContentType(buffer[:n])

	if _, err := c.Content.Seek(0, io.SeekStart); err != nil {
		return "", "", err
	}

	exts, _ := mime.ExtensionsByType(mimetype)
	var ext string
	if len(exts) > 0 {
		ext = exts[0]
	} else {
		ext = filepath.Ext(c.Header.Filename)
	}

	if ext == "" {
		ext = ".bin"
	}

	shard1 := hash[:2]
	shard2 := hash[2:4]

	baseDir := "storage"
	if c.Visibility == VisibilityPublic {
		baseDir = "public"
	}
	targetDir := filepath.Join(baseDir, shard1, shard2)

	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return "", "", fmt.Errorf("failed to create directory: %w", err)
	}

	fullPath := filepath.Join(targetDir, hash+ext)

	if _, err := os.Stat(fullPath); err == nil {
		return filepath.ToSlash(fullPath), mimetype, nil
	}

	out, err := os.Create(fullPath)
	if err != nil {
		return "", "", err
	}
	defer out.Close()

	if _, err := c.Content.Seek(0, io.SeekStart); err != nil {
		return "", "", err
	}

	if _, err := io.Copy(out, c.Content); err != nil {
		return "", "", err
	}

	return filepath.ToSlash(fullPath), mimetype, nil
}
