package cdn

import (
	"time"

	baseJWT "github.com/golang-jwt/jwt/v5"
	"lunaspire/src/common/jwt"
)

const (
	TypeDownload = "cdn-download"
	TypeDelete   = "cdn-delete"
	TypeGetInfo  = "cdn-info"
	TypeUpload   = "cdn-upload"
	TypeConfirm  = "cdn-confirm"

	confirmTokenTTL = time.Hour
)

type DownloadTokenClaims struct {
	Type      string `json:"type"`
	CDNFileId uint   `json:"file_id"`
	jwt.StandardClaims
}

type GetInfoTokenClaims struct {
	Type         string   `json:"type"`
	SearchField  string   `json:"search_field"`
	SearchValues []string `json:"search_values"`
	Send         string   `json:"send,omitempty"`

	jwt.StandardClaims
}

type DeleteFileTokenClaims struct {
	Type       string `json:"type"`
	CDNFileIds []uint `json:"file_ids"`
	Reason     string `json:"reason"`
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
		return nil, jwt.ErrInvalidToken
	}

	return claims, nil
}

func CheckGetInfoToken(tokenString string) (*GetInfoTokenClaims, error) {
	claims := &GetInfoTokenClaims{}
	token, err := jwt.ParseToken(tokenString, claims)
	if err != nil {
		return nil, err
	}
	if !token.Valid || claims.Type != TypeGetInfo {
		return nil, jwt.ErrInvalidToken
	}

	return claims, nil
}

func CheckDeleteToken(tokenString string) (*DeleteFileTokenClaims, error) {
	claims := &DeleteFileTokenClaims{}
	token, err := jwt.ParseToken(tokenString, claims)
	if err != nil {
		return nil, err
	}
	if !token.Valid || claims.Type != TypeDelete {
		return nil, jwt.ErrInvalidToken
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
		return nil, jwt.ErrInvalidToken
	}

	return claims, nil
}

func SignUploadConfirmationToken(claims *UploadConfirmationTokenClaims) (string, error) {
	now := time.Now()
	claims.Type = TypeConfirm
	if claims.IssuedAt == nil {
		claims.IssuedAt = baseJWT.NewNumericDate(now)
	}
	if claims.ExpiresAt == nil {
		claims.ExpiresAt = baseJWT.NewNumericDate(now.Add(confirmTokenTTL))
	}
	if claims.Issuer == "" && jwt.Issuer() != "" {
		claims.Issuer = jwt.Issuer()
	}
	if len(claims.Audience) == 0 && jwt.Audience() != "" {
		claims.Audience = baseJWT.ClaimStrings{jwt.Audience()}
	}
	return jwt.SignToken(claims)
}
