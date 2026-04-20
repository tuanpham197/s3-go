package store

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

// NewInMemory creates an in-memory SQLite Store for use in tests.
// It registers a cleanup on t to close the DB.
func NewInMemory(t *testing.T) Store {
	t.Helper()
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	if err := applySchema(conn); err != nil {
		t.Fatalf("apply schema: %v", err)
	}
	return New(conn)
}

func applySchema(conn *sql.DB) error {
	_, err := conn.Exec(`
CREATE TABLE IF NOT EXISTS videos (
    id               TEXT    PRIMARY KEY,
    name             TEXT    NOT NULL,
    size_bytes       INTEGER NOT NULL,
    duration_seconds INTEGER NOT NULL DEFAULT 0,
    s3_key           TEXT    NOT NULL,
    s3_bucket        TEXT    NOT NULL,
    status           TEXT    NOT NULL DEFAULT 'published',
    thumbnail        TEXT    NOT NULL DEFAULT '',
    created_at       DATETIME NOT NULL DEFAULT (datetime('now'))
);
CREATE TABLE IF NOT EXISTS sync_entries (
    id            TEXT    PRIMARY KEY,
    started_at    DATETIME NOT NULL,
    completed_at  DATETIME,
    status        TEXT    NOT NULL DEFAULT 'running',
    videos_added  INTEGER NOT NULL DEFAULT 0,
    videos_failed INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS config (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);`)
	return err
}
