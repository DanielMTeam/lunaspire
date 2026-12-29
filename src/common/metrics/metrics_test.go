package metrics

import (
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func TestSanitizeRequestURI(t *testing.T) {
	u, err := url.Parse("/notifications/list?token=eyJhbGciOiJIUzI1NiJ9.secret.sig&page=2&limit=20")
	if err != nil {
		t.Fatal(err)
	}
	got := sanitizeRequestURI(u)
	if strings.Contains(got, "eyJhbGciOiJIUzI1NiJ9") {
		t.Fatalf("token leaked in sanitized URI: %s", got)
	}
	if !strings.Contains(got, "token=[REDACTED]") {
		t.Fatalf("expected token=[REDACTED], got %s", got)
	}
	if !strings.Contains(got, "page=2") || !strings.Contains(got, "limit=20") {
		t.Fatalf("safe query params were lost: %s", got)
	}

	// Case-insensitive match
	u2, _ := url.Parse("/cdn/download?Token=supersecret")
	if got2 := sanitizeRequestURI(u2); strings.Contains(got2, "supersecret") || !strings.Contains(got2, "Token=[REDACTED]") {
		t.Fatalf("case-insensitive token redaction failed: %s", got2)
	}
}

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlineSet bool
}

func (d *deadlineRecorder) SetWriteDeadline(time.Time) error {
	d.deadlineSet = true
	return nil
}

func TestMiddlewareRecordsMetricsAndUnwrapsResponseController(t *testing.T) {
	c := NewCollector()
	t.Cleanup(c.Close)
	r := chi.NewRouter()
	r.Use(c.Middleware)

	var unwrapErr error
	r.Get("/cdn/download", func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		unwrapErr = rc.SetWriteDeadline(time.Time{})
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hello world"))
	})
	r.Get("/img/{filename}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("missing"))
	})

	req1 := httptest.NewRequest(http.MethodGet, "/cdn/download?token=secret123", nil)
	req1.RemoteAddr = "127.0.0.1:42000"
	rec1 := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.ServeHTTP(rec1, req1)

	if unwrapErr != nil {
		t.Fatalf("ResponseController.SetWriteDeadline failed through middleware: %v", unwrapErr)
	}
	if !rec1.deadlineSet {
		t.Fatal("expected SetWriteDeadline to reach underlying writer via Unwrap()")
	}

	// Hit dynamic route twice to confirm route pattern grouping
	for _, path := range []string{"/img/abc@100x0.jpg", "/img/def@200x0.png"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
	}

	snap := c.TrafficSnapshot()
	if snap.TotalRequests != 3 {
		t.Fatalf("got total=%d, want 3", snap.TotalRequests)
	}
	if snap.Status2xx != 1 || snap.Status4xx != 2 {
		t.Fatalf("got 2xx=%d 4xx=%d, want 1 and 2", snap.Status2xx, snap.Status4xx)
	}
	if snap.BytesOut != int64(len("hello world")+2*len("missing")) {
		t.Fatalf("unexpected bytesOut=%d", snap.BytesOut)
	}
	if len(snap.Routes) != 2 {
		t.Fatalf("expected 2 grouped routes, got %d: %+v", len(snap.Routes), snap.Routes)
	}

	foundRedacted := false
	for _, entry := range snap.Recent {
		if strings.Contains(entry.Path, "secret123") {
			t.Fatalf("recent log leaked token: %s", entry.Path)
		}
		if strings.Contains(entry.Path, "token=[REDACTED]") {
			foundRedacted = true
		}
	}
	if !foundRedacted {
		t.Fatalf("expected redacted token entry in recent logs: %+v", snap.Recent)
	}
}

func TestPercentileSorted(t *testing.T) {
	if got := percentileSorted(nil, 0.95); got != 0 {
		t.Fatalf("expected 0 for empty slice, got %v", got)
	}
	if got := percentileSorted([]float64{42}, 0.95); got != 42 {
		t.Fatalf("expected 42 for single element, got %v", got)
	}

	vals := []float64{10, 20, 30, 40, 50}
	if got := percentileSorted(vals, 0.50); math.Abs(got-30) > 1e-6 {
		t.Fatalf("p50 got %v, want 30", got)
	}
	if got := percentileSorted(vals, 0.95); math.Abs(got-48) > 1e-6 {
		t.Fatalf("p95 got %v, want 48", got)
	}
	if got := percentileSorted(vals, 0.99); math.Abs(got-49.6) > 1e-6 {
		t.Fatalf("p99 got %v, want 49.6", got)
	}
}

func TestConcurrentRecordAndBucketRollover(t *testing.T) {
	c := NewCollector()
	t.Cleanup(c.Close)
	now := time.Now()
	c.recordAt(now.Add(-65*time.Minute), "GET", "/old", "/old", 200, 10*time.Millisecond, 10, "127.0.0.1")

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				c.recordAt(now, "GET", "/cdn/info", "/cdn/info", 200, time.Duration(j+1)*time.Millisecond, 128, "127.0.0.1")
			}
		}()
	}
	wg.Wait()

	ov := c.OverviewSnapshot()
	if ov.TotalRequests != 201 {
		t.Fatalf("got total=%d, want 201", ov.TotalRequests)
	}
	if len(ov.Series) != historyMinutes {
		t.Fatalf("got series len=%d, want %d", len(ov.Series), historyMinutes)
	}
	if ov.RequestsLastMin != 200 {
		t.Fatalf("got last min=%d, want 200", ov.RequestsLastMin)
	}
}

func TestMethodNormalizationAndActiveStreams(t *testing.T) {
	c := NewCollector()
	t.Cleanup(c.Close)

	c.AddActiveStreams(3)
	c.AddActiveStreams(-1)
	if got := c.ActiveStreams(); got != 2 {
		t.Fatalf("ActiveStreams got %d, want 2", got)
	}

	c.Record("FOOBAR", "/*", "/*", http.StatusNotFound, time.Millisecond, 10, "127.0.0.1")
	snap := c.TrafficSnapshot()
	if len(snap.Routes) != 1 || snap.Routes[0].Route != "OTHER /*" {
		t.Fatalf("expected unknown method normalized to OTHER /*, got %+v", snap.Routes)
	}
}

func TestMiddlewareUsesClientIPResolver(t *testing.T) {
	c := NewCollector()
	t.Cleanup(c.Close)
	r := chi.NewRouter()
	r.Use(c.Middleware)
	r.Get("/ping", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	c.SetClientIPResolver(func(r *http.Request) string {
		return "203.0.113.42"
	})
	req1 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req1.RemoteAddr = "172.18.0.1:42000"
	r.ServeHTTP(httptest.NewRecorder(), req1)
	if got := c.TrafficSnapshot().Recent[0].ClientIP; got != "203.0.113.42" {
		t.Fatalf("expected resolved client IP 203.0.113.42, got %q", got)
	}

	c.SetClientIPResolver(func(r *http.Request) string {
		return ""
	})
	req2 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req2.RemoteAddr = "172.18.0.1:42001"
	r.ServeHTTP(httptest.NewRecorder(), req2)
	if got := c.TrafficSnapshot().Recent[0].ClientIP; got != "172.18.0.1" {
		t.Fatalf("expected fallback IP 172.18.0.1 when resolver returns empty, got %q", got)
	}

	c.SetClientIPResolver(nil)
	req3 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req3.RemoteAddr = "172.18.0.1:42002"
	r.ServeHTTP(httptest.NewRecorder(), req3)
	if got := c.TrafficSnapshot().Recent[0].ClientIP; got != "172.18.0.1" {
		t.Fatalf("expected fallback IP 172.18.0.1 when resolver cleared, got %q", got)
	}
}
