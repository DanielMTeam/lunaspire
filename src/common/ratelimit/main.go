package ratelimit

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"lunaspire/src/common/env"
	"lunaspire/src/common/metrics"
	"lunaspire/src/common/response"
	"lunaspire/src/common/types"

	"golang.org/x/time/rate"
)

type client struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

const (
	defaultRateLimit  = 30
	defaultMaxClients = 10000
	clientEntryTTL    = 3 * time.Minute
	cleanupInterval   = time.Minute
)

var (
	clients        = make(map[string]*client)
	mu             sync.Mutex
	trustedProxies []netip.Prefix
	realIPHeader   string
	maxClients     int
	totalRejected  atomic.Int64
)

func Stats() types.RateLimitStats {
	defLimit, defDisabled := parseLimit("RATE_LIMIT")
	svcLimit, svcDisabled := parseLimit("NOTIFICATION_SERVICE_RATE_LIMIT")

	mu.Lock()
	tracked := len(clients)
	mc := maxClients
	proxyCount := len(trustedProxies)
	hdr := realIPHeader
	mu.Unlock()

	return types.RateLimitStats{
		TrackedClients:    tracked,
		MaxClients:        mc,
		DefaultLimitRPM:   defLimit,
		DefaultDisabled:   defDisabled,
		ServiceLimitRPM:   svcLimit,
		ServiceDisabled:   svcDisabled,
		TotalRejected:     totalRejected.Load(),
		TrustedProxyCount: proxyCount,
		RealIPHeader:      hdr,
	}
}

func init() {
	configureFromEnv()
	go cleanupClients()
}

func configureFromEnv() {
	realIPHeader = strings.TrimSpace(env.Get("REAL_IP_HEADER", "CF-Connecting-IP"))
	trustedProxies = parseTrustedProxies(env.Get("TRUSTED_PROXY_CIDRS", ""))

	mc, err := strconv.Atoi(env.Get("RATE_LIMIT_MAX_CLIENTS", strconv.Itoa(defaultMaxClients)))
	if err != nil || mc <= 0 {
		mc = defaultMaxClients
	}
	maxClients = mc
}

func parseTrustedProxies(raw string) []netip.Prefix {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var prefixes []netip.Prefix
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if p, err := netip.ParsePrefix(part); err == nil {
			prefixes = append(prefixes, p)
			continue
		}
		if addr, err := netip.ParseAddr(part); err == nil {
			bits := 32
			if addr.Is6() {
				bits = 128
			}
			prefixes = append(prefixes, netip.PrefixFrom(addr, bits))
		}
	}
	return prefixes
}

func isTrustedProxy(addr netip.Addr) bool {
	for _, prefix := range trustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// walk right-to-left so spoofed left-most xff entries get ignored
func extractHeaderIP(val string) (string, bool) {
	parts := strings.Split(val, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		candidate := strings.TrimSpace(parts[i])
		if candidate == "" {
			continue
		}
		addr, err := netip.ParseAddr(candidate)
		if err != nil {
			continue
		}
		if !isTrustedProxy(addr) {
			return addr.String(), true
		}
	}
	return "", false
}

func ClientIP(r *http.Request) (string, error) {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		// handle bare ip addresses in tests
		if _, parseErr := netip.ParseAddr(r.RemoteAddr); parseErr == nil {
			peer = r.RemoteAddr
		} else {
			return "", err
		}
	}

	peerAddr, err := netip.ParseAddr(peer)
	if err != nil || len(trustedProxies) == 0 || !isTrustedProxy(peerAddr) {
		return peer, nil
	}

	if realIPHeader != "" {
		if ip, ok := extractHeaderIP(r.Header.Get(realIPHeader)); ok {
			return ip, nil
		}
	}
	if ip, ok := extractHeaderIP(r.Header.Get("X-Forwarded-For")); ok {
		return ip, nil
	}

	return peer, nil
}

func parseLimit(setting string) (int, bool) {
	raw := env.Get(setting, strconv.Itoa(defaultRateLimit))
	limit, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return defaultRateLimit, false
	}
	if limit <= 0 {
		return 0, true // explicitly disabled
	}
	return limit, false
}

func RateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, err := ClientIP(r)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		if Allow(w, "ip:"+ip, "RATE_LIMIT") {
			next.ServeHTTP(w, r)
		}
	})
}

func allowKey(key string, limit int) bool {
	now := time.Now()

	mu.Lock()
	defer mu.Unlock()

	entry := clients[key]
	if entry == nil {
		if len(clients) >= maxClients {
			evictStaleLocked(now)
			if len(clients) >= maxClients {
				return false
			}
		}
		entry = &client{
			limiter: rate.NewLimiter(rate.Every(time.Minute/time.Duration(limit)), limit),
		}
		clients[key] = entry
	}
	entry.lastSeen = now
	return entry.limiter.Allow()
}

func Allow(w http.ResponseWriter, key, setting string) bool {
	limit, disabled := parseLimit(setting)
	if disabled {
		return true
	}

	allowed := allowKey(key, limit)
	if !allowed {
		totalRejected.Add(1)
		metrics.IncRateLimitRejected()
		response.JSON(w, http.StatusTooManyRequests, map[string]interface{}{
			"error":  "Too many requests",
			"status": http.StatusTooManyRequests,
		}, map[string]string{"Retry-After": "60"})
	}
	return allowed
}

func evictStaleLocked(now time.Time) {
	for k, c := range clients {
		if now.Sub(c.lastSeen) > clientEntryTTL {
			delete(clients, k)
		}
	}
}

func cleanupClients() {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	for now := range ticker.C {
		mu.Lock()
		evictStaleLocked(now)
		mu.Unlock()
	}
}
