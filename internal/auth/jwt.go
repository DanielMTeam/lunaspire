package auth

import (
	"errors"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	SecretKey   []byte
	DownloadTTL time.Duration
	ConfirmTTL  time.Duration
)

func InitConfig() {
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		log.Fatal("JWT_SECRET environment variable not set")
	}
	SecretKey = []byte(secret)

	downloadTTLStr := os.Getenv("JWT_DOWNLOAD_TTL")
	if downloadMinutes, err := strconv.Atoi(downloadTTLStr); err == nil {
		DownloadTTL = time.Duration(downloadMinutes) * time.Minute
	} else {
		log.Fatal("JWT_DOWNLOAD_TTL environment variable must be an integer")
	}

	confirmTTLStr := os.Getenv("JWT_CONFIRM_TTL")
	if confirmMinutes, err := strconv.Atoi(confirmTTLStr); err == nil {
		ConfirmTTL = time.Duration(confirmMinutes) * time.Minute
	} else {
		log.Fatal("JWT_CONFIRM_TTL environment variable must be an integer")
	}

	log.Printf("lunaspire.internal.auth.jwt initalized successfully (D_TTL: %v, C_TTL: %v)", DownloadTTL, ConfirmTTL)
}

type DownloadClaims struct {
	Type     string `json:"type"`
	FileHash string `json:"filehash"`
	jwt.RegisteredClaims
}

type UploadClaims struct {
	Type      string `json:"type"`
	ProjectID string `json:"project"`
	UserID    string `json:"user"`
	Guard     string `json:"guard"`
	jwt.RegisteredClaims
}

type ConfirmClaims struct {
	Type     string `json:"type"`
	Guard    string `json:"guard"`
	FileHash string `json:"filehash"`
	jwt.RegisteredClaims
}

func SignDownloadToken(fileHash string) (string, error) {
	claims := DownloadClaims{
		Type:     "download",
		FileHash: fileHash,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(DownloadTTL)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(SecretKey)
}

func SignConfirmToken(guard, fileHash string) (string, error) {
	claims := ConfirmClaims{
		Type:     "confirm",
		Guard:    guard,
		FileHash: fileHash,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(ConfirmTTL)),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(SecretKey)
}

func CheckUploadToken(tokenString string) (*UploadClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &UploadClaims{}, func(token *jwt.Token) (interface{}, error) {
		return SecretKey, nil
	})
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*UploadClaims)

	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}
	if claims.Type != "upload" {
		return nil, errors.New("invalid token: waiting for upload type token")
	}

	return claims, nil
}

func CheckDownloadToken(tokenString string) (string, error) {
	token, err := jwt.ParseWithClaims(tokenString, &DownloadClaims{}, func(token *jwt.Token) (interface{}, error) {
		return SecretKey, nil
	})
	if err != nil {
		return "", err
	}

	claims, ok := token.Claims.(*DownloadClaims)
	if !ok || !token.Valid {
		return "", errors.New("invalid token")
	}
	if claims.Type != "download" {
		return "", errors.New("invalid token: waiting for download type token")
	}

	return claims.FileHash, nil
}
