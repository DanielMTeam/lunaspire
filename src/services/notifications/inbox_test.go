//go:build integration

package notifications

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
	"lunaspire/src/common/jwt"
)

func inboxTestToken(t *testing.T, purpose string, id int64) string {
	t.Helper()
	token, err := jwt.SignToken(GetTokenClaims{
		Type:   purpose,
		UserID: id,
		StandardClaims: jwt.StandardClaims{
			RegisteredClaims: gojwt.RegisteredClaims{ExpiresAt: gojwt.NewNumericDate(time.Now().Add(time.Minute))},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestInboxServiceQuotaSeparatesAccountsAndPreservesLegacyToken(t *testing.T) {
	t.Setenv("NOTIFICATION_SERVICE_RATE_LIMIT", "1")
	handler := inboxRateLimit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, ok := inboxUser(w, r); ok {
			w.Header().Set("Test-User", strconv.FormatInt(id, 10))
			w.WriteHeader(http.StatusNoContent)
		}
	}))

	call := func(query, bearer string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/notifications/list"+query, nil)
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}

	first := inboxTestToken(t, TypeService, 101)
	second := inboxTestToken(t, TypeService, 102)
	legacy := inboxTestToken(t, TypeGet, 103)
	for _, tc := range []struct {
		query, bearer, user string
		status              int
	}{
		{"", first, "101", http.StatusNoContent},
		{"", first, "", http.StatusTooManyRequests},
		{"", second, "102", http.StatusNoContent},
		{"?token=" + legacy, "", "103", http.StatusNoContent},
		{"?token=" + first, "", "", http.StatusUnauthorized},
		{"", legacy, "", http.StatusUnauthorized},
	} {
		response := call(tc.query, tc.bearer)
		if response.Code != tc.status || response.Header().Get("Test-User") != tc.user {
			t.Fatalf("got status %d and user %q, want %d and %q",
				response.Code, response.Header().Get("Test-User"), tc.status, tc.user)
		}
		if tc.status == http.StatusTooManyRequests && response.Header().Get("Retry-After") == "" {
			t.Fatal("429 response omitted Retry-After")
		}
	}
}
