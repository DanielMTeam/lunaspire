package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRateLimitDisabledWhenZero(t *testing.T) {
	t.Setenv("RATE_LIMIT", "0")
	w := httptest.NewRecorder()
	for i := 0; i < 5; i++ {
		if !Allow(w, "ip:127.0.0.1", "RATE_LIMIT") {
			t.Fatalf("expected request %d to be allowed when RATE_LIMIT=0", i)
		}
	}
}

func TestClientIPTrustedProxy(t *testing.T) {
	origProxies := trustedProxies
	origHeader := realIPHeader
	t.Cleanup(func() {
		trustedProxies = origProxies
		realIPHeader = origHeader
	})

	trustedProxies = parseTrustedProxies("10.0.0.0/8,127.0.0.1")
	realIPHeader = "CF-Connecting-IP"

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "10.1.2.3:54321"
	r.Header.Set("CF-Connecting-IP", "203.0.113.42")
	ip, err := ClientIP(r)
	if err != nil {
		t.Fatal(err)
	}
	if ip != "203.0.113.42" {
		t.Fatalf("got %q, want 203.0.113.42", ip)
	}

	// untrusted peer spoofing header must be ignored
	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	r2.RemoteAddr = "198.51.100.7:12345"
	r2.Header.Set("CF-Connecting-IP", "203.0.113.42")
	ip2, err := ClientIP(r2)
	if err != nil {
		t.Fatal(err)
	}
	if ip2 != "198.51.100.7" {
		t.Fatalf("got %q, want 198.51.100.7", ip2)
	}

	// right-to-left xff parsing ignores spoofed left-most ips and skips trusted hops
	realIPHeader = ""
	for _, tc := range []struct {
		xff  string
		want string
	}{
		{"1.2.3.4, 203.0.113.42", "203.0.113.42"},
		{"1.2.3.4, 203.0.113.42, 10.0.0.5", "203.0.113.42"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = "10.1.2.3:54321"
		req.Header.Set("X-Forwarded-For", tc.xff)
		got, err := ClientIP(req)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Fatalf("xff=%q: got %q, want %q", tc.xff, got, tc.want)
		}
	}
}

func TestMaxClientsBoundsMemory(t *testing.T) {
	mu.Lock()
	origClients := clients
	origMax := maxClients
	clients = make(map[string]*client)
	maxClients = 2
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		clients = origClients
		maxClients = origMax
		mu.Unlock()
	})

	t.Setenv("TEST_LIMIT", "10")
	for _, key := range []string{"k1", "k2"} {
		w := httptest.NewRecorder()
		if !Allow(w, key, "TEST_LIMIT") {
			t.Fatalf("expected %s to be allowed", key)
		}
	}

	w := httptest.NewRecorder()
	if Allow(w, "k3", "TEST_LIMIT") {
		t.Fatal("expected k3 to be rejected when maxClients reached")
	}
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("got status %d, want 429", w.Code)
	}
	mu.Lock()
	size := len(clients)
	mu.Unlock()
	if size != 2 {
		t.Fatalf("clients map grew to %d, want 2", size)
	}
}
