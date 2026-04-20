package middleware

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ─── Security headers ────────────────────────────────────────────────────────

// SecurityHeaders sets defensive HTTP response headers on every response.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// ─── Rate limiter ────────────────────────────────────────────────────────────

// RateLimiter tracks per-IP request counts using a sliding window.
type RateLimiter struct {
	mu      sync.Mutex
	windows map[string][]time.Time
	limit   int
	window  time.Duration
}

// NewRateLimiter creates a RateLimiter that allows at most limit requests per
// windowSecs seconds from each unique IP.
func NewRateLimiter(limit, windowSecs int) *RateLimiter {
	return &RateLimiter{
		windows: make(map[string][]time.Time),
		limit:   limit,
		window:  time.Duration(windowSecs) * time.Second,
	}
}

// Limit returns a middleware that enforces the rate limit, responding 429 when
// exceeded.
func (rl *RateLimiter) Limit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		now := time.Now()

		rl.mu.Lock()
		timestamps := rl.windows[ip]
		cutoff := now.Add(-rl.window)
		// Prune expired timestamps.
		fresh := timestamps[:0]
		for _, t := range timestamps {
			if t.After(cutoff) {
				fresh = append(fresh, t)
			}
		}
		if len(fresh) >= rl.limit {
			rl.windows[ip] = fresh
			rl.mu.Unlock()
			w.Header().Set("Retry-After", fmt.Sprintf("%d", int(rl.window.Seconds())))
			http.Error(w, `{"error":"Too many requests"}`, http.StatusTooManyRequests)
			return
		}
		rl.windows[ip] = append(fresh, now)
		rl.mu.Unlock()

		next.ServeHTTP(w, r)
	})
}

// clientIP returns the real client IP from RemoteAddr only.
// X-Forwarded-For is intentionally ignored: trusting it unconditionally allows
// any client to spoof their IP and bypass per-IP rate limiting.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Cleanup removes window entries for IPs whose entire timestamp slice has
// expired. Call periodically (e.g. from a background goroutine) to prevent
// unbounded map growth when many unique IPs hit the rate-limited endpoint.
func (rl *RateLimiter) Cleanup() {
	now := time.Now()
	rl.mu.Lock()
	defer rl.mu.Unlock()
	cutoff := now.Add(-rl.window)
	for ip, timestamps := range rl.windows {
		fresh := timestamps[:0]
		for _, t := range timestamps {
			if t.After(cutoff) {
				fresh = append(fresh, t)
			}
		}
		if len(fresh) == 0 {
			delete(rl.windows, ip)
		} else {
			rl.windows[ip] = fresh
		}
	}
}

// WindowCount returns the number of IPs currently tracked. Useful in tests.
func (rl *RateLimiter) WindowCount() int {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	return len(rl.windows)
}

// ─── Structured JSON logger ──────────────────────────────────────────────────

// statusRecorder wraps ResponseWriter to capture the written status code.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (sr *statusRecorder) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

// Logger emits one structured JSON log line per request including: request ID,
// method, path, status code, and latency.
func Logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID := uuid.NewString()[:8]
		start := time.Now()
		sr := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(sr, r)

		userID, _ := r.Context().Value(UserIDKey).(string)
		slog.Info("request",
			"req_id", reqID,
			"method", r.Method,
			"path", r.URL.Path,
			"status", sr.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"user_id", userID,
		)
	})
}
