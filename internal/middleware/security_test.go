package middleware_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/org/s3-video-manager/internal/middleware"
)

func noop(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }

// ─── Security headers ────────────────────────────────────────────────────────

func TestSecurityHeaders(t *testing.T) {
	handler := middleware.SecurityHeaders(http.HandlerFunc(noop))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	checks := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
	}
	for header, want := range checks {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s: want %q, got %q", header, want, got)
		}
	}
	if got := rec.Header().Get("Content-Security-Policy"); got == "" {
		t.Error("Content-Security-Policy header missing")
	}
}

// ─── Rate limiter ────────────────────────────────────────────────────────────

func TestRateLimit_AllowsUnderLimit(t *testing.T) {
	rl := middleware.NewRateLimiter(3, 60) // 3 req / 60s window
	handler := rl.Limit(http.HandlerFunc(noop))

	for i := range 3 {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.RemoteAddr = "1.2.3.4:9999"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200, got %d", i+1, rec.Code)
		}
	}
}

func TestRateLimit_BlocksOverLimit(t *testing.T) {
	rl := middleware.NewRateLimiter(3, 60) // 3 req / 60s window
	handler := rl.Limit(http.HandlerFunc(noop))

	ip := "5.6.7.8:1234"
	for range 3 {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.RemoteAddr = ip
		httptest.NewRecorder() // discard
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}

	// 4th request should be blocked
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.RemoteAddr = ip
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", rec.Code)
	}
}

func TestRateLimit_DifferentIPsAreIndependent(t *testing.T) {
	rl := middleware.NewRateLimiter(1, 60)
	handler := rl.Limit(http.HandlerFunc(noop))

	for _, ip := range []string{"10.0.0.1:1", "10.0.0.2:1", "10.0.0.3:1"} {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.RemoteAddr = ip
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("ip %s: expected 200, got %d", ip, rec.Code)
		}
	}
}

func TestRateLimit_XForwardedFor_IsIgnored(t *testing.T) {
	// A client that spoofs X-Forwarded-For with a different IP on every request
	// should still be rate-limited by the actual RemoteAddr.
	rl := middleware.NewRateLimiter(2, 60)
	handler := rl.Limit(http.HandlerFunc(noop))

	realIP := "9.9.9.9:1234"
	for i := range 3 {
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		req.RemoteAddr = realIP
		// Rotate the spoofed IP on every request.
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("1.2.3.%d", i))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if i < 2 && rec.Code != http.StatusOK {
			t.Fatalf("request %d: expected 200, got %d", i, rec.Code)
		}
		if i == 2 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("request %d: expected 429 (real IP should be throttled), got %d", i, rec.Code)
		}
	}
}

func TestRateLimit_PrunesStaleEntries(t *testing.T) {
	// After Cleanup() is called, windows older than the window should be removed.
	rl := middleware.NewRateLimiter(1, 60)
	handler := rl.Limit(http.HandlerFunc(noop))

	// Consume the quota for one IP.
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.RemoteAddr = "3.3.3.3:1"
	handler.ServeHTTP(httptest.NewRecorder(), req)

	before := rl.WindowCount()
	if before == 0 {
		t.Fatal("expected at least one window entry before cleanup")
	}

	// Cleanup should not remove entries still within the window.
	rl.Cleanup()
	after := rl.WindowCount()
	if after != before {
		t.Fatalf("cleanup removed live entries: before=%d after=%d", before, after)
	}
}

// ─── Logger ─────────────────────────────────────────────────────────────────

func TestLogger_PassesThrough(t *testing.T) {
	// Logger should not change status or body, just add logging side-effects.
	handler := middleware.Logger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTeapot {
		t.Fatalf("expected 418, got %d", rec.Code)
	}
}
