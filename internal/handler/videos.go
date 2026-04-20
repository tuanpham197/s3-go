package handler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/org/s3-video-manager/internal/db"
	"github.com/org/s3-video-manager/internal/store"
)

type VideoHandler struct {
	store store.Store
}

func NewVideoHandler(s store.Store) *VideoHandler {
	return &VideoHandler{store: s}
}

// -------------------------------------------------------------------------
// Response shaping
// -------------------------------------------------------------------------

func videoResponse(v db.Video) map[string]any {
	s3Link := fmt.Sprintf("s3://%s/%s", v.S3Bucket, v.S3Key)
	return map[string]any{
		"id":        v.ID,
		"name":      v.Name,
		"size":      humanSize(v.SizeBytes),
		"duration":  formatDuration(v.DurationSeconds),
		"s3_link":   s3Link,
		"status":    v.Status,
		"date":      v.CreatedAt.UTC().Format("2006-01-02"),
		"time":      v.CreatedAt.UTC().Format("15:04"),
		"thumbnail": v.Thumbnail,
	}
}

func humanSize(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func formatDuration(secs int64) string {
	m := secs / 60
	s := secs % 60
	return fmt.Sprintf("%d:%02d", m, s)
}

// -------------------------------------------------------------------------
// Handlers
// -------------------------------------------------------------------------

// List handles GET /api/videos
func (h *VideoHandler) List(w http.ResponseWriter, r *http.Request) {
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

	videos, total, err := h.store.ListVideos(r.Context(), store.ListVideosFilter{
		Status: q.Get("status"),
		Page:   page,
		Limit:  limit,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	data := make([]map[string]any, len(videos))
	for i, v := range videos {
		data[i] = videoResponse(v)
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

var validStatuses = map[string]bool{
	"published":  true,
	"archived":   true,
	"processing": true,
}

// Create handles POST /api/videos
func (h *VideoHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name            string `json:"name"`
		Size            int64  `json:"size"`
		DurationSeconds int64  `json:"duration_seconds"`
		S3Key           string `json:"s3_key"`
		S3Bucket        string `json:"s3_bucket"`
		Thumbnail       string `json:"thumbnail"`
		Status          string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if req.Name == "" || req.S3Key == "" || req.S3Bucket == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name, s3_key and s3_bucket are required"})
		return
	}
	if req.Status == "" {
		req.Status = "published"
	}
	if !validStatuses[req.Status] {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "status must be one of: published, archived, processing"})
		return
	}

	v, err := h.store.CreateVideo(r.Context(), store.CreateVideoInput{
		ID:              "v_" + uuid.NewString(),
		Name:            req.Name,
		SizeBytes:       req.Size,
		DurationSeconds: req.DurationSeconds,
		S3Key:           req.S3Key,
		S3Bucket:        req.S3Bucket,
		Status:          req.Status,
		Thumbnail:       req.Thumbnail,
		CreatedAt:       time.Now().UTC(),
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusCreated, videoResponse(v))
}

// Get handles GET /api/videos/{id}
func (h *VideoHandler) Get(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	v, err := h.store.GetVideo(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Video not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, videoResponse(v))
}

// Update handles PATCH /api/videos/{id}
func (h *VideoHandler) Update(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	var req struct {
		Name            string `json:"name"`
		Status          string `json:"status"`
		Thumbnail       string `json:"thumbnail"`
		DurationSeconds int64  `json:"duration_seconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}

	if req.Status != "" && !validStatuses[req.Status] {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "status must be one of: published, archived, processing"})
		return
	}

	v, err := h.store.UpdateVideo(r.Context(), id, store.VideoPatch{
		Name:            req.Name,
		Status:          req.Status,
		Thumbnail:       req.Thumbnail,
		DurationSeconds: req.DurationSeconds,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Video not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, videoResponse(v))
}

// Delete handles DELETE /api/videos/{id}
func (h *VideoHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	err := h.store.DeleteVideo(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "Video not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
