#!/usr/bin/env bash
# Deploy an already-built linux/amd64 binary to the droplet.
# Used by GitHub Actions (.github/workflows/ci.yml) and by `make prod/deploy` as a laptop fallback.
#
# Ships only the binary + migrations. Server config (bot.service, Caddyfile, poe-herald.env)
# changes rarely and is pushed separately with `make prod/config`.
#
# Env:
#   DEPLOY_HOST   ssh target (default herald@138.197.67.190)
#   VERSION       version string baked into the binary; checked against /healthcheck
#   HEALTH_URL    default https://bot.poe-herald.com/healthcheck
set -euo pipefail

DEPLOY_HOST="${DEPLOY_HOST:-herald@138.197.67.190}"
HEALTH_URL="${HEALTH_URL:-https://bot.poe-herald.com/healthcheck}"
VERSION="${VERSION:?VERSION must be set}"
BIN=./bin/linux_amd64/bot

[[ -f "$BIN" ]] || { echo "missing $BIN, run make build first" >&2; exit 1; }

echo "==> Uploading binary and migrations to $DEPLOY_HOST"
rsync -z "$BIN" "$DEPLOY_HOST:~/bot.new"
rsync -rz --delete ./migrations/ "$DEPLOY_HOST:~/migrations/"

echo "==> Migrating, swapping binary, restarting"
# Migrations run before the swap: if they fail, the old binary keeps running untouched.
# The current binary is kept as ~/bot.prev so a failed health check can roll back.
ssh "$DEPLOY_HOST" 'set -euo pipefail
  set -a; . ~/poe-herald.env; set +a
  migrate -path ~/migrations -database "$DB_DSN" up
  chmod +x ~/bot.new
  if [ -f ~/bot ]; then cp -p ~/bot ~/bot.prev; fi
  mv ~/bot.new ~/bot
  sudo -n /usr/bin/systemctl reset-failed bot || true
  sudo -n /usr/bin/systemctl restart bot'

echo "==> Waiting for $HEALTH_URL to report version $VERSION"
for _ in $(seq 1 20); do
  if body=$(curl -sS --fail-with-body --max-time 5 "$HEALTH_URL" 2>/dev/null) && grep -q "\"$VERSION\"" <<<"$body"; then
    echo "Healthy: $body"
    exit 0
  fi
  sleep 3
done
echo "Bot did not come up with version $VERSION. Last response: ${body:-<none>}" >&2

# Roll back to the previous binary. Migrations are NOT reverted; keep them backward compatible.
echo "==> Rolling back to previous binary" >&2
if ssh "$DEPLOY_HOST" 'set -euo pipefail
  [ -f ~/bot.prev ] || { echo "no ~/bot.prev to roll back to" >&2; exit 1; }
  mv ~/bot.prev ~/bot
  sudo -n /usr/bin/systemctl reset-failed bot || true
  sudo -n /usr/bin/systemctl restart bot'; then
  echo "Rolled back. The previous binary is running again." >&2
else
  echo "Rollback failed. The bot may be down." >&2
fi
echo "Check logs: make prod/logs" >&2
exit 1
