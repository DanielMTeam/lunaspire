package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
)

func SaveCASFile(baseDir string, fileStream io.Reader) (string, error) {
	tempFile, err := os.CreateTemp(baseDir, "upload-*")
	if err != nil {
		return "", err
	}
	defer tempFile.Close()

	hashCalc := sha256.New()

	tee := io.TeeReader(fileStream, hashCalc)
	if _, err := io.Copy(tempFile, tee); err != nil {
		os.Remove(tempFile.Name())
		return "", err
	}

	fileHash := hex.EncodeToString(hashCalc.Sum(nil))

	dirPath := filepath.Join(baseDir, fileHash[:2])
	finalPath := filepath.Join(dirPath, fileHash)

	if err := os.MkdirAll(dirPath, 0755); err != nil {
		os.Remove(tempFile.Name())
		return "", err
	}

	if err := os.Rename(tempFile.Name(), finalPath); err != nil {
		os.Remove(tempFile.Name())
		return "", err
	}

	return fileHash, nil
}
