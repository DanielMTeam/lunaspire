package cdn

import (
	"lunaspire/src/common/jwt"
)

const (
	TypeDownload = "cdn-download"
	TypeUpload   = "cdn-upload"
	TypeConfirm  = "cdn-confirm"
)

type DownloadTokenClaims struct {
	Type     string `json:"type"`
	FileHash string `json:"filehash"`
	jwt.StandardClaims
}

type UploadTokenClaims struct {
	Type    string `json:"type"`
	Project int    `json:"project"`
	User    int    `json:"user"`
	Guard   string `json:"guard"`
	Mode    string `json:"mode"`
	jwt.StandardClaims
}

type UploadConfirmationTokenClaims struct {
	Type     string `json:"type"`
	Guard    string `json:"guard"`
	FileHash string `json:"filehash"`
	jwt.StandardClaims
}

func CheckDownloadToken(tokenString string) (*DownloadTokenClaims, error) {
	claims := &DownloadTokenClaims{}
	token, err := jwt.ParseToken(tokenString, claims)
	if err != nil {
		return nil, err
	}
	if !token.Valid || claims.Type != TypeDownload {
		return nil, jwt.InvalidTokenError
	}

	return claims, nil
}

func CheckUploadToken(tokenString string) (*UploadTokenClaims, error) {
	claims := &UploadTokenClaims{}
	token, err := jwt.ParseToken(tokenString, claims)
	if err != nil {
		return nil, err
	}
	if !token.Valid || claims.Type != TypeUpload {
		return nil, jwt.InvalidTokenError
	}

	return claims, nil
}

func SignUploadConfirmationToken(claims *UploadConfirmationTokenClaims) (string, error) {
	claims.Type = TypeConfirm
	return jwt.SignToken(claims)
}
