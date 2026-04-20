package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/org/s3-video-manager/internal/handler"
	"github.com/org/s3-video-manager/internal/store"
)

func syncRouter(s store.Store) http.Handler {
	r := chi.NewRouter()
	sh := handler.NewSyncHandler(s, make([]byte, 32)) // zero key for tests
	r.Post("/api/sync", sh.Trigger)
	r.Get("/api/sync/history", sh.History)
	return r
}

func TestTriggerSync_Returns202(t *testing.T) {
	s := store.NewInMemory(t)
	req := httptest.NewRequest(http.MethodPost, "/api/sync", nil)
	rec := httptest.NewRecorder()
	syncRouter(s).ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	if resp["sync_id"] == nil {
		t.Fatal("expected sync_id in response")
	}
	if resp["status"] != "running" {
		t.Fatalf("expected status=running, got %v", resp["status"])
	}
}

func TestSyncHistory_ReturnsList(t *testing.T) {
	s := store.NewInMemory(t)
	// Pre-create a finished entry.
	now := time.Now().UTC()
	s.CreateSyncEntry(t.Context(), store.CreateSyncEntryInput{ //nolint
		ID: "sync_01", StartedAt: now, Status: "success",
	})

	req := httptest.NewRequest(http.MethodGet, "/api/sync/history", nil)
	rec := httptest.NewRecorder()
	syncRouter(s).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp map[string]interface{}
	json.NewDecoder(rec.Body).Decode(&resp)
	data, ok := resp["data"].([]interface{})
	if !ok || len(data) == 0 {
		t.Fatal("expected non-empty data in history response")
	}
}
