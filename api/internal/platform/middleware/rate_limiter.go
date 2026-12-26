package middleware

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"billboard-backent/api/internal/platform/httpkit"
)

type ipBucket struct {
	tokens     float64
	lastRefill time.Time
}

// PerIPRateLimiter enforces a fixed-rate token bucket per client IP in memory.
// At multi-instance scale (10k+ users), swap backing storage for Redis/Upstash.
type PerIPRateLimiter struct {
	mu          sync.Mutex
	buckets     map[string]*ipBucket
	capacity    float64
	refillPerMs float64
	lastSweep   time.Time
}

func NewPerIPRateLimiter(requestsPerMinute int) *PerIPRateLimiter {
	if requestsPerMinute <= 0 {
		requestsPerMinute = 60
	}
	return &PerIPRateLimiter{
		buckets:     make(map[string]*ipBucket),
		capacity:    float64(requestsPerMinute),
		refillPerMs: float64(requestsPerMinute) / 60_000.0,
		lastSweep:   time.Now(),
	}
}

func (rl *PerIPRateLimiter) LimitRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := extractClientIP(r)
		allowed, retrySeconds := rl.takeToken(ip, time.Now())
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retrySeconds))
			httpkit.WriteError(w, http.StatusTooManyRequests, "rate_limited", "Too many requests. Please slow down and try again.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (rl *PerIPRateLimiter) takeToken(ip string, now time.Time) (bool, int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	if now.Sub(rl.lastSweep) > 5*time.Minute {
		for k, b := range rl.buckets {
			if now.Sub(b.lastRefill) > 10*time.Minute {
				delete(rl.buckets, k)
			}
		}
		rl.lastSweep = now
	}

	b, ok := rl.buckets[ip]
	if !ok {
		rl.buckets[ip] = &ipBucket{tokens: rl.capacity - 1, lastRefill: now}
		return true, 0
	}

	elapsedMs := float64(now.Sub(b.lastRefill).Milliseconds())
	b.tokens = minFloat(rl.capacity, b.tokens+elapsedMs*rl.refillPerMs)
	b.lastRefill = now

	if b.tokens < 1.0 {
		missing := 1.0 - b.tokens
		waitSec := int(missing/(rl.refillPerMs*1000.0)) + 1
		if waitSec < 1 {
			waitSec = 1
		}
		return false, waitSec
	}
	b.tokens -= 1.0
	return true, 0
}

func extractClientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		return strings.TrimSpace(strings.Split(xff, ",")[0])
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	return r.RemoteAddr
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
