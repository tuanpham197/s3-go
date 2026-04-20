-- ============================================================
-- Videos
-- ============================================================

-- name: ListVideos :many
SELECT * FROM videos
WHERE (@status = '' OR status = @status)
ORDER BY created_at DESC
LIMIT @lim OFFSET @off;

-- name: CountVideos :one
SELECT COUNT(*) FROM videos
WHERE (@status = '' OR status = @status);

-- name: CreateVideo :one
INSERT INTO videos (id, name, size_bytes, duration_seconds, s3_key, s3_bucket, status, thumbnail, created_at)
VALUES (@id, @name, @size_bytes, @duration_seconds, @s3_key, @s3_bucket, @status, @thumbnail, @created_at)
RETURNING *;

-- name: GetVideo :one
SELECT * FROM videos WHERE id = @id;

-- name: UpdateVideo :one
UPDATE videos SET
    name             = @name,
    status           = @status,
    thumbnail        = @thumbnail,
    duration_seconds = @duration_seconds
WHERE id = @id
RETURNING *;

-- name: DeleteVideo :execresult
DELETE FROM videos WHERE id = @id;

-- ============================================================
-- Sync entries
-- ============================================================

-- name: CreateSyncEntry :one
INSERT INTO sync_entries (id, started_at, status)
VALUES (@id, @started_at, @status)
RETURNING *;

-- name: GetSyncEntry :one
SELECT * FROM sync_entries WHERE id = @id;

-- name: UpdateSyncEntry :exec
UPDATE sync_entries SET
    completed_at  = @completed_at,
    status        = @status,
    videos_added  = @videos_added,
    videos_failed = @videos_failed
WHERE id = @id;

-- name: ListSyncHistory :many
SELECT * FROM sync_entries
ORDER BY started_at DESC
LIMIT @lim OFFSET @off;

-- name: CountSyncEntries :one
SELECT COUNT(*) FROM sync_entries;

-- ============================================================
-- Config (key/value)
-- ============================================================

-- name: GetConfig :one
SELECT value FROM config WHERE key = @key;

-- name: SetConfig :exec
INSERT INTO config (key, value) VALUES (@key, @value)
ON CONFLICT(key) DO UPDATE SET value = excluded.value;
