package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/org/s3-video-manager/internal/crypto"
	"github.com/org/s3-video-manager/internal/service"
	"github.com/org/s3-video-manager/internal/store"
)

type UploadHandler struct {
	store  store.Store
	encKey []byte
}

func NewUploadHandler(s store.Store, encKey []byte) *UploadHandler {
	return &UploadHandler{store: s, encKey: encKey}
}

// Presign handles POST /api/upload/presign
func (h *UploadHandler) Presign(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Filename    string `json:"filename"`
		ContentType string `json:"content_type"`
		Size        int64  `json:"size"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if !strings.HasPrefix(req.ContentType, "video/") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "content_type must be a video/* MIME type"})
		return
	}
	if req.Filename == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "filename is required"})
		return
	}

	s3cfg, err := loadS3Config(r.Context(), h.store, h.encKey)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "S3 not configured: " + err.Error()})
		return
	}

	svc, err := service.NewS3Service(s3cfg)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}

	result, err := svc.PresignPut(r.Context(), req.Filename, req.ContentType, req.Size, 15*time.Minute)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"upload_url": result.URL,
		"s3_key":     result.S3Key,
		"s3_bucket":  result.S3Bucket,
		"expires_at": result.ExpiresAt.UTC().Format(time.RFC3339),
	})
}

// Complete handles POST /api/upload/complete
func (h *UploadHandler) Complete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		S3Key           string `json:"s3_key"`
		S3Bucket        string `json:"s3_bucket"`
		Filename        string `json:"filename"`
		Size            int64  `json:"size"`
		DurationSeconds int64  `json:"duration_seconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if req.S3Key == "" || req.S3Bucket == "" || req.Filename == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "s3_key, s3_bucket and filename are required"})
		return
	}

	v, err := h.store.CreateVideo(r.Context(), store.CreateVideoInput{
		ID:              "v_" + uuid.NewString(),
		Name:            req.Filename,
		SizeBytes:       req.Size,
		DurationSeconds: req.DurationSeconds,
		S3Key:           req.S3Key,
		S3Bucket:        req.S3Bucket,
		Status:          "published",
		CreatedAt:       time.Now().UTC(),
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	// Append to Sheets — non-fatal if it fails.
	var sheetsRow int64
	sheetsRow, err = appendToSheets(r.Context(), h.store, h.encKey, v.ID, v.Name, v.SizeBytes, req.S3Key, req.S3Bucket)
	if err != nil {
		log.Printf("sheets append failed (non-fatal): %v", err)
	}

	resp := map[string]any{
		"video": videoResponse(v),
	}
	if sheetsRow > 0 {
		resp["sheets_row"] = sheetsRow
	}
	writeJSON(w, http.StatusCreated, resp)
}

// -------------------------------------------------------------------------
// Helpers
// -------------------------------------------------------------------------

func loadS3Config(ctx context.Context, st store.Store, encKey []byte) (service.S3Config, error) {
	encrypted, err := st.GetConfig(ctx, "s3")
	if err != nil {
		return service.S3Config{}, fmt.Errorf("not configured")
	}
	raw, err := crypto.Decrypt(encKey, encrypted)
	if err != nil {
		return service.S3Config{}, fmt.Errorf("decrypt config: %w", err)
	}
	var cfg service.S3Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return service.S3Config{}, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

func appendToSheets(ctx context.Context, st store.Store, encKey []byte, id, name string, sizeBytes int64, s3Key, s3Bucket string) (int64, error) {
	encrypted, err := st.GetConfig(ctx, "sheets")
	if err != nil {
		return 0, fmt.Errorf("sheets not configured")
	}
	raw, err := crypto.Decrypt(encKey, encrypted)
	if err != nil {
		return 0, fmt.Errorf("decrypt sheets config: %w", err)
	}
	var sheetsCfg struct {
		SpreadsheetID      string          `json:"spreadsheet_id"`
		SheetName          string          `json:"sheet_name"`
		ServiceAccountJSON json.RawMessage `json:"service_account_key"`
	}
	if err := json.Unmarshal([]byte(raw), &sheetsCfg); err != nil {
		return 0, fmt.Errorf("invalid sheets config")
	}
	if sheetsCfg.SpreadsheetID == "" || len(sheetsCfg.ServiceAccountJSON) == 0 {
		return 0, fmt.Errorf("sheets config incomplete")
	}

	svc, err := service.NewSheetsService(ctx, service.SheetsConfig{
		SpreadsheetID:      sheetsCfg.SpreadsheetID,
		SheetName:          sheetsCfg.SheetName,
		ServiceAccountJSON: []byte(sheetsCfg.ServiceAccountJSON),
	})
	if err != nil {
		return 0, err
	}

	s3Link := fmt.Sprintf("s3://%s/%s", s3Bucket, s3Key)
	return svc.AppendRow(ctx, []any{id, name, humanSize(sizeBytes), s3Link, "published"})
}
