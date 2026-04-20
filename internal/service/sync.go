package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/org/s3-video-manager/internal/crypto"
	"github.com/org/s3-video-manager/internal/store"
)

// RunSync performs a full S3→Sheets reconcile. It lists all objects in the S3
// bucket, checks which keys are not yet in the DB, creates Video records for
// them, and appends rows to Google Sheets.
//
// It is designed to be called from a goroutine. Progress is persisted to store
// so callers can poll via GET /api/sync/history.
func RunSync(ctx context.Context, st store.Store, encKey []byte, syncID string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("sync %s panicked: %v", syncID, r)
			finishSync(ctx, st, syncID, "failed", 0, 0)
		}
	}()

	// Load S3 config.
	s3Cfg, err := loadCfg[S3Config](ctx, st, encKey, "s3")
	if err != nil {
		finishSync(ctx, st, syncID, "failed", 0, 0)
		log.Printf("sync %s: S3 config missing: %v", syncID, err)
		return
	}

	s3Svc, err := NewS3Service(s3Cfg)
	if err != nil {
		finishSync(ctx, st, syncID, "failed", 0, 0)
		return
	}

	// Load Sheets config (optional — missing means we skip sheet writes).
	type sheetsStoredCfg struct {
		SpreadsheetID      string `json:"spreadsheet_id"`
		SheetName          string `json:"sheet_name"`
		ServiceAccountJSON string `json:"service_account_key"`
	}
	var sheetsSvc *SheetsService
	if sc, err := loadCfg[sheetsStoredCfg](ctx, st, encKey, "sheets"); err == nil && sc.SpreadsheetID != "" {
		if svc, err := NewSheetsService(ctx, SheetsConfig{
			SpreadsheetID:      sc.SpreadsheetID,
			SheetName:          sc.SheetName,
			ServiceAccountJSON: []byte(sc.ServiceAccountJSON),
		}); err == nil {
			sheetsSvc = svc
		}
	}

	// List S3 objects.
	keys, err := s3Svc.ListObjects(ctx)
	if err != nil {
		finishSync(ctx, st, syncID, "failed", 0, 0)
		log.Printf("sync %s: list objects: %v", syncID, err)
		return
	}

	// Build set of known S3 keys from DB.
	existing, _, err := st.ListVideos(ctx, store.ListVideosFilter{Limit: 10000})
	if err != nil {
		finishSync(ctx, st, syncID, "failed", 0, 0)
		return
	}
	known := make(map[string]struct{}, len(existing))
	for _, v := range existing {
		known[v.S3Key] = struct{}{}
	}

	var added, failed int64
	for _, key := range keys {
		if _, ok := known[key]; ok {
			continue // already in DB
		}
		v, err := st.CreateVideo(ctx, store.CreateVideoInput{
			ID:        "v_" + uuid.NewString()[:8],
			Name:      key,
			S3Key:     key,
			S3Bucket:  s3Cfg.Bucket,
			Status:    "published",
			CreatedAt: time.Now().UTC(),
		})
		if err != nil {
			log.Printf("sync %s: create video for %s: %v", syncID, key, err)
			failed++
			continue
		}
		added++

		if sheetsSvc != nil {
			if _, err := sheetsSvc.AppendRow(ctx, []any{v.ID, v.Name, "—", fmt.Sprintf("s3://%s/%s", s3Cfg.Bucket, key), "published"}); err != nil {
				log.Printf("sync %s: sheets append for %s: %v", syncID, key, err)
			}
		}
	}

	status := "success"
	if failed > 0 {
		status = "partial_failure"
	}
	finishSync(ctx, st, syncID, status, added, failed)
}

func finishSync(ctx context.Context, st store.Store, syncID, status string, added, failed int64) {
	now := time.Now().UTC()
	if err := st.UpdateSyncEntry(ctx, syncID, store.SyncPatch{
		CompletedAt:  &now,
		Status:       status,
		VideosAdded:  added,
		VideosFailed: failed,
	}); err != nil {
		log.Printf("sync %s: update entry: %v", syncID, err)
	}
}

// loadCfg retrieves, decrypts, and deserialises a stored JSON config by key.
func loadCfg[T any](ctx context.Context, st store.Store, encKey []byte, key string) (T, error) {
	var zero T
	encrypted, err := st.GetConfig(ctx, key)
	if err != nil {
		return zero, err
	}
	plaintext, err := crypto.Decrypt(encKey, encrypted)
	if err != nil {
		return zero, fmt.Errorf("decrypt %s config: %w", key, err)
	}
	var out T
	if err := json.Unmarshal([]byte(plaintext), &out); err != nil {
		return zero, fmt.Errorf("parse %s config: %w", key, err)
	}
	return out, nil
}
