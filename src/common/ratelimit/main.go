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

		mu.Lock()
		if _, found := clients[ip]; !found {
			limitStr := env.Get("RATE_LIMIT", "30")
			limit, err := strconv.Atoi(limitStr)
			if err != nil {
				limit = 30 // fallback to 30;
			}
			clients[ip] = &client{
				limiter: rate.NewLimiter(rate.Every(time.Minute/time.Duration(limit)), limit),
			}
		}
		clients[ip].lastSeen = time.Now()

		if !clients[ip].limiter.Allow() {
			mu.Unlock()
			h := map[string]string{"Retry-After": "60"}
			response.JSON(w, http.StatusTooManyRequests, map[string]interface{}{
				"error":  "Too many requests",
				"status": http.StatusTooManyRequests,
			}, h)
			return
		}
		mu.Unlock()

		next.ServeHTTP(w, r)
	})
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
