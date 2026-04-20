package service

import (
	"context"
	"fmt"

	"golang.org/x/oauth2/google"
	"google.golang.org/api/option"
	sheets "google.golang.org/api/sheets/v4"
)

// SheetsConfig holds the configuration needed to connect to Google Sheets.
type SheetsConfig struct {
	SpreadsheetID      string
	SheetName          string
	ServiceAccountJSON []byte // raw JSON key bytes
}

type SheetsService struct {
	svc           *sheets.Service
	cfg           SheetsConfig
	ServiceEmail  string
}

// NewSheetsService initialises a Google Sheets client from the service account
// JSON in cfg.
func NewSheetsService(ctx context.Context, cfg SheetsConfig) (*SheetsService, error) {
	if len(cfg.ServiceAccountJSON) == 0 {
		return nil, fmt.Errorf("service_account_key is required")
	}

	creds, err := google.CredentialsFromJSON(ctx, cfg.ServiceAccountJSON, sheets.SpreadsheetsScope)
	if err != nil {
		return nil, fmt.Errorf("parse service account key: %w", err)
	}

	svc, err := sheets.NewService(ctx, option.WithCredentials(creds))
	if err != nil {
		return nil, fmt.Errorf("create sheets service: %w", err)
	}

	email := ""
	if conf, err := google.JWTConfigFromJSON(cfg.ServiceAccountJSON, sheets.SpreadsheetsScope); err == nil {
		email = conf.Email
	}

	return &SheetsService{svc: svc, cfg: cfg, ServiceEmail: email}, nil
}

// TestConnection verifies access by reading spreadsheet metadata.
func (s *SheetsService) TestConnection(ctx context.Context) error {
	_, err := s.svc.Spreadsheets.Get(s.cfg.SpreadsheetID).Context(ctx).Do()
	if err != nil {
		return fmt.Errorf("cannot access spreadsheet: %w", err)
	}
	return nil
}

// AppendRow appends a row to the configured sheet and returns the new row index.
func (s *SheetsService) AppendRow(ctx context.Context, row []any) (int64, error) {
	values := make([]any, len(row))
	copy(values, row)

	resp, err := s.svc.Spreadsheets.Values.Append(
		s.cfg.SpreadsheetID,
		s.cfg.SheetName+"!A1",
		&sheets.ValueRange{Values: [][]any{values}},
	).ValueInputOption("RAW").Context(ctx).Do()
	if err != nil {
		return 0, fmt.Errorf("append row: %w", err)
	}

	// Extract the row number from the updated range (e.g. "Sheet1!A42:F42").
	var rowNum int64
	if resp.Updates != nil {
		fmt.Sscanf(resp.Updates.UpdatedRange, s.cfg.SheetName+"!A%d", &rowNum)
	}
	return rowNum, nil
}
