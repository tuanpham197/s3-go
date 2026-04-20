package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/org/s3-video-manager/internal/crypto"
	"github.com/org/s3-video-manager/internal/service"
	"github.com/org/s3-video-manager/internal/store"
)

type IntegrationsHandler struct {
	store store.Store
	encKey []byte
}

func NewIntegrationsHandler(s store.Store, encKey []byte) *IntegrationsHandler {
	return &IntegrationsHandler{store: s, encKey: encKey}
}

// encryptedSetConfig encrypts value before storing.
func (h *IntegrationsHandler) encryptedSetConfig(r *http.Request, key, value string) error {
	encrypted, err := crypto.Encrypt(h.encKey, value)
	if err != nil {
		return err
	}
	return h.store.SetConfig(r.Context(), key, encrypted)
}

// decryptedGetConfig retrieves and decrypts a config value.
// Returns store.ErrNotFound if the key does not exist.
func (h *IntegrationsHandler) decryptedGetConfig(r *http.Request, key string) (string, error) {
	raw, err := h.store.GetConfig(r.Context(), key)
	if err != nil {
		return "", err
	}
	return crypto.Decrypt(h.encKey, raw)
}

// -------------------------------------------------------------------------
// S3
// -------------------------------------------------------------------------

// GetS3Config handles GET /api/integrations/s3
func (h *IntegrationsHandler) GetS3Config(w http.ResponseWriter, r *http.Request) {
	raw, err := h.decryptedGetConfig(r, "s3")
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	var cfg service.S3Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "corrupt config"})
		return
	}

	// Mask access key; never return secret.
	masked := ""
	if len(cfg.AccessKeyID) > 4 {
		masked = cfg.AccessKeyID[:4] + "••••••••REDACTED"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"bucket":        cfg.Bucket,
		"region":        cfg.Region,
		"access_key_id": masked,
		"prefix":        cfg.Prefix,
	})
}

// SaveS3Config handles PUT /api/integrations/s3
func (h *IntegrationsHandler) SaveS3Config(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Bucket          string `json:"bucket"`
		Region          string `json:"region"`
		AccessKeyID     string `json:"access_key_id"`
		SecretAccessKey string `json:"secret_access_key"`
		Prefix          string `json:"prefix"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}

	cfg := service.S3Config{
		Bucket:          req.Bucket,
		Region:          req.Region,
		AccessKeyID:     req.AccessKeyID,
		SecretAccessKey: req.SecretAccessKey,
		Prefix:          req.Prefix,
	}

	svc, err := service.NewS3Service(cfg)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	if err := svc.TestConnection(r.Context()); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "Invalid AWS credentials or bucket unreachable"})
		return
	}

	raw, _ := json.Marshal(cfg)
	if err := h.encryptedSetConfig(r, "s3", string(raw)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// -------------------------------------------------------------------------
// Google Sheets
// -------------------------------------------------------------------------

// GetSheetsConfig handles GET /api/integrations/sheets
func (h *IntegrationsHandler) GetSheetsConfig(w http.ResponseWriter, r *http.Request) {
	raw, err := h.decryptedGetConfig(r, "sheets")
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{"connected": false})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	var stored struct {
		SpreadsheetID string `json:"spreadsheet_id"`
		SheetName     string `json:"sheet_name"`
		Email         string `json:"service_account_email"`
		Connected     bool   `json:"connected"`
	}
	if err := json.Unmarshal([]byte(raw), &stored); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "corrupt config"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"spreadsheet_id":        stored.SpreadsheetID,
		"sheet_name":            stored.SheetName,
		"connected":             stored.Connected,
		"service_account_email": stored.Email,
	})
}

// SaveSheetsConfig handles PUT /api/integrations/sheets
func (h *IntegrationsHandler) SaveSheetsConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SpreadsheetID      string          `json:"spreadsheet_id"`
		SheetName          string          `json:"sheet_name"`
		ServiceAccountKey  json.RawMessage `json:"service_account_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	if req.SpreadsheetID == "" || len(req.ServiceAccountKey) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "spreadsheet_id and service_account_key are required"})
		return
	}

	svc, err := service.NewSheetsService(r.Context(), service.SheetsConfig{
		SpreadsheetID:      req.SpreadsheetID,
		SheetName:          req.SheetName,
		ServiceAccountJSON: []byte(req.ServiceAccountKey),
	})
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "invalid service account key: " + err.Error()})
		return
	}
	if err := svc.TestConnection(r.Context()); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}

	// Store config without exposing service account key in responses.
	// The raw key is stored server-side only.
	stored := map[string]any{
		"spreadsheet_id":        req.SpreadsheetID,
		"sheet_name":            req.SheetName,
		"service_account_key":   string(req.ServiceAccountKey),
		"service_account_email": svc.ServiceEmail,
		"connected":             true,
	}
	raw, _ := json.Marshal(stored)
	if err := h.encryptedSetConfig(r, "sheets", string(raw)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                    true,
		"service_account_email": svc.ServiceEmail,
	})
}
