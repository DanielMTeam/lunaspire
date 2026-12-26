package jwt

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"lunaspire/src/common/env"

	"github.com/golang-jwt/jwt/v5"
)

const (
	minSecretLength = 32
	tokenLeeway     = 30 * time.Second
)

var (
	secretKey        []byte
	expectedIssuer   string
	expectedAudience string
)

func init() {
	secret := env.Get("JWT_SECRET", "REALLY_SECRET_KEY")
	if secret == "REALLY_SECRET_KEY" {
		log.Fatal("JWT_SECRET environment variable not set")
	}
	if len(secret) < minSecretLength {
		log.Fatalf("JWT_SECRET must be at least %d bytes long", minSecretLength)
	}
	secretKey = []byte(secret)
	expectedIssuer = strings.TrimSpace(env.Get("JWT_ISSUER", ""))
	expectedAudience = strings.TrimSpace(env.Get("JWT_AUDIENCE", ""))
}

func SignToken(claims jwt.Claims) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(secretKey)
}

func ParseToken(tokenString string, claims jwt.Claims) (*jwt.Token, error) {
	opts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithLeeway(tokenLeeway),
		jwt.WithExpirationRequired(),
	}
	if expectedIssuer != "" {
		opts = append(opts, jwt.WithIssuer(expectedIssuer))
	}
	if expectedAudience != "" {
		opts = append(opts, jwt.WithAudience(expectedAudience))
	}

	return jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return secretKey, nil
	}, opts...)
}

func ExtractToken(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); auth != "" {
		if tok, ok := strings.CutPrefix(auth, "Bearer "); ok {
			if tok = strings.TrimSpace(tok); tok != "" {
				return tok
			}
		}
	}
	return r.URL.Query().Get("token")
}

func Issuer() string {
	return expectedIssuer
}

func Audience() string {
	return expectedAudience
}

type StandardClaims struct {
	jwt.RegisteredClaims
}

var ErrInvalidToken = errors.New("invalid token")
