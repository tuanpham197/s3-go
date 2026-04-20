// Package store wraps the sqlc-generated db.Queries with typed errors and
// business-level helper types. Handlers import store, not internal/db.
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/org/s3-video-manager/internal/db"
)

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("not found")

// -------------------------------------------------------------------------
// Input / patch types
// -------------------------------------------------------------------------

type CreateVideoInput struct {
	ID              string
	Name            string
	SizeBytes       int64
	DurationSeconds int64
	S3Key           string
	S3Bucket        string
	Status          string
	Thumbnail       string
	CreatedAt       time.Time
}

// VideoPatch carries optional update fields. Zero value = no change.
type VideoPatch struct {
	Name            string
	Status          string
	Thumbnail       string
	DurationSeconds int64
}

type CreateSyncEntryInput struct {
	ID        string
	StartedAt time.Time
	Status    string
}

// SyncPatch carries optional update fields for a sync entry.
type SyncPatch struct {
	CompletedAt  *time.Time
	Status       string
	VideosAdded  int64
	VideosFailed int64
}

type ListVideosFilter struct {
	Status string
	Page   int
	Limit  int
}

// -------------------------------------------------------------------------
// Store interface
// -------------------------------------------------------------------------

type Store interface {
	// Videos
	ListVideos(ctx context.Context, f ListVideosFilter) ([]db.Video, int64, error)
	CreateVideo(ctx context.Context, in CreateVideoInput) (db.Video, error)
	GetVideo(ctx context.Context, id string) (db.Video, error)
	UpdateVideo(ctx context.Context, id string, patch VideoPatch) (db.Video, error)
	DeleteVideo(ctx context.Context, id string) error

	// Sync
	CreateSyncEntry(ctx context.Context, in CreateSyncEntryInput) (db.SyncEntry, error)
	UpdateSyncEntry(ctx context.Context, id string, patch SyncPatch) error
	GetSyncEntry(ctx context.Context, id string) (db.SyncEntry, error)
	ListSyncHistory(ctx context.Context, page, limit int) ([]db.SyncEntry, int64, error)

	// Config
	GetConfig(ctx context.Context, key string) (string, error)
	SetConfig(ctx context.Context, key, value string) error
}

// -------------------------------------------------------------------------
// SQLite implementation
// -------------------------------------------------------------------------

type sqliteStore struct {
	q *db.Queries
}

// New opens (or creates) a SQLite database at dsn, applies the embedded schema,
// and returns a ready Store.
func New(sqlDB *sql.DB) Store {
	return &sqliteStore{q: db.New(sqlDB)}
}

// -------------------------------------------------------------------------
// Videos
// -------------------------------------------------------------------------

func (s *sqliteStore) ListVideos(ctx context.Context, f ListVideosFilter) ([]db.Video, int64, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 20
	}
	page := f.Page
	if page <= 0 {
		page = 1
	}
	offset := int64((page - 1) * limit)

	rows, err := s.q.ListVideos(ctx, db.ListVideosParams{
		Status: f.Status,
		Off:    offset,
		Lim:    int64(limit),
	})
	if err != nil {
		return nil, 0, err
	}

	total, err := s.q.CountVideos(ctx, f.Status)
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (s *sqliteStore) CreateVideo(ctx context.Context, in CreateVideoInput) (db.Video, error) {
	return s.q.CreateVideo(ctx, db.CreateVideoParams{
		ID:              in.ID,
		Name:            in.Name,
		SizeBytes:       in.SizeBytes,
		DurationSeconds: in.DurationSeconds,
		S3Key:           in.S3Key,
		S3Bucket:        in.S3Bucket,
		Status:          in.Status,
		Thumbnail:       in.Thumbnail,
		CreatedAt:       in.CreatedAt,
	})
}

func (s *sqliteStore) GetVideo(ctx context.Context, id string) (db.Video, error) {
	v, err := s.q.GetVideo(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return db.Video{}, ErrNotFound
	}
	return v, err
}

func (s *sqliteStore) UpdateVideo(ctx context.Context, id string, patch VideoPatch) (db.Video, error) {
	// Fetch current to merge patch (only overwrite non-zero fields).
	cur, err := s.GetVideo(ctx, id)
	if err != nil {
		return db.Video{}, err // propagates ErrNotFound
	}

	name := cur.Name
	if patch.Name != "" {
		name = patch.Name
	}
	status := cur.Status
	if patch.Status != "" {
		status = patch.Status
	}
	thumbnail := cur.Thumbnail
	if patch.Thumbnail != "" {
		thumbnail = patch.Thumbnail
	}
	dur := cur.DurationSeconds
	if patch.DurationSeconds != 0 {
		dur = patch.DurationSeconds
	}

	v, err := s.q.UpdateVideo(ctx, db.UpdateVideoParams{
		ID:              id,
		Name:            name,
		Status:          status,
		Thumbnail:       thumbnail,
		DurationSeconds: dur,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return db.Video{}, ErrNotFound
	}
	return v, err
}

func (s *sqliteStore) DeleteVideo(ctx context.Context, id string) error {
	result, err := s.q.DeleteVideo(ctx, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// -------------------------------------------------------------------------
// Sync
// -------------------------------------------------------------------------

func (s *sqliteStore) CreateSyncEntry(ctx context.Context, in CreateSyncEntryInput) (db.SyncEntry, error) {
	return s.q.CreateSyncEntry(ctx, db.CreateSyncEntryParams{
		ID:        in.ID,
		StartedAt: in.StartedAt,
		Status:    in.Status,
	})
}

func (s *sqliteStore) UpdateSyncEntry(ctx context.Context, id string, patch SyncPatch) error {
	cur, err := s.GetSyncEntry(ctx, id)
	if err != nil {
		return err
	}

	status := cur.Status
	if patch.Status != "" {
		status = patch.Status
	}
	completedAt := cur.CompletedAt
	if patch.CompletedAt != nil {
		completedAt = patch.CompletedAt
	}

	return s.q.UpdateSyncEntry(ctx, db.UpdateSyncEntryParams{
		ID:           id,
		CompletedAt:  completedAt,
		Status:       status,
		VideosAdded:  cur.VideosAdded + patch.VideosAdded,
		VideosFailed: cur.VideosFailed + patch.VideosFailed,
	})
}

func (s *sqliteStore) GetSyncEntry(ctx context.Context, id string) (db.SyncEntry, error) {
	e, err := s.q.GetSyncEntry(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return db.SyncEntry{}, ErrNotFound
	}
	return e, err
}

func (s *sqliteStore) ListSyncHistory(ctx context.Context, page, limit int) ([]db.SyncEntry, int64, error) {
	if limit <= 0 {
		limit = 20
	}
	if page <= 0 {
		page = 1
	}
	offset := int64((page - 1) * limit)

	rows, err := s.q.ListSyncHistory(ctx, db.ListSyncHistoryParams{
		Off: offset,
		Lim: int64(limit),
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountSyncEntries(ctx)
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// -------------------------------------------------------------------------
// Config
// -------------------------------------------------------------------------

func (s *sqliteStore) GetConfig(ctx context.Context, key string) (string, error) {
	v, err := s.q.GetConfig(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

func (s *sqliteStore) SetConfig(ctx context.Context, key, value string) error {
	return s.q.SetConfig(ctx, db.SetConfigParams{Key: key, Value: value})
}
