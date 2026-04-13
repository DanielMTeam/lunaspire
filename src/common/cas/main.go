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
	Checksum   string
	Mimetype   string
	Visibility string
}

const (
	VisibilityPublic  = "public"
	VisibilityPrivate = "private"
)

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
	exts, _ := mime.ExtensionsByType(mType)

	if len(exts) > 0 {
		return exts[0]
	}

	if ext := filepath.Ext(c.Header.Filename); ext != "" {
		return ext
	}

	return ".bin"
}

func (c *CASFile) SaveToDisk() (string, string, error) {
	hash, err := c.Hash()
	if err != nil {
		return "", "", err
	}

	mimetype, err := c.GetMimetype()
	if err != nil {
		return "", "", fmt.Errorf("mimetype fail: %w", err)
	}
	ext := c.getExtension()

	shard1, shard2 := hash[:2], hash[2:4]

	baseDir := "storage"
	if c.Visibility == VisibilityPublic {
		baseDir = "public"
	}
	targetDir := filepath.Join(baseDir, shard1, shard2)
	fullPath := filepath.Join(targetDir, hash+ext)

	if _, err := os.Stat(fullPath); err == nil {
		return filepath.ToSlash(fullPath), mimetype, nil
	}

	if err := os.MkdirAll(targetDir, 0755); err != nil {
		return "", "", fmt.Errorf("failed to create directory: %w", err)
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

func DeleteFromDisk(path string) error {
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
