package handler_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/org/s3-video-manager/internal/handler"
	"github.com/org/s3-video-manager/internal/store"
)

func uploadRouter(s store.Store) http.Handler {
	r := chi.NewRouter()
	uh := handler.NewUploadHandler(s, make([]byte, 32)) // zero key for tests
	r.Post("/api/upload/presign", uh.Presign)
	r.Post("/api/upload/complete", uh.Complete)
	return r
}

func TestPresign_InvalidContentType(t *testing.T) {
	s := store.NewInMemory(t)
	// No S3 config saved → presign should fail, but content_type validation
	// should fire first and return 400.
	body, _ := json.Marshal(map[string]interface{}{
		"filename":     "photo.png",
		"content_type": "image/png",
		"size":         1024,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/upload/presign", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	uploadRouter(s).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-video content_type, got %d", rec.Code)
	}
}

func TestPresign_MissingFilename(t *testing.T) {
	s := store.NewInMemory(t)
	body, _ := json.Marshal(map[string]interface{}{
		"content_type": "video/mp4",
		"size":         1024,
		// filename intentionally omitted
	})
	req := httptest.NewRequest(http.MethodPost, "/api/upload/presign", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	uploadRouter(s).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing filename, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestComplete_MissingRequiredFields(t *testing.T) {
	cases := []struct {
		name string
		body map[string]interface{}
	}{
		{"missing s3_key", map[string]interface{}{"s3_bucket": "b", "filename": "f.mp4"}},
		{"missing s3_bucket", map[string]interface{}{"s3_key": "k", "filename": "f.mp4"}},
		{"missing filename", map[string]interface{}{"s3_key": "k", "s3_bucket": "b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := store.NewInMemory(t)
			b, _ := json.Marshal(tc.body)
			req := httptest.NewRequest(http.MethodPost, "/api/upload/complete", bytes.NewReader(b))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			uploadRouter(s).ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestComplete_CreatesVideo(t *testing.T) {
	s := store.NewInMemory(t)
	// No sheets config saved — handler will log a non-fatal error and still
	// return 201 with the created video.

	body, _ := json.Marshal(map[string]interface{}{
		"s3_key":           "uploads/hero.mp4",
		"s3_bucket":        "my-bucket",
		"filename":         "hero.mp4",
		"size":             1048576,
		"duration_seconds": 90,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/upload/complete", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	uploadRouter(s).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp["video"] == nil {
		t.Fatal("expected video in response")
	}
}
