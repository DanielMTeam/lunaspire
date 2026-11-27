package ratelimit

import (
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"lunaspire/src/common/env"
	"lunaspire/src/common/response"

	"golang.org/x/time/rate"
)

type client struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

var (
	clients = make(map[string]*client)
	mu      sync.Mutex
)

func init() {
	go cleanupClients()
}

func RateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}

		if Allow(w, "ip:"+ip, "RATE_LIMIT") {
			next.ServeHTTP(w, r)
		}
	})
}

func Allow(w http.ResponseWriter, key, setting string) bool {
	mu.Lock()
	entry := clients[key]
	if entry == nil {
		limit, err := strconv.Atoi(env.Get(setting, "30"))
		if err != nil || limit <= 0 {
			limit = 30
		}
		entry = &client{limiter: rate.NewLimiter(rate.Every(time.Minute/time.Duration(limit)), limit)}
		clients[key] = entry
	}
	entry.lastSeen = time.Now()
	allowed := entry.limiter.Allow()
	mu.Unlock()
	if !allowed {
		response.JSON(w, http.StatusTooManyRequests, map[string]interface{}{
			"error":  "Too many requests",
			"status": http.StatusTooManyRequests,
		}, map[string]string{"Retry-After": "60"})
	}
	return allowed
}

func cleanupClients() {
	for {
		time.Sleep(time.Minute)
		mu.Lock()
		for ip, c := range clients {
			if time.Since(c.lastSeen) > 3*time.Minute {
				delete(clients, ip)
			}
		}
		mu.Unlock()
	}
}
