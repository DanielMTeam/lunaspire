package metrics

import (
	"bufio"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
)

const (
	historyMinutes   = 60
	bucketDurCap     = 512
	routeDurCap      = 256
	maxTrackedRoutes = 128
	recentReqCap     = 100
	runtimeSampleCap = 60
	runtimeInterval  = 15 * time.Second
)

var allowedMethods = map[string]bool{
	http.MethodGet:     true,
	http.MethodHead:    true,
	http.MethodPost:    true,
	http.MethodPut:     true,
	http.MethodPatch:   true,
	http.MethodDelete:  true,
	http.MethodOptions: true,
}

func normalizeMethod(m string) string {
	if allowedMethods[m] {
		return m
	}
	return "OTHER"
}

func minuteSlot(unixMin int64) int {
	slot := int(unixMin % historyMinutes)
	if slot < 0 {
		slot += historyMinutes
	}
	return slot
}

type MinutePoint struct {
	UnixMinute int64   `json:"unix_minute"`
	Requests   int64   `json:"requests"`
	Err4xx     int64   `json:"err_4xx"`
	Err5xx     int64   `json:"err_5xx"`
	BytesOut   int64   `json:"bytes_out"`
	P95Ms      float64 `json:"p95_ms"`
}

type RouteMetric struct {
	Route      string  `json:"route"`
	Count      int64   `json:"count"`
	Status2xx  int64   `json:"status_2xx"`
	Status3xx  int64   `json:"status_3xx"`
	Status4xx  int64   `json:"status_4xx"`
	Status5xx  int64   `json:"status_5xx"`
	BytesOut   int64   `json:"bytes_out"`
	AvgMs      float64 `json:"avg_ms"`
	P50Ms      float64 `json:"p50_ms"`
	P95Ms      float64 `json:"p95_ms"`
	P99Ms      float64 `json:"p99_ms"`
	ErrorCount int64   `json:"error_count"`
}

type RequestLog struct {
	Timestamp  int64   `json:"timestamp"`
	Method     string  `json:"method"`
	Route      string  `json:"route"`
	Path       string  `json:"path"`
	Status     int     `json:"status"`
	DurationMs float64 `json:"duration_ms"`
	Bytes      int64   `json:"bytes"`
	ClientIP   string  `json:"client_ip"`
}

type RuntimeSample struct {
	Timestamp     int64   `json:"timestamp"`
	HeapAlloc     uint64  `json:"heap_alloc"`
	HeapInuse     uint64  `json:"heap_inuse"`
	HeapSys       uint64  `json:"heap_sys"`
	Goroutines    int     `json:"goroutines"`
	NumGC         uint32  `json:"num_gc"`
	LastGCPauseMs float64 `json:"last_gc_pause_ms"`
}

type RuntimeSnapshot struct {
	UptimeSeconds int64           `json:"uptime_seconds"`
	StartedAt     int64           `json:"started_at"`
	GoVersion     string          `json:"go_version"`
	NumCPU        int             `json:"num_cpu"`
	Current       RuntimeSample   `json:"current"`
	History       []RuntimeSample `json:"history"`
}

type ImageCounters struct {
	CacheHits     int64 `json:"cache_hits"`
	CacheMisses   int64 `json:"cache_misses"`
	ResizeErrors  int64 `json:"resize_errors"`
	ActiveResizes int64 `json:"active_resizes"`
}

type OverviewMetrics struct {
	StartedAt         int64         `json:"started_at"`
	UptimeSeconds     int64         `json:"uptime_seconds"`
	TotalRequests     int64         `json:"total_requests"`
	RequestsLastMin   int64         `json:"requests_last_min"`
	Status2xx         int64         `json:"status_2xx"`
	Status3xx         int64         `json:"status_3xx"`
	Status4xx         int64         `json:"status_4xx"`
	Status5xx         int64         `json:"status_5xx"`
	BytesOut          int64         `json:"bytes_out"`
	RateLimitRejected int64         `json:"rate_limit_rejected"`
	ErrorRatePct      float64       `json:"error_rate_pct"`
	ActiveStreams     int64         `json:"active_streams"`
	Series            []MinutePoint `json:"series"`
	TopRoutes         []RouteMetric `json:"top_routes"`
}

type TrafficMetrics struct {
	TotalRequests     int64         `json:"total_requests"`
	Status2xx         int64         `json:"status_2xx"`
	Status3xx         int64         `json:"status_3xx"`
	Status4xx         int64         `json:"status_4xx"`
	Status5xx         int64         `json:"status_5xx"`
	BytesOut          int64         `json:"bytes_out"`
	RateLimitRejected int64         `json:"rate_limit_rejected"`
	Series            []MinutePoint `json:"series"`
	Routes            []RouteMetric `json:"routes"`
	Recent            []RequestLog  `json:"recent"`
}

type minuteBucket struct {
	unixMinute int64
	requests   int64
	err4xx     int64
	err5xx     int64
	bytesOut   int64
	durations  []float64
	durIdx     int
}

type routeTracker struct {
	count     int64
	status2xx int64
	status3xx int64
	status4xx int64
	status5xx int64
	bytesOut  int64
	totalMs   float64
	durations [routeDurCap]float64
	durCount  int
	durIdx    int
}

type Collector struct {
	startedAt time.Time
	stopCh    chan struct{}
	stopOnce  sync.Once

	totalRequests     atomic.Int64
	status2xx         atomic.Int64
	status3xx         atomic.Int64
	status4xx         atomic.Int64
	status5xx         atomic.Int64
	bytesOut          atomic.Int64
	rateLimitRejected atomic.Int64
	imageCacheHits    atomic.Int64
	imageCacheMisses  atomic.Int64
	imageResizeErrors atomic.Int64
	activeResizes     atomic.Int64
	activeStreams     atomic.Int64
	clientIPResolver  atomic.Pointer[func(*http.Request) string]

	mu        sync.Mutex
	buckets   [historyMinutes]minuteBucket
	routes    map[string]*routeTracker
	recent    [recentReqCap]RequestLog
	recentIdx int
	recentLen int

	rtMu           sync.Mutex
	runtimeHistory [runtimeSampleCap]RuntimeSample
	rtIdx          int
	rtLen          int
}

var Default = NewCollector()

func NewCollector() *Collector {
	c := &Collector{
		startedAt: time.Now(),
		stopCh:    make(chan struct{}),
		routes:    make(map[string]*routeTracker),
	}
	c.recordRuntimeSample()
	go c.sampleRuntimeLoop()
	return c
}

func (c *Collector) Close() {
	c.stopOnce.Do(func() {
		close(c.stopCh)
	})
}

func (c *Collector) sampleRuntimeLoop() {
	ticker := time.NewTicker(runtimeInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			c.recordRuntimeSample()
		case <-c.stopCh:
			return
		}
	}
}

func readRuntimeSample() RuntimeSample {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	var lastPauseMs float64
	if ms.NumGC > 0 {
		lastIdx := (ms.NumGC + 255) % 256
		lastPauseMs = round2(float64(ms.PauseNs[lastIdx]) / float64(time.Millisecond))
	}
	return RuntimeSample{
		Timestamp:     time.Now().Unix(),
		HeapAlloc:     ms.HeapAlloc,
		HeapInuse:     ms.HeapInuse,
		HeapSys:       ms.HeapSys,
		Goroutines:    runtime.NumGoroutine(),
		NumGC:         ms.NumGC,
		LastGCPauseMs: lastPauseMs,
	}
}

func (c *Collector) recordRuntimeSample() {
	s := readRuntimeSample()
	c.rtMu.Lock()
	c.runtimeHistory[c.rtIdx] = s
	c.rtIdx = (c.rtIdx + 1) % runtimeSampleCap
	if c.rtLen < runtimeSampleCap {
		c.rtLen++
	}
	c.rtMu.Unlock()
}

func (c *Collector) IncRateLimitRejected() { c.rateLimitRejected.Add(1) }
func (c *Collector) IncImageCacheHit()     { c.imageCacheHits.Add(1) }
func (c *Collector) IncImageCacheMiss()    { c.imageCacheMisses.Add(1) }
func (c *Collector) IncImageResizeError()  { c.imageResizeErrors.Add(1) }
func (c *Collector) AddActiveResizes(d int64) {
	c.activeResizes.Add(d)
}
func (c *Collector) AddActiveStreams(d int64) {
	c.activeStreams.Add(d)
}

func (c *Collector) ActiveStreams() int64 {
	return c.activeStreams.Load()
}

func (c *Collector) SetClientIPResolver(fn func(*http.Request) string) {
	if fn == nil {
		c.clientIPResolver.Store(nil)
		return
	}
	c.clientIPResolver.Store(&fn)
}

func (c *Collector) resolveClientIP(r *http.Request) string {
	if fnPtr := c.clientIPResolver.Load(); fnPtr != nil && *fnPtr != nil {
		if ip := strings.TrimSpace((*fnPtr)(r)); ip != "" {
			return ip
		}
	}
	return extractRemoteIP(r.RemoteAddr)
}

func (c *Collector) RuntimeCurrent() RuntimeSample {
	return readRuntimeSample()
}

func (c *Collector) ImageMetrics() ImageCounters {
	return ImageCounters{
		CacheHits:     c.imageCacheHits.Load(),
		CacheMisses:   c.imageCacheMisses.Load(),
		ResizeErrors:  c.imageResizeErrors.Load(),
		ActiveResizes: c.activeResizes.Load(),
	}
}

func (c *Collector) Record(method, pattern, sanitizedPath string, status int, duration time.Duration, bytes int64, clientIP string) {
	c.recordAt(time.Now(), method, pattern, sanitizedPath, status, duration, bytes, clientIP)
}

func (c *Collector) recordAt(now time.Time, method, pattern, sanitizedPath string, status int, duration time.Duration, bytes int64, clientIP string) {
	if status <= 0 {
		status = http.StatusOK
	}
	if bytes < 0 {
		bytes = 0
	}
	if pattern == "" {
		pattern = "/*"
	}
	if method == "" {
		method = http.MethodGet
	}
	method = normalizeMethod(method)
	durMs := float64(duration) / float64(time.Millisecond)
	routeKey := method + " " + pattern

	c.totalRequests.Add(1)
	c.bytesOut.Add(bytes)
	switch {
	case status >= 200 && status < 300:
		c.status2xx.Add(1)
	case status >= 300 && status < 400:
		c.status3xx.Add(1)
	case status >= 400 && status < 500:
		c.status4xx.Add(1)
	case status >= 500:
		c.status5xx.Add(1)
	}

	unixMin := now.Unix() / 60
	slot := minuteSlot(unixMin)

	c.mu.Lock()
	defer c.mu.Unlock()

	b := &c.buckets[slot]
	if b.unixMinute != unixMin {
		b.unixMinute = unixMin
		b.requests = 0
		b.err4xx = 0
		b.err5xx = 0
		b.bytesOut = 0
		b.durations = b.durations[:0]
		b.durIdx = 0
	}
	b.requests++
	b.bytesOut += bytes
	if status >= 400 && status < 500 {
		b.err4xx++
	} else if status >= 500 {
		b.err5xx++
	}
	if len(b.durations) < bucketDurCap {
		b.durations = append(b.durations, durMs)
	} else {
		b.durations[b.durIdx] = durMs
		b.durIdx = (b.durIdx + 1) % bucketDurCap
	}

	rt, ok := c.routes[routeKey]
	if !ok {
		if len(c.routes) >= maxTrackedRoutes {
			routeKey = "OTHER /*"
			rt, ok = c.routes[routeKey]
		}
		if !ok {
			rt = &routeTracker{}
			c.routes[routeKey] = rt
		}
	}
	rt.count++
	rt.bytesOut += bytes
	rt.totalMs += durMs
	switch {
	case status >= 200 && status < 300:
		rt.status2xx++
	case status >= 300 && status < 400:
		rt.status3xx++
	case status >= 400 && status < 500:
		rt.status4xx++
	case status >= 500:
		rt.status5xx++
	}
	rt.durations[rt.durIdx] = durMs
	rt.durIdx = (rt.durIdx + 1) % routeDurCap
	if rt.durCount < routeDurCap {
		rt.durCount++
	}

	c.recent[c.recentIdx] = RequestLog{
		Timestamp:  now.Unix(),
		Method:     method,
		Route:      routeKey,
		Path:       sanitizedPath,
		Status:     status,
		DurationMs: round2(durMs),
		Bytes:      bytes,
		ClientIP:   clientIP,
	}
	c.recentIdx = (c.recentIdx + 1) % recentReqCap
	if c.recentLen < recentReqCap {
		c.recentLen++
	}
}

func (c *Collector) seriesLocked(now time.Time) []MinutePoint {
	currentMin := now.Unix() / 60
	startMin := currentMin - historyMinutes + 1
	out := make([]MinutePoint, historyMinutes)
	tmp := make([]float64, 0, bucketDurCap)

	for i := 0; i < historyMinutes; i++ {
		m := startMin + int64(i)
		slot := minuteSlot(m)
		b := &c.buckets[slot]
		pt := MinutePoint{UnixMinute: m}
		if b.unixMinute == m {
			pt.Requests = b.requests
			pt.Err4xx = b.err4xx
			pt.Err5xx = b.err5xx
			pt.BytesOut = b.bytesOut
			if len(b.durations) > 0 {
				tmp = append(tmp[:0], b.durations...)
				sort.Float64s(tmp)
				pt.P95Ms = round2(percentileSorted(tmp, 0.95))
			}
		}
		out[i] = pt
	}
	return out
}

func (c *Collector) routesLocked() []RouteMetric {
	out := make([]RouteMetric, 0, len(c.routes))
	tmp := make([]float64, 0, routeDurCap)
	for key, rt := range c.routes {
		var avg, p50, p95, p99 float64
		if rt.count > 0 {
			avg = round2(rt.totalMs / float64(rt.count))
		}
		if rt.durCount > 0 {
			tmp = append(tmp[:0], rt.durations[:rt.durCount]...)
			sort.Float64s(tmp)
			p50 = round2(percentileSorted(tmp, 0.50))
			p95 = round2(percentileSorted(tmp, 0.95))
			p99 = round2(percentileSorted(tmp, 0.99))
		}
		out = append(out, RouteMetric{
			Route:      key,
			Count:      rt.count,
			Status2xx:  rt.status2xx,
			Status3xx:  rt.status3xx,
			Status4xx:  rt.status4xx,
			Status5xx:  rt.status5xx,
			BytesOut:   rt.bytesOut,
			AvgMs:      avg,
			P50Ms:      p50,
			P95Ms:      p95,
			P99Ms:      p99,
			ErrorCount: rt.status4xx + rt.status5xx,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Route < out[j].Route
	})
	return out
}

func (c *Collector) recentLocked() []RequestLog {
	out := make([]RequestLog, 0, c.recentLen)
	for i := 0; i < c.recentLen; i++ {
		idx := (c.recentIdx - 1 - i + recentReqCap) % recentReqCap
		out = append(out, c.recent[idx])
	}
	return out
}

func (c *Collector) OverviewSnapshot() OverviewMetrics {
	now := time.Now()
	total := c.totalRequests.Load()
	s4 := c.status4xx.Load()
	s5 := c.status5xx.Load()
	var errRate float64
	if total > 0 {
		errRate = round2(float64(s4+s5) / float64(total) * 100.0)
	}

	c.mu.Lock()
	series := c.seriesLocked(now)
	routes := c.routesLocked()
	c.mu.Unlock()

	var reqLastMin int64
	if len(series) > 0 {
		reqLastMin = series[len(series)-1].Requests
	}
	if len(routes) > 8 {
		routes = routes[:8]
	}

	return OverviewMetrics{
		StartedAt:         c.startedAt.Unix(),
		UptimeSeconds:     int64(now.Sub(c.startedAt).Seconds()),
		TotalRequests:     total,
		RequestsLastMin:   reqLastMin,
		Status2xx:         c.status2xx.Load(),
		Status3xx:         c.status3xx.Load(),
		Status4xx:         s4,
		Status5xx:         s5,
		BytesOut:          c.bytesOut.Load(),
		RateLimitRejected: c.rateLimitRejected.Load(),
		ErrorRatePct:      errRate,
		ActiveStreams:     c.activeStreams.Load(),
		Series:            series,
		TopRoutes:         routes,
	}
}

func (c *Collector) TrafficSnapshot() TrafficMetrics {
	now := time.Now()
	c.mu.Lock()
	series := c.seriesLocked(now)
	routes := c.routesLocked()
	recent := c.recentLocked()
	c.mu.Unlock()

	return TrafficMetrics{
		TotalRequests:     c.totalRequests.Load(),
		Status2xx:         c.status2xx.Load(),
		Status3xx:         c.status3xx.Load(),
		Status4xx:         c.status4xx.Load(),
		Status5xx:         c.status5xx.Load(),
		BytesOut:          c.bytesOut.Load(),
		RateLimitRejected: c.rateLimitRejected.Load(),
		Series:            series,
		Routes:            routes,
		Recent:            recent,
	}
}

func (c *Collector) RuntimeSnapshot() RuntimeSnapshot {
	now := time.Now()
	current := readRuntimeSample()

	c.rtMu.Lock()
	history := make([]RuntimeSample, 0, c.rtLen)
	start := (c.rtIdx - c.rtLen + runtimeSampleCap) % runtimeSampleCap
	for i := 0; i < c.rtLen; i++ {
		history = append(history, c.runtimeHistory[(start+i)%runtimeSampleCap])
	}
	c.rtMu.Unlock()

	return RuntimeSnapshot{
		UptimeSeconds: int64(now.Sub(c.startedAt).Seconds()),
		StartedAt:     c.startedAt.Unix(),
		GoVersion:     runtime.Version(),
		NumCPU:        runtime.NumCPU(),
		Current:       current,
		History:       history,
	}
}

// sanitizeRequestURI redacts query parameters named "token" (case-insensitive)
// while keeping harmless parameters like page, limit, or wait visible.
func sanitizeRequestURI(u *url.URL) string {
	if u == nil {
		return "/"
	}
	if u.RawQuery == "" {
		return u.Path
	}
	q := u.Query()
	for k := range q {
		if strings.EqualFold(k, "token") {
			q.Set(k, "[REDACTED]")
		}
	}
	encoded := strings.ReplaceAll(q.Encode(), "%5BREDACTED%5D", "[REDACTED]")
	return u.Path + "?" + encoded
}

func extractRemoteIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}

type responseRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int64
	wroteHeader bool
}

func (rr *responseRecorder) WriteHeader(code int) {
	if !rr.wroteHeader {
		rr.status = code
		rr.wroteHeader = true
	}
	rr.ResponseWriter.WriteHeader(code)
}

func (rr *responseRecorder) Write(b []byte) (int, error) {
	if !rr.wroteHeader {
		rr.status = http.StatusOK
		rr.wroteHeader = true
	}
	n, err := rr.ResponseWriter.Write(b)
	rr.bytes += int64(n)
	return n, err
}

func (rr *responseRecorder) Flush() {
	if f, ok := rr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (rr *responseRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := rr.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, fmt.Errorf("underlying ResponseWriter does not support hijacking")
}

// Unwrap allows http.NewResponseController to reach the underlying writer
// (required by cdn.DownloadHandler and notifications.LongPollingHandler).
func (rr *responseRecorder) Unwrap() http.ResponseWriter {
	return rr.ResponseWriter
}

func (c *Collector) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)

		dur := time.Since(start)
		pattern := ""
		if rctx := chi.RouteContext(r.Context()); rctx != nil {
			pattern = rctx.RoutePattern()
		}
		if pattern == "" {
			pattern = "/*"
		}
		c.Record(r.Method, pattern, sanitizeRequestURI(r.URL), rec.status, dur, rec.bytes, c.resolveClientIP(r))
	})
}

func percentileSorted(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	if n == 1 {
		return sorted[0]
	}
	rank := p * float64(n-1)
	low := int(math.Floor(rank))
	high := int(math.Ceil(rank))
	if low == high {
		return sorted[low]
	}
	frac := rank - float64(low)
	return sorted[low] + frac*(sorted[high]-sorted[low])
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// Package-level helpers bound to Default.
func Middleware(next http.Handler) http.Handler { return Default.Middleware(next) }
func SetClientIPResolver(fn func(*http.Request) string) {
	Default.SetClientIPResolver(fn)
}
func IncRateLimitRejected()                    { Default.IncRateLimitRejected() }
func IncImageCacheHit()                        { Default.IncImageCacheHit() }
func IncImageCacheMiss()                       { Default.IncImageCacheMiss() }
func IncImageResizeError()                     { Default.IncImageResizeError() }
func AddActiveResizes(delta int64)             { Default.AddActiveResizes(delta) }
func AddActiveStreams(delta int64)             { Default.AddActiveStreams(delta) }
func ActiveStreams() int64                     { return Default.ActiveStreams() }
func RuntimeCurrent() RuntimeSample            { return Default.RuntimeCurrent() }
func OverviewSnapshot() OverviewMetrics        { return Default.OverviewSnapshot() }
func TrafficSnapshot() TrafficMetrics          { return Default.TrafficSnapshot() }
func RuntimeSnapshotData() RuntimeSnapshot     { return Default.RuntimeSnapshot() }
func GetImageCounters() ImageCounters          { return Default.ImageMetrics() }
