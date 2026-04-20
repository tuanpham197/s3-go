# S3 Video Manager — Task List

Tasks are ordered by dependency. Start each phase only after the checkpoint above it passes.

---

## Phase 1 — Foundation

- [x] **Task 1** — Project scaffold, config, router, health check
  - [x] `go mod init` + add dependencies (chi, jwt, aws-sdk-v2, google-api, sqlite, sqlc CLI)
  - [x] `config/config.go` — load PORT, DB_DSN, JWT_SECRET, ALLOWED_ORIGIN, ADMIN_EMAIL, ADMIN_PASSWORD from env
  - [x] `main.go` — config → DB → router → server
  - [x] `GET /healthz` → `{"status":"ok"}`
  - [x] `Makefile` with `run`, `test`, `build` targets

- [x] **Task 2** — Data models + DB store (sqlc)
  - [x] `sqlc.yaml` — configure engine=sqlite, queries=db/query.sql, schema=db/schema.sql, out=internal/db
  - [x] `db/schema.sql` — DDL: `videos`, `sync_entries`, `config` tables
  - [x] `db/query.sql` — named queries: ListVideos, CountVideos, CreateVideo, GetVideo, UpdateVideo, DeleteVideo, CreateSyncEntry, UpdateSyncEntry, ListSyncHistory, CountSyncEntries, GetConfig, SetConfig (upsert)
  - [x] Run `sqlc generate` → verify `internal/db/` output (commit generated files)
  - [x] `internal/store/store.go` — thin wrapper over `db.Queries`; maps `sql.ErrNoRows` → `ErrNotFound`
  - [x] `main.go` — embed `db/schema.sql` with `//go:embed`, apply on startup, wire `db.New(conn)` into store
  - [x] Unit tests: CreateVideo / GetVideo / DeleteVideo round-trip using `:memory:` DSN

---

**CHECKPOINT 1** — Server boots, store migrates, tests pass

---

## Phase 2 — Auth

- [x] **Task 3** — Auth endpoints + JWT middleware
  - [x] `internal/handler/auth.go` — Login, Logout, Session handlers
  - [x] `internal/middleware/auth.go` — RequireAuth, CORS middleware
  - [x] Token denylist (in-memory map with mutex)
  - [x] Wire routes: exempt `/api/auth/login` and `/healthz`

---

**CHECKPOINT 2** — Auth working; all unprotected routes return 401

---

## Phase 3 — Video CRUD

- [x] **Task 4** — Video CRUD endpoints
  - [x] `internal/handler/videos.go` — List, Create, Get, Update, Delete
  - [x] Query param parsing: status, page, limit
  - [x] Format helpers: s3_link, size string, date/time from created_at, duration string
  - [x] Register routes `/api/videos` and `/api/videos/{id}`

---

**CHECKPOINT 3** — Video records manageable via API

---

## Phase 4 — Integrations (can parallelize Tasks 5 and 6)

- [x] **Task 5** — S3 integration config + presign endpoint
  - [x] `internal/service/s3.go` — NewS3Service, PresignPut, TestConnection, ListObjects
  - [x] `internal/handler/integrations.go` — GetS3Config, SaveS3Config
  - [x] `internal/handler/upload.go` — Presign + Complete handlers
  - [x] Validate `content_type` starts with `video/`

- [x] **Task 6** — Google Sheets integration config
  - [x] `internal/service/sheets.go` — NewSheetsService, TestConnection, AppendRow
  - [x] `internal/handler/integrations.go` — GetSheetsConfig, SaveSheetsConfig

---

**CHECKPOINT 4** — Both integration configs saved; presign URL verified with browser upload

---

## Phase 5 — Upload Complete + Sync

- [x] **Task 7** — Upload complete endpoint
  - [x] `internal/handler/upload.go` — CompleteUpload handler
  - [x] Create video in DB + non-fatal Sheets append
  - [x] Duration formatting: seconds → "M:SS"

- [x] **Task 8** — Background sync + history
  - [x] `internal/service/sync.go` — RunSync (list S3, diff vs DB, append missing to Sheets)
  - [x] `internal/handler/sync.go` — TriggerSync (202 + goroutine), ListSyncHistory
  - [x] Goroutine panic recovery

---

**CHECKPOINT 5** — Full upload + sync flows working end-to-end

---

## Phase 6 — Hardening

- [x] **Task 9** — Security hardening + production readiness
  - [x] Rate-limit POST /api/auth/login (5 req/min per IP) — sliding window per-IP
  - [x] Security headers (CSP, X-Content-Type-Options, X-Frame-Options, Referrer-Policy)
  - [x] Encrypt S3 secret + Sheets JSON at rest (AES-256-GCM, ENCRYPTION_KEY env)
  - [x] Structured JSON logging (slog — req_id, method, path, status, duration_ms, user_id)
  - [x] GET /healthz checks DB connectivity (503 when DB unreachable)
  - [x] Integration test suite — 8 e2e tests via httptest.Server
  - [x] `go vet` clean

---

**CHECKPOINT 6 (DONE)** — Security audit clean; full test suite passes; ready for deployment
