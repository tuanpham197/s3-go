package handler

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/org/s3-video-manager/internal/service"
	"github.com/org/s3-video-manager/internal/store"
)

type SyncHandler struct {
	store  store.Store
	encKey []byte
}

func NewSyncHandler(s store.Store, encKey []byte) *SyncHandler {
	return &SyncHandler{store: s, encKey: encKey}
}

// Trigger handles POST /api/sync
func (h *SyncHandler) Trigger(w http.ResponseWriter, r *http.Request) {
	syncID := "sync_" + uuid.NewString()
	now := time.Now().UTC()

	entry, err := h.store.CreateSyncEntry(r.Context(), store.CreateSyncEntryInput{
		ID:        syncID,
		StartedAt: now,
		Status:    "running",
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	// Launch sync in a background goroutine; response is immediate.
	// Background context so the goroutine isn't cancelled when the HTTP request ends.
	go service.RunSync(context.Background(), h.store, h.encKey, syncID)

	writeJSON(w, http.StatusAccepted, map[string]any{
		"sync_id":    entry.ID,
		"started_at": entry.StartedAt.UTC().Format(time.RFC3339),
		"status":     entry.Status,
	})
}

// History handles GET /api/sync/history
func (h *SyncHandler) History(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	entries, total, err := h.store.ListSyncHistory(r.Context(), page, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	data := make([]map[string]any, len(entries))
	for i, e := range entries {
		item := map[string]any{
			"id":            e.ID,
			"started_at":    e.StartedAt.UTC().Format(time.RFC3339),
			"status":        e.Status,
			"videos_added":  e.VideosAdded,
			"videos_failed": e.VideosFailed,
		}
		if e.CompletedAt != nil {
			item["completed_at"] = e.CompletedAt.UTC().Format(time.RFC3339)
		}
		data[i] = item
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"data": data,
		"pagination": map[string]any{
			"page":  page,
			"limit": limit,
			"total": total,
		},
	})
}
