package dev

import (
	"crypto/subtle"
	"encoding/json"
	"net"
	"net/http"
	"time"

	"lunaspire/src/common/env"
	"lunaspire/src/common/jwt"
	"lunaspire/src/common/response"
	"lunaspire/src/common/types"

	BaseJWT "github.com/golang-jwt/jwt/v5"
)

func SignJWT(w http.ResponseWriter, r *http.Request) {
	// block proxied requests so a local reverse proxy doesn't look like localhost
	if r.Header.Get("X-Forwarded-For") != "" ||
		r.Header.Get("Forwarded") != "" ||
		r.Header.Get("X-Real-IP") != "" ||
		r.Header.Get("CF-Connecting-IP") != "" {
		response.JSON(w, http.StatusForbidden, map[string]interface{}{"error": "Forbidden: direct localhost access only"})
		return
	}

	if devSecret := env.Get("DEV_JWT_SECRET", ""); devSecret != "" {
		provided := r.Header.Get("X-Dev-Secret")
		if subtle.ConstantTimeCompare([]byte(provided), []byte(devSecret)) != 1 {
			response.JSON(w, http.StatusForbidden, map[string]interface{}{"error": "Forbidden: invalid dev secret"})
			return
		}
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}

	if host != "127.0.0.1" && host != "::1" {
		response.JSON(w, http.StatusForbidden, map[string]interface{}{"error": "Forbidden: localhost access only"})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	defer r.Body.Close()

	var incomingClaims BaseJWT.MapClaims
	if err := json.NewDecoder(r.Body).Decode(&incomingClaims); err != nil {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{"error": "Invalid JSON body", "code": err.Error()})
		return
	}

	if _, ok := incomingClaims["iat"]; !ok {
		incomingClaims["iat"] = time.Now().Unix()
	}

	if _, ok := incomingClaims["exp"]; !ok {
		incomingClaims["exp"] = time.Now().Add(24 * time.Hour).Unix()
	}

	tokenString, err := jwt.SignToken(incomingClaims)
	if err != nil {
		response.JSON(w, http.StatusInternalServerError, map[string]interface{}{"error": err.Error()})
		return
	}

	response.JSON(w, http.StatusOK, map[string]interface{}{"signedtoken": tokenString})
}

var Routes = []types.RouteOptions{
	{
		Method:  "POST",
		Path:    "/dev/sign-jwt",
		Handler: SignJWT,
	},
}
