package jwt

import (
	"fmt"
	"log"

	"errors"

	"lunaspire/src/common/env"

	"github.com/golang-jwt/jwt/v5"
)

var secretKey []byte

func init() {
	secret := env.Get("JWT_SECRET", "REALLY_SECRET_KEY")
	if secret == "REALLY_SECRET_KEY" {
		log.Fatal("JWT_SECRET environment variable not set")
	}
	secretKey = []byte(secret)
}

func SignToken(claims jwt.Claims) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(secretKey)
}

func ParseToken(tokenString string, claims jwt.Claims) (*jwt.Token, error) {
	return jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
		// Protects from "none" signing method
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return secretKey, nil
	})
}

type StandardClaims struct {
	jwt.RegisteredClaims
}

var InvalidTokenError = errors.New("invalid token")
