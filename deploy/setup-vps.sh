#!/usr/bin/env bash
# Run once on the VPS as root to prepare the deployment target.
# Usage: bash setup-vps.sh
set -euo pipefail

DEPLOY_DIR=/opt/s3video
SERVICE_USER=s3video

echo "==> Creating service user"
id "$SERVICE_USER" &>/dev/null || useradd --system --no-create-home --shell /usr/sbin/nologin "$SERVICE_USER"

echo "==> Creating deploy directory"
mkdir -p "$DEPLOY_DIR"
chown "$SERVICE_USER:$SERVICE_USER" "$DEPLOY_DIR"

echo "==> Installing systemd service"
cp "$(dirname "$0")/s3video.service" /etc/systemd/system/s3video.service
systemctl daemon-reload
systemctl enable s3video

echo ""
echo "==> Next steps:"
echo "  1. Copy your .env file to $DEPLOY_DIR/.env"
echo "     chmod 600 $DEPLOY_DIR/.env"
echo "     chown $SERVICE_USER:$SERVICE_USER $DEPLOY_DIR/.env"
echo "  2. Push to main — GitHub Actions will deploy the binary."
echo "  3. To start manually: systemctl start s3video"
echo "  4. To tail logs:      journalctl -u s3video -f"
