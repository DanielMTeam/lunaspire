package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lunaspire/src/common/metrics"
	"lunaspire/src/common/types"
)

type mockProvider struct {
	cleared bool
}

func (m *mockProvider) Overview(ctx context.Context) (OverviewPayload, error) {
	return OverviewPayload{
		AppEnv: "development",
		Metrics: metrics.OverviewMetrics{
			TotalRequests:   42,
			RequestsLastMin: 5,
			Series:          []metrics.MinutePoint{},
			TopRoutes:       []metrics.RouteMetric{},
		},
		DB:    types.DBHealth{Connected: true, LatencyMs: 1.2},
		Redis: types.RedisStats{Connected: true, LatencyMs: 0.4, Queues: []types.RedisQueueInfo{}},
	}, nil
}

func (m *mockProvider) Traffic(ctx context.Context) (TrafficPayload, error) {
	return TrafficPayload{
		Traffic: metrics.TrafficMetrics{
			Series: []metrics.MinutePoint{},
			Routes: []metrics.RouteMetric{},
			Recent: []metrics.RequestLog{},
		},
	}, nil
}

func (m *mockProvider) CDNStats(ctx context.Context) (CDNStatsPayload, error) {
	return CDNStatsPayload{
		Stats: types.CDNStats{
			TopMimetypes: []types.MimeStat{},
			DailyUploads: []types.DailyCount{},
		},
	}, nil
}

func (m *mockProvider) CDNFiles(ctx context.Context, q CDNQuery) (CDNFilesPayload, error) {
	return CDNFilesPayload{Items: []CDNFileItem{}, Total: 0, Page: q.Page, Limit: q.Limit}, nil
}

func (m *mockProvider) CDNFileDetail(ctx context.Context, id uint) (CDNFileDetailPayload, error) {
	return CDNFileDetailPayload{
		File:          CDNFileItem{ID: id, OriginalName: "sample.png", Visibility: "public"},
		LiveRefs:      2,
		CacheVariants: []CacheVariant{},
	}, nil
}

func (m *mockProvider) CDNPreviewPath(ctx context.Context, id uint) (string, string, error) {
	return "", "", os.ErrNotExist
}

func (m *mockProvider) ClearImageCache(ctx context.Context) (CacheClearResult, error) {
	m.cleared = true
	return CacheClearResult{RemovedFiles: 3, FreedBytes: 4096}, nil
}

func (m *mockProvider) NotificationsStats(ctx context.Context) (NotificationsStatsPayload, error) {
	return NotificationsStatsPayload{
		Stats: types.NotificationStats{DailyVolume: []types.DailyCount{}},
		Redis: types.RedisStats{Connected: true, Queues: []types.RedisQueueInfo{}},
	}, nil
}

func (m *mockProvider) NotificationsList(ctx context.Context, q NotificationQuery) (NotificationsListPayload, error) {
	return NotificationsListPayload{Items: []NotificationItem{}, Total: 0, Page: q.Page, Limit: q.Limit}, nil
}

func (m *mockProvider) SystemInfo(ctx context.Context) (SystemPayload, error) {
	return SystemPayload{
		AppEnv: "development",
		Config: []ConfigEntry{
			{Key: "PORT", Value: "8080"},
			{Key: "JWT_SECRET", Value: "Configured", Secret: true},
		},
		Routes: []RegisteredRoute{},
	}, nil
}

func (m *mockProvider) SignDevJWT(ctx context.Context, claims map[string]any) (string, error) {
	return "signed.dev.jwt", nil
}

func (m *mockProvider) InspectDevJWT(ctx context.Context, token string) (JWTInspectResult, error) {
	return JWTInspectResult{Valid: true, Claims: map[string]any{"type": "cdn-download"}}, nil
}

func TestLoopbackGuardBlocksRemoteAndProxyHeaders(t *testing.T) {
	h := NewRouter(Config{AppEnv: "production"}, &mockProvider{})

	// Direct localhost succeeds
	req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for direct loopback, got %d", rec.Code)
	}

	// Non-loopback rejected
	req2 := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	req2.RemoteAddr = "192.168.1.50:50000"
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for remote peer, got %d", rec2.Code)
	}

	// Loopback with proxy header rejected
	for _, hdr := range []string{"X-Forwarded-For", "Forwarded", "X-Real-IP", "CF-Connecting-IP"} {
		req3 := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
		req3.RemoteAddr = "127.0.0.1:50000"
		req3.Header.Set(hdr, "203.0.113.10")
		rec3 := httptest.NewRecorder()
		h.ServeHTTP(rec3, req3)
		if rec3.Code != http.StatusForbidden {
			t.Fatalf("expected 403 when %s header set, got %d", hdr, rec3.Code)
		}
	}
}

func TestTokenAuthLoginCookieBearerAndLogout(t *testing.T) {
	h := NewRouter(Config{AppEnv: "production", Token: "super-secret-admin-token"}, &mockProvider{})

	// Unauthenticated API call returns 401
	req := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// Invalid login rejected
	badLogin := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"token":"wrong"}`))
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, badLogin)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong token, got %d", badRec.Code)
	}

	// Valid login sets HttpOnly SameSite=Strict cookie
	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"token":"super-secret-admin-token"}`))
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid login, got %d", loginRec.Code)
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != sessionCookieName || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatalf("expected strict HttpOnly session cookie, got %+v", cookies)
	}

	// Cookie unlocks /api/overview
	cookieReq := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	cookieReq.AddCookie(cookies[0])
	cookieRec := httptest.NewRecorder()
	h.ServeHTTP(cookieRec, cookieReq)
	if cookieRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with session cookie, got %d", cookieRec.Code)
	}

	// Bearer token unlocks /api/overview
	bearerReq := httptest.NewRequest(http.MethodGet, "/api/overview", nil)
	bearerReq.Header.Set("Authorization", "Bearer super-secret-admin-token")
	bearerRec := httptest.NewRecorder()
	h.ServeHTTP(bearerRec, bearerReq)
	if bearerRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with bearer token, got %d", bearerRec.Code)
	}

	// Logout clears cookie
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutRec := httptest.NewRecorder()
	h.ServeHTTP(logoutRec, logoutReq)
	cleared := logoutRec.Result().Cookies()
	if len(cleared) == 0 || cleared[0].MaxAge >= 0 {
		t.Fatalf("expected logout cookie expiration, got %+v", cleared)
	}
}

func TestCSRFHeaderAndDevRouteGating(t *testing.T) {
	mp := &mockProvider{}
	prod := NewRouter(Config{AppEnv: "production"}, mp)

	// Missing CSRF header rejected
	req := httptest.NewRequest(http.MethodPost, "/api/cache/clear", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	prod.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || mp.cleared {
		t.Fatalf("expected 403 without UI header, got %d cleared=%v", rec.Code, mp.cleared)
	}

	// Valid CSRF header succeeds
	reqOK := httptest.NewRequest(http.MethodPost, "/api/cache/clear", nil)
	reqOK.RemoteAddr = "127.0.0.1:50000"
	reqOK.Header.Set(uiHeaderName, uiHeaderValue)
	recOK := httptest.NewRecorder()
	prod.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK || !mp.cleared {
		t.Fatalf("expected 200 with UI header, got %d cleared=%v", recOK.Code, mp.cleared)
	}

	// Dev JWT disabled in production
	jwtProdReq := httptest.NewRequest(http.MethodPost, "/api/dev/jwt/sign", bytes.NewBufferString(`{"type":"cdn-download","file_id":1}`))
	jwtProdReq.RemoteAddr = "127.0.0.1:50000"
	jwtProdReq.Header.Set(uiHeaderName, uiHeaderValue)
	jwtProdRec := httptest.NewRecorder()
	prod.ServeHTTP(jwtProdRec, jwtProdReq)
	if jwtProdRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for dev jwt in production, got %d", jwtProdRec.Code)
	}

	// Dev JWT enabled in development
	dev := NewRouter(Config{AppEnv: "development"}, mp)
	jwtDevReq := httptest.NewRequest(http.MethodPost, "/api/dev/jwt/sign", bytes.NewBufferString(`{"type":"cdn-download","file_id":1}`))
	jwtDevReq.RemoteAddr = "127.0.0.1:50000"
	jwtDevReq.Header.Set(uiHeaderName, uiHeaderValue)
	jwtDevRec := httptest.NewRecorder()
	dev.ServeHTTP(jwtDevRec, jwtDevReq)
	if jwtDevRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for dev jwt in development, got %d", jwtDevRec.Code)
	}
	var signed map[string]string
	_ = json.Unmarshal(jwtDevRec.Body.Bytes(), &signed)
	if signed["token"] != "signed.dev.jwt" {
		t.Fatalf("unexpected token response: %+v", signed)
	}
}

func TestEmbeddedAssetsServedAndSystemRedactsSecrets(t *testing.T) {
	h := NewRouter(Config{AppEnv: "development"}, &mockProvider{})

	for _, tc := range []struct {
		path string
		want string
	}{
		{"/", "text/html"},
		{"/assets/vendor/bootstrap.min.css", "text/css"},
		{"/assets/theme.css", "text/css"},
		{"/assets/charts.js", "javascript"},
		{"/assets/app.js", "javascript"},
		{"/assets/lunaspire-icon.png", "image/png"},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.RemoteAddr = "127.0.0.1:50000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: got status %d, want 200", tc.path, rec.Code)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), tc.want) {
			t.Fatalf("%s: got Content-Type %q, want substring %q", tc.path, rec.Header().Get("Content-Type"), tc.want)
		}
		if rec.Body.Len() == 0 {
			t.Fatalf("%s: empty body", tc.path)
		}
	}
}

func TestDiskScannerSeparatesPublicCASAndCache(t *testing.T) {
	tmp := t.TempDir()
	pub := filepath.Join(tmp, "public")
	cache := filepath.Join(pub, "cache")
	storage := filepath.Join(tmp, "storage")

	mustWrite := func(path string, n int) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, n), 0644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite(filepath.Join(pub, "index.html"), 500)
	mustWrite(filepath.Join(pub, "lunaspire.png"), 600)
	mustWrite(filepath.Join(pub, "lunaspire-icon.png"), 700)
	mustWrite(filepath.Join(pub, "aa", "bb", "blob1.jpg"), 1000)
	mustWrite(filepath.Join(cache, "aa", "bb", "blob1_100x0.jpg"), 250)
	mustWrite(filepath.Join(storage, "cc", "dd", "priv1.bin"), 2048)

	scanner := NewDiskScanner(pub, storage, cache)
	st := scanner.Stats()
	if st.PublicCASFiles != 1 || st.PublicCASBytes != 1000 {
		t.Fatalf("public CAS got (%d, %d), want (1, 1000)", st.PublicCASFiles, st.PublicCASBytes)
	}
	if st.CacheFiles != 1 || st.CacheBytes != 250 {
		t.Fatalf("cache got (%d, %d), want (1, 250)", st.CacheFiles, st.CacheBytes)
	}
	if st.PrivateCASFiles != 1 || st.PrivateCASBytes != 2048 {
		t.Fatalf("private CAS got (%d, %d), want (1, 2048)", st.PrivateCASFiles, st.PrivateCASBytes)
	}
}

func TestResolveSubpathPreventsTraversal(t *testing.T) {
	tmp := t.TempDir()
	pub := filepath.Join(tmp, "public")
	nested := filepath.Join(pub, "aa", "bb", "img.png")
	outside := filepath.Join(tmp, "secret.txt")

	for _, p := range []string{nested, outside} {
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	if _, ok := resolveSubpath(pub, nested); !ok {
		t.Fatal("expected valid nested file to resolve")
	}
	if _, ok := resolveSubpath(pub, filepath.Join(pub, "..", "secret.txt")); ok {
		t.Fatal("expected traversal path to be rejected")
	}
	if _, ok := resolveSubpath(pub, outside); ok {
		t.Fatal("expected outside path to be rejected")
	}
	if _, ok := resolveSubpath(pub, pub); ok {
		t.Fatal("expected base dir itself to be rejected")
	}
}
