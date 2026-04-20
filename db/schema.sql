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

-- key/value store for integration configs (JSON blobs)
CREATE TABLE IF NOT EXISTS config (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
