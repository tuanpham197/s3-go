package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/org/s3-video-manager/internal/handler"
	"github.com/org/s3-video-manager/internal/store"
)

func videoRouter(s store.Store) http.Handler {
	r := chi.NewRouter()
	vh := handler.NewVideoHandler(s)
	r.Get("/api/videos", vh.List)
	r.Post("/api/videos", vh.Create)
	r.Get("/api/videos/{id}", vh.Get)
	r.Patch("/api/videos/{id}", vh.Update)
	r.Delete("/api/videos/{id}", vh.Delete)
	return r
}

func TestVideoCreate(t *testing.T) {
	s := store.NewInMemory(t)
	body, _ := json.Marshal(map[string]interface{}{
		"name":             "hero.mp4",
		"size":             1048576,
		"duration_seconds": 120,
		"s3_key":           "uploads/hero.mp4",
		"s3_bucket":        "my-bucket",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/videos", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp["id"] == nil {
		t.Fatal("expected id in response")
	}
	if resp["s3_link"] == nil {
		t.Fatal("expected s3_link in response")
	}
}

func TestVideoGetNotFound(t *testing.T) {
	s := store.NewInMemory(t)
	req := httptest.NewRequest(http.MethodGet, "/api/videos/nope", nil)
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestVideoList(t *testing.T) {
	s := store.NewInMemory(t)
	ctx := context.Background()
	s.CreateVideo(ctx, store.CreateVideoInput{ //nolint
		ID: "v1", Name: "a.mp4", SizeBytes: 1, S3Key: "k", S3Bucket: "b",
		Status: "published", CreatedAt: time.Now().UTC(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/videos", nil)
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	data, ok := resp["data"].([]interface{})
	if !ok || len(data) == 0 {
		t.Fatal("expected non-empty data array")
	}
	if resp["pagination"] == nil {
		t.Fatal("expected pagination in response")
	}
}

func TestVideoDelete(t *testing.T) {
	s := store.NewInMemory(t)
	ctx := context.Background()
	s.CreateVideo(ctx, store.CreateVideoInput{ //nolint
		ID: "v_del", Name: "del.mp4", SizeBytes: 1, S3Key: "k", S3Bucket: "b",
		Status: "published", CreatedAt: time.Now().UTC(),
	})

	req := httptest.NewRequest(http.MethodDelete, "/api/videos/v_del", nil)
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", rec.Code)
	}

	// Subsequent GET returns 404
	req2 := httptest.NewRequest(http.MethodGet, "/api/videos/v_del", nil)
	rec2 := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", rec2.Code)
	}
}

func TestVideoDelete_NotFound(t *testing.T) {
	s := store.NewInMemory(t)
	req := httptest.NewRequest(http.MethodDelete, "/api/videos/ghost", nil)
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown id, got %d", rec.Code)
	}
}

func TestVideoGet_HappyPath(t *testing.T) {
	s := store.NewInMemory(t)
	ctx := context.Background()
	s.CreateVideo(ctx, store.CreateVideoInput{ //nolint
		ID: "v_get", Name: "clip.mp4", SizeBytes: 2097152, DurationSeconds: 90,
		S3Key: "uploads/clip.mp4", S3Bucket: "bucket", Status: "published",
		CreatedAt: time.Now().UTC(),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/videos/v_get", nil)
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp["id"] != "v_get" {
		t.Fatalf("expected id=v_get, got %v", resp["id"])
	}
	if resp["s3_link"] != "s3://bucket/uploads/clip.mp4" {
		t.Fatalf("expected s3_link=s3://bucket/uploads/clip.mp4, got %v", resp["s3_link"])
	}
	if resp["duration"] != "1:30" {
		t.Fatalf("expected duration=1:30, got %v", resp["duration"])
	}
	if resp["size"] != "2.0 MB" {
		t.Fatalf("expected size=2.0 MB, got %v", resp["size"])
	}
}

func TestVideoCreate_MissingRequiredFields(t *testing.T) {
	cases := []struct {
		name string
		body map[string]interface{}
	}{
		{"missing name", map[string]interface{}{"s3_key": "k", "s3_bucket": "b"}},
		{"missing s3_key", map[string]interface{}{"name": "v.mp4", "s3_bucket": "b"}},
		{"missing s3_bucket", map[string]interface{}{"name": "v.mp4", "s3_key": "k"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := store.NewInMemory(t)
			body, _ := json.Marshal(tc.body)
			req := httptest.NewRequest(http.MethodPost, "/api/videos", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			videoRouter(s).ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestVideoUpdate(t *testing.T) {
	s := store.NewInMemory(t)
	ctx := context.Background()
	s.CreateVideo(ctx, store.CreateVideoInput{ //nolint
		ID: "v_upd", Name: "old.mp4", SizeBytes: 1, S3Key: "k", S3Bucket: "b",
		Status: "published", CreatedAt: time.Now().UTC(),
	})

	body, _ := json.Marshal(map[string]interface{}{"name": "new.mp4", "status": "archived"})
	req := httptest.NewRequest(http.MethodPatch, "/api/videos/v_upd", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp["name"] != "new.mp4" {
		t.Fatalf("expected name=new.mp4, got %v", resp["name"])
	}
	if resp["status"] != "archived" {
		t.Fatalf("expected status=archived, got %v", resp["status"])
	}
}

func TestVideoUpdate_NotFound(t *testing.T) {
	s := store.NewInMemory(t)
	body, _ := json.Marshal(map[string]interface{}{"name": "x.mp4"})
	req := httptest.NewRequest(http.MethodPatch, "/api/videos/ghost", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestVideoCreate_InvalidStatus(t *testing.T) {
	s := store.NewInMemory(t)
	body, _ := json.Marshal(map[string]interface{}{
		"name": "v.mp4", "s3_key": "k", "s3_bucket": "b",
		"status": "hacked",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/videos", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid status, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestVideoUpdate_InvalidStatus(t *testing.T) {
	s := store.NewInMemory(t)
	ctx := context.Background()
	s.CreateVideo(ctx, store.CreateVideoInput{ //nolint
		ID: "v_st", Name: "a.mp4", SizeBytes: 1, S3Key: "k", S3Bucket: "b",
		Status: "published", CreatedAt: time.Now().UTC(),
	})
	body, _ := json.Marshal(map[string]interface{}{"status": "evil"})
	req := httptest.NewRequest(http.MethodPatch, "/api/videos/v_st", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid status, got %d", rec.Code)
	}
}

func TestVideoCreate_IDIsFullUUID(t *testing.T) {
	s := store.NewInMemory(t)
	body, _ := json.Marshal(map[string]interface{}{
		"name": "v.mp4", "s3_key": "k", "s3_bucket": "b",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/videos", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rec.Code)
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	id, _ := resp["id"].(string)
	// Full UUID prefix format: "v_" + 36-char UUID = 38 chars
	if len(id) < 30 {
		t.Fatalf("expected full UUID id (len>=30), got %q (len=%d)", id, len(id))
	}
}

func TestVideoList_LimitCapped(t *testing.T) {
	s := store.NewInMemory(t)
	req := httptest.NewRequest(http.MethodGet, "/api/videos?limit=99999", nil)
	rec := httptest.NewRecorder()
	videoRouter(s).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	pagination := resp["pagination"].(map[string]interface{})
	limit := int(pagination["limit"].(float64))
	if limit > 100 {
		t.Fatalf("expected limit capped at 100, got %d", limit)
	}
}
