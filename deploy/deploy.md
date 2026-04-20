# Deployment Guide

S3 Video Manager is a single Go binary backed by SQLite. No container runtime or external database required.

## Architecture

```
GitHub (push to main)
  └── GitHub Actions CI (.github/workflows/ci.yml)
        └── Tests pass → Build linux/amd64 binary
              └── SCP binary to VPS → systemd restart → health check
                    └── Auto-rollback if /healthz fails within 15s
```

## Files in This Directory

| File | Purpose |
|---|---|
| `deploy.md` | This guide |
| `s3video.service` | systemd unit file — copy to `/etc/systemd/system/` |
| `setup-vps.sh` | One-time VPS bootstrap script (run as root) |

## One-Time VPS Setup

Run once on a fresh VPS as root:

```bash
# 1. Clone the repo (or scp this deploy/ directory) onto the VPS
bash deploy/setup-vps.sh
```

This script:
- Creates a `s3video` system user (no login shell, no home dir)
- Creates `/opt/s3video/` owned by that user
- Installs and enables the systemd service (does not start it yet)

### Create the environment file

```bash
sudo cp .env.example /opt/s3video/.env
sudo nano /opt/s3video/.env        # fill in real values (see Environment Variables below)
sudo chmod 600 /opt/s3video/.env
sudo chown s3video:s3video /opt/s3video/.env
```

Generate secrets:

```bash
openssl rand -hex 32   # use output for JWT_SECRET
openssl rand -hex 32   # use output for ENCRYPTION_KEY
```

## GitHub Actions Secrets

Add these under **Settings → Secrets and variables → Actions → Environments → `production`**:

| Secret | Description |
|---|---|
| `VPS_HOST` | VPS IP address or hostname |
| `VPS_USER` | SSH user with sudo access (e.g. `deploy`) |
| `VPS_SSH_KEY` | PEM private key — matching public key must be in `~/.ssh/authorized_keys` on VPS |

### Generate a deploy SSH key pair

```bash
ssh-keygen -t ed25519 -C "github-actions-deploy" -f ~/.ssh/s3video_deploy -N ""
# Add public key to VPS:
ssh-copy-id -i ~/.ssh/s3video_deploy.pub deploy@YOUR_VPS_IP
# Paste contents of ~/.ssh/s3video_deploy (private key) into the VPS_SSH_KEY secret
```

## CI/CD Workflows

### CI — `.github/workflows/ci.yml`

Runs on every push and pull request:

1. `go mod verify`
2. `go vet ./...`
3. `go test ./... -race -count=1`
4. `go build` (compile check)

### Deploy — `.github/workflows/deploy.yml`

Runs on push to `main` only:

1. Full test suite (gate — deploy blocked if tests fail)
2. Build CGO-free `linux/amd64` binary with `-trimpath -ldflags="-s -w"`
3. SCP binary to `/tmp/` on VPS
4. SSH into VPS:
   - Back up current binary as `s3video.prev`
   - Move new binary into place
   - `systemctl restart s3video`
   - Poll `GET /healthz` every 1s for up to 15s
   - If healthy → exit 0 (deploy complete)
   - If not healthy → restore `s3video.prev`, restart, exit 1 (deploy fails in GitHub Actions)

Concurrent deploys are **queued**, not cancelled (`concurrency.cancel-in-progress: false`).

## Environment Variables

All variables are loaded from `/opt/s3video/.env` by systemd. See `.env.example` for the full list with descriptions.

| Variable | Required | Notes |
|---|---|---|
| `PORT` | No | Default `8080` |
| `DB_DSN` | No | Default `s3video.db` — use absolute path in production |
| `ALLOWED_ORIGIN` | Yes | Your frontend URL, e.g. `https://app.example.com` |
| `JWT_SECRET` | Yes | Min 32 random bytes — `openssl rand -hex 32` |
| `ADMIN_EMAIL` | Yes | Login email |
| `ADMIN_PASSWORD` | Yes | Strong password |
| `ENCRYPTION_KEY` | Yes | 64-char hex (32 bytes) — `openssl rand -hex 32` |

S3 and Google Sheets credentials are configured at runtime via the API
(`PUT /api/integrations/s3` and `PUT /api/integrations/sheets`) and stored
AES-256-GCM encrypted in the SQLite database. They do not go in `.env`.

## Routine Operations

```bash
# Tail live logs
journalctl -u s3video -f

# Check service status
systemctl status s3video

# Restart manually
sudo systemctl restart s3video

# Stop
sudo systemctl stop s3video

# View last 100 log lines
journalctl -u s3video -n 100 --no-pager
```

## Manual Rollback

If you need to roll back outside of the automated deploy pipeline:

```bash
# Restore the previous binary (kept as s3video.prev after each deploy)
ssh deploy@YOUR_VPS_IP \
  "sudo cp /opt/s3video/s3video.prev /opt/s3video/s3video && sudo systemctl restart s3video"

# Verify
curl https://your-api.example.com/healthz
```

To roll back to an older commit, revert and push:

```bash
git revert HEAD          # or git revert <sha>
git push origin main     # triggers CI → deploy pipeline
```

## Rollback Decision Thresholds

| Trigger | Action |
|---|---|
| `/healthz` returns non-200 within 15s of deploy | Automatic rollback by deploy script |
| Error rate > 2× baseline | Manual rollback — restore `.prev` or revert + push |
| P95 latency > 50% above baseline | Investigate; roll back if not resolved in 30 min |
| Any data integrity issue | Roll back immediately |

## Database

SQLite database lives at the path set in `DB_DSN` (default `/opt/s3video/s3video.db`).

**Backup before deploying schema changes:**

```bash
ssh deploy@YOUR_VPS_IP "cp /opt/s3video/s3video.db /opt/s3video/s3video.db.bak-$(date +%Y%m%d%H%M%S)"
```

The application applies `db/schema.sql` using `CREATE TABLE IF NOT EXISTS` on
every startup — safe for new tables, but `ALTER TABLE` migrations must be added
manually before deploying schema changes.

## Firewall

The application listens on `PORT` (default 8080) on localhost only when behind a
reverse proxy. Expose only ports 80/443 publicly.

```bash
# Example with ufw
ufw allow 22/tcp    # SSH
ufw allow 80/tcp    # HTTP (redirect to HTTPS)
ufw allow 443/tcp   # HTTPS
ufw enable
```

A reverse proxy (nginx/caddy) should terminate TLS and proxy to `localhost:8080`.

### Minimal Caddy config

```
your-api.example.com {
    reverse_proxy localhost:8080
}
```

### Minimal nginx config

```nginx
server {
    listen 443 ssl;
    server_name your-api.example.com;

    ssl_certificate     /etc/ssl/certs/your-cert.pem;
    ssl_certificate_key /etc/ssl/private/your-key.pem;

    location / {
        proxy_pass         http://localhost:8080;
        proxy_set_header   Host $host;
        proxy_set_header   X-Real-IP $remote_addr;
    }
}
```

> **Note:** The app's rate limiter uses `r.RemoteAddr` (the direct peer IP).
> When behind a reverse proxy, `RemoteAddr` will be `127.0.0.1`, so all
> requests appear to come from the same IP. The proxy should be on the same
> machine (loopback) so this is only relevant if you need per-client rate
> limiting at the proxy level.
