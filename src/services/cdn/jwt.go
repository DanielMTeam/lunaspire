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
	Type      string `json:"type"`
	CDNFileId uint   `json:"file_id"`
	jwt.StandardClaims
}

type ImageOptionsClaims struct {
	MaxWidth    int `json:"mw,omitempty"`
	MaxHeight   int `json:"mh,omitempty"`
	JPEGQuality int `json:"jq,omitempty"`
}

type UploadTokenClaims struct {
	Type       string `json:"type"`
	Object     string `json:"object"`
	User       string `json:"user"`
	Guard      string `json:"guard"`
	Visibility string `json:"mode"`

	AcceptMimetype *string             `json:"accept,omitempty"` // Accept can be: "image/*;!image/svg+xml"
	ImageOptions   *ImageOptionsClaims `json:"img_opts,omitempty"`

	jwt.StandardClaims
}

type UploadConfirmationTokenClaims struct {
	Type      string `json:"type"`
	Guard     string `json:"guard"`
	CDNFileId uint   `json:"file_id"`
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
