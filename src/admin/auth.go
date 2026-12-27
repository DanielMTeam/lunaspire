package admin

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"strings"

	"lunaspire/src/common/response"
)

const (
	sessionCookieName = "lunaspire_admin_session"
	uiHeaderName      = "X-Requested-With"
	uiHeaderValue     = "LunaSpire-UI"
)

func hasProxyHeaders(r *http.Request) bool {
	return r.Header.Get("X-Forwarded-For") != "" ||
		r.Header.Get("Forwarded") != "" ||
		r.Header.Get("X-Real-IP") != "" ||
		r.Header.Get("CF-Connecting-IP") != ""
}

func isLoopbackDirect(r *http.Request) bool {
	if hasProxyHeaders(r) {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return host == "127.0.0.1" || host == "::1"
}

func deriveSessionValue(token string) string {
	mac := hmac.New(sha256.New, []byte(token))
	mac.Write([]byte("lunaspire-admin-session-v1"))
	return hex.EncodeToString(mac.Sum(nil))
}

func constantTimeMatch(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

type authGuard struct {
	token        string
	sessionValue string
}

func newAuthGuard(token string) *authGuard {
	t := strings.TrimSpace(token)
	sv := ""
	if t != "" {
		sv = deriveSessionValue(t)
	}
	return &authGuard{token: t, sessionValue: sv}
}

func (g *authGuard) authRequired() bool {
	return g.token != ""
}

func (g *authGuard) isAuthenticated(r *http.Request) bool {
	if !g.authRequired() {
		return isLoopbackDirect(r)
	}
	if auth := r.Header.Get("Authorization"); auth != "" {
		if bearer, ok := strings.CutPrefix(auth, "Bearer "); ok {
			if constantTimeMatch(strings.TrimSpace(bearer), g.token) {
				return true
			}
		}
	}
	if c, err := r.Cookie(sessionCookieName); err == nil {
		if constantTimeMatch(c.Value, g.sessionValue) {
			return true
		}
	}
	return false
}

func (g *authGuard) verifyToken(candidate string) bool {
	return constantTimeMatch(strings.TrimSpace(candidate), g.token)
}

func (g *authGuard) setSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    g.sessionValue,
		Path:     "/",
		MaxAge:   7 * 86400,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func (g *authGuard) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func (g *authGuard) loopbackMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.authRequired() && !isLoopbackDirect(r) {
			response.Error(w, http.StatusForbidden, "Forbidden: direct localhost access only")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (g *authGuard) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.isAuthenticated(r) {
			response.Error(w, http.StatusUnauthorized, "Unauthorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func requireUIHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(uiHeaderName) != uiHeaderValue {
			response.Error(w, http.StatusForbidden, "Missing required UI header")
			return
		}
		next.ServeHTTP(w, r)
	})
}
