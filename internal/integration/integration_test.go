// Package integration contains end-to-end tests that spin up a real HTTP
// server backed by an in-memory SQLite database and exercise complete request
// flows through all middleware layers.
package integration_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	_ "modernc.org/sqlite"

	"github.com/org/s3-video-manager/config"
	"github.com/org/s3-video-manager/internal/handler"
	"github.com/org/s3-video-manager/internal/middleware"
	"github.com/org/s3-video-manager/internal/store"
)

// schema duplicated here to avoid embedding; keep in sync with db/schema.sql.
const schema = `
CREATE TABLE IF NOT EXISTS videos (
    id TEXT PRIMARY KEY, name TEXT NOT NULL, size_bytes INTEGER NOT NULL,
    duration_seconds INTEGER NOT NULL DEFAULT 0, s3_key TEXT NOT NULL,
    s3_bucket TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'published',
    thumbnail TEXT NOT NULL DEFAULT '', created_at DATETIME NOT NULL DEFAULT (datetime('now'))
);
CREATE TABLE IF NOT EXISTS sync_entries (
    id TEXT PRIMARY KEY, started_at DATETIME NOT NULL, completed_at DATETIME,
    status TEXT NOT NULL DEFAULT 'running', videos_added INTEGER NOT NULL DEFAULT 0,
    videos_failed INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS config (key TEXT PRIMARY KEY, value TEXT NOT NULL);
`

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	cfg := config.Config{
		JWTSecret:     "test-secret-key",
		AdminEmail:    "admin@test.com",
		AdminPassword: "testpass",
		EncryptionKey: make([]byte, 32), // zero key for tests
		AllowedOrigin: "*",
	}

	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if _, err := conn.Exec(schema); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	st := store.New(conn)

	authHandler := handler.NewAuthHandler(cfg)
	videoHandler := handler.NewVideoHandler(st)
	uploadHandler := handler.NewUploadHandler(st, cfg.EncryptionKey)
	intHandler := handler.NewIntegrationsHandler(st, cfg.EncryptionKey)
	syncHandler := handler.NewSyncHandler(st, cfg.EncryptionKey)

	r := chi.NewRouter()
	r.Use(chimiddleware.Recoverer)
	r.Use(middleware.SecurityHeaders)
	r.Use(middleware.CORS(cfg.AllowedOrigin))

	r.Get("/healthz", handler.NewHealthzHandler(conn))
	r.With(middleware.NewRateLimiter(5, 60).Limit).Post("/api/auth/login", authHandler.Login)

	r.Group(func(r chi.Router) {
		r.Use(middleware.RequireAuth(cfg.JWTSecret, authHandler.Denylist()))
		r.Post("/api/auth/logout", authHandler.Logout)
		r.Get("/api/auth/session", authHandler.Session)
		r.Get("/api/videos", videoHandler.List)
		r.Post("/api/videos", videoHandler.Create)
		r.Get("/api/videos/{id}", videoHandler.Get)
		r.Patch("/api/videos/{id}", videoHandler.Update)
		r.Delete("/api/videos/{id}", videoHandler.Delete)
		r.Post("/api/upload/presign", uploadHandler.Presign)
		r.Post("/api/upload/complete", uploadHandler.Complete)
		r.Get("/api/integrations/s3", intHandler.GetS3Config)
		r.Put("/api/integrations/s3", intHandler.SaveS3Config)
		r.Get("/api/integrations/sheets", intHandler.GetSheetsConfig)
		r.Put("/api/integrations/sheets", intHandler.SaveSheetsConfig)
		r.Post("/api/sync", syncHandler.Trigger)
		r.Get("/api/sync/history", syncHandler.History)
	})

	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv, cfg.AdminEmail + ":" + cfg.AdminPassword
}

// login is a helper that logs in and returns the JWT token.
func login(t *testing.T, srv *httptest.Server, email, password string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	resp, err := http.Post(srv.URL+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("login request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login: expected 200, got %d", resp.StatusCode)
	}
	var result map[string]any
	json.NewDecoder(resp.Body).Decode(&result)
	token, _ := result["sessionToken"].(string)
	if token == "" {
		t.Fatal("login: no sessionToken in response")
	}
	return token
}

func authedRequest(method, url, token string, body []byte) (*http.Request, error) {
	var bodyReader *bytes.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	} else {
		bodyReader = bytes.NewReader(nil)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

// ─── Tests ───────────────────────────────────────────────────────────────────

func TestHealthz(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz: expected 200, got %d", resp.StatusCode)
	}
}

func TestSecurityHeadersPresent(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, _ := http.Get(srv.URL + "/healthz")
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options: want nosniff, got %q", got)
	}
	if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options: want DENY, got %q", got)
	}
}

func TestAuthFlow(t *testing.T) {
	srv, creds := newTestServer(t)

	// Wrong credentials → 401
	body, _ := json.Marshal(map[string]string{"email": "bad@test.com", "password": "wrong"})
	resp, _ := http.Post(srv.URL+"/api/auth/login", "application/json", bytes.NewReader(body))
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad login: expected 401, got %d", resp.StatusCode)
	}

	// Good credentials → 200 + token
	email := creds[:len(creds)-len(":testpass")]
	token := login(t, srv, email, "testpass")

	// Session → 200
	req, _ := authedRequest(http.MethodGet, srv.URL+"/api/auth/session", token, nil)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("session: expected 200, got %d", resp.StatusCode)
	}

	// Logout → 204
	req, _ = authedRequest(http.MethodPost, srv.URL+"/api/auth/logout", token, nil)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout: expected 204, got %d", resp.StatusCode)
	}

	// Session after logout → 401
	req, _ = authedRequest(http.MethodGet, srv.URL+"/api/auth/session", token, nil)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("session after logout: expected 401, got %d", resp.StatusCode)
	}
}

func TestVideoCRUD(t *testing.T) {
	srv, _ := newTestServer(t)
	token := login(t, srv, "admin@test.com", "testpass")

	// Create
	createBody, _ := json.Marshal(map[string]any{
		"name": "demo.mp4", "size": 512000, "duration_seconds": 30,
		"s3_key": "uploads/demo.mp4", "s3_bucket": "test-bucket",
	})
	req, _ := authedRequest(http.MethodPost, srv.URL+"/api/videos", token, createBody)
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create video: expected 201, got %d", resp.StatusCode)
	}
	var created map[string]any
	json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()
	videoID := created["id"].(string)
	if created["s3_link"] == nil {
		t.Fatal("create video: missing s3_link")
	}

	// Get
	req, _ = authedRequest(http.MethodGet, srv.URL+"/api/videos/"+videoID, token, nil)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get video: expected 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// List
	req, _ = authedRequest(http.MethodGet, srv.URL+"/api/videos", token, nil)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list videos: expected 200, got %d", resp.StatusCode)
	}
	var listed map[string]any
	json.NewDecoder(resp.Body).Decode(&listed)
	resp.Body.Close()
	if listed["pagination"] == nil {
		t.Fatal("list videos: missing pagination")
	}

	// Patch
	patchBody, _ := json.Marshal(map[string]string{"name": "demo_final.mp4"})
	req, _ = authedRequest(http.MethodPatch, srv.URL+"/api/videos/"+videoID, token, patchBody)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch video: expected 200, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// Delete
	req, _ = authedRequest(http.MethodDelete, srv.URL+"/api/videos/"+videoID, token, nil)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete video: expected 204, got %d", resp.StatusCode)
	}

	// Get after delete → 404
	req, _ = authedRequest(http.MethodGet, srv.URL+"/api/videos/"+videoID, token, nil)
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("get after delete: expected 404, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestRateLimit_Login(t *testing.T) {
	srv, _ := newTestServer(t)
	// The test server uses limit=5; send 6 attempts with wrong password.
	body, _ := json.Marshal(map[string]string{"email": "admin@test.com", "password": "wrong"})
	var lastCode int
	for i := range 6 {
		resp, _ := http.Post(srv.URL+"/api/auth/login", "application/json", bytes.NewReader(body))
		lastCode = resp.StatusCode
		resp.Body.Close()
		_ = i
	}
	if lastCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after 6 attempts, got %d", lastCode)
	}
}

func TestPresign_InvalidContentTypeE2E(t *testing.T) {
	srv, _ := newTestServer(t)
	token := login(t, srv, "admin@test.com", "testpass")

	body, _ := json.Marshal(map[string]any{
		"filename": "photo.jpg", "content_type": "image/jpeg", "size": 1024,
	})
	req, _ := authedRequest(http.MethodPost, srv.URL+"/api/upload/presign", token, body)
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for image content_type, got %d", resp.StatusCode)
	}
	resp.Body.Close()
}

func TestSyncTrigger_E2E(t *testing.T) {
	srv, _ := newTestServer(t)
	token := login(t, srv, "admin@test.com", "testpass")

	req, _ := authedRequest(http.MethodPost, srv.URL+"/api/sync", token, nil)
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", resp.StatusCode)
	}
	var result map[string]any
	json.NewDecoder(resp.Body).Decode(&result)
	resp.Body.Close()
	if result["sync_id"] == nil {
		t.Fatal("expected sync_id")
	}
}

func TestUnauthenticated_ProtectedRoute(t *testing.T) {
	srv, _ := newTestServer(t)
	resp, _ := http.Get(srv.URL + "/api/videos")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}
}
