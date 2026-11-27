package notifications

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"lunaspire/src/common/ratelimit"
	"lunaspire/src/common/response"
)

type inboxUserKey struct{}

func inboxUnauthorized(w http.ResponseWriter, r *http.Request) {
	response.JSON(w, http.StatusUnauthorized, map[string]interface{}{
		"message": "Invalid inbox credentials",
		"status":  http.StatusUnauthorized,
	})
}

func inboxRateLimit(next http.Handler) http.Handler {
	forward := func(w http.ResponseWriter, r *http.Request, userID int64) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), inboxUserKey{}, userID)))
	}
	legacy := ratelimit.RateLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, err := CheckGetToken(r.URL.Query().Get("token"))
		if err != nil {
			inboxUnauthorized(w, r)
			return
		}
		forward(w, r, claims.UserID)
	}))
	invalid := ratelimit.RateLimit(http.HandlerFunc(inboxUnauthorized))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if auth == "" {
			legacy.ServeHTTP(w, r)
			return
		}
		token, ok := strings.CutPrefix(auth, "Bearer ")
		if !ok {
			invalid.ServeHTTP(w, r)
			return
		}
		claims, err := checkInboxToken(token, TypeService)
		if err != nil {
			invalid.ServeHTTP(w, r)
			return
		}
		key := "notify-service:" + strconv.FormatInt(claims.UserID, 10)
		if ratelimit.Allow(w, key, "NOTIFICATION_SERVICE_RATE_LIMIT") {
			forward(w, r, claims.UserID)
		}
	})
}

func inboxUser(w http.ResponseWriter, r *http.Request) (int64, bool) {
	userID, ok := r.Context().Value(inboxUserKey{}).(int64)
	if !ok {
		inboxUnauthorized(w, r)
	}
	return userID, ok
}
