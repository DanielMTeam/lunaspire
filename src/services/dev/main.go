package dev

import (
	"encoding/json"
	"lunaspire/src/common/jwt"
	"lunaspire/src/common/response"
	"lunaspire/src/common/types"
	"time"

	"net"
	"net/http"

	BaseJWT "github.com/golang-jwt/jwt/v5"
)

func SignJWT(w http.ResponseWriter, r *http.Request) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}

	if host != "127.0.0.1" && host != "::1" {
		response.JSON(w, http.StatusForbidden, map[string]interface{}{"error": "Forbidden: localhost access only"})
		return
	}

	var incomingClaims BaseJWT.MapClaims

	err = json.NewDecoder(r.Body).Decode(&incomingClaims)

	if err != nil {
		response.JSON(w, http.StatusBadRequest, map[string]interface{}{"error": "Invalid JSON body", "code": err.Error()})
		return
	}
	defer r.Body.Close()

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
