package notifications

import (
	"fmt"
	"lunaspire/src/common/jwt"

	gdt "gorm.io/datatypes"
)

const (
	TypeGet     = "notify-get"
	TypeSend    = "notify-send"
	TypeService = "notify-service"
)

type GetTokenClaims struct {
	Type   string `json:"type"`
	UserID int64  `json:"user_id"`
	jwt.StandardClaims
}

type SendTokenClaims struct {
	Type    string   `json:"type"`
	Title   string   `json:"title"`
	Content string   `json:"content"`
	UserID  int64    `json:"user_id"`
	Meta    gdt.JSON `json:"meta"`
	jwt.StandardClaims
}

func (c *GetTokenClaims) Validate() error {
	if c.Type == "" {
		return fmt.Errorf("token type is missing")
	}
	if c.UserID == 0 {
		return fmt.Errorf("user_id is missing or zero")
	}
	return nil
}

func CheckGetToken(tokenString string) (*GetTokenClaims, error) {
	return checkInboxToken(tokenString, TypeGet)
}

func checkInboxToken(tokenString, tokenType string) (*GetTokenClaims, error) {
	claims := &GetTokenClaims{}
	token, err := jwt.ParseToken(tokenString, claims)
	if err != nil {
		return nil, err
	}
	if !token.Valid || claims.Type != tokenType || (tokenType == TypeService && claims.ExpiresAt == nil) {
		return nil, jwt.InvalidTokenError
	}

	if err := claims.Validate(); err != nil {
		return nil, err
	}

	return claims, nil
}

func (c *SendTokenClaims) Validate() error {
	if c.Type == "" {
		return fmt.Errorf("token type is missing")
	}
	if c.UserID == 0 {
		return fmt.Errorf("user_id is missing or zero")
	}
	if c.Title == "" || c.Content == "" {
		return fmt.Errorf("title or content is missing")
	}
	return nil
}

func CheckSendToken(tokenString string) (*SendTokenClaims, error) {
	claims := &SendTokenClaims{}
	token, err := jwt.ParseToken(tokenString, claims)
	if err != nil {
		return nil, err
	}
	if !token.Valid || claims.Type != TypeSend {
		return nil, jwt.InvalidTokenError
	}

	if err := claims.Validate(); err != nil {
		return nil, err
	}

	return claims, nil
}
