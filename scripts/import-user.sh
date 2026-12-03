#!/usr/bin/env bash
# Copy one linked account (GGG OAuth tokens) from the prod DB into your local DB,
# so the local dev bot can use /link-character without running OAuth
# (GGG only redirects OAuth to bot.poe-herald.com).
#
# This needs a live prod host. Set DEPLOY_HOST if the default below is out of date.
#
# Usage: scripts/import-user.sh <discord_user_id>
#   Find your Discord user ID: Discord settings > Advanced > Developer Mode, then right-click yourself > Copy User ID.
set -euo pipefail

ID="${1:?usage: $0 <discord_user_id>}"
[[ "$ID" =~ ^[0-9]+$ ]] || { echo "discord user id must be numeric" >&2; exit 1; }
DEPLOY_HOST="${DEPLOY_HOST:-herald@138.197.67.190}"

set -a; . ./.env; set +a

# Fetch first so an ssh/prod failure stops here instead of feeding nothing into the local DB.
row=$(ssh "$DEPLOY_HOST" "set -a; . ~/poe-herald.env; set +a
  psql \"\$DB_DSN\" -v ON_ERROR_STOP=1 -c \"\\copy (SELECT * FROM users WHERE id = '$ID') TO STDOUT\"") \
  || { echo "Could not read from prod ($DEPLOY_HOST)" >&2; exit 1; }
[[ -n "$row" ]] || { echo "No linked user $ID in prod. Run /link-account against the prod bot first." >&2; exit 1; }

printf '%s\n' "$row" | psql "$DB_DSN" -v ON_ERROR_STOP=1 \
    -c "CREATE TEMP TABLE incoming (LIKE users)" \
    -c "\\copy incoming FROM STDIN" \
    -c "INSERT INTO users SELECT * FROM incoming
        ON CONFLICT (id) DO UPDATE SET
          ggg_account_name    = EXCLUDED.ggg_account_name,
          oauth_access_token  = EXCLUDED.oauth_access_token,
          oauth_refresh_token = EXCLUDED.oauth_refresh_token,
          oauth_expires_at    = EXCLUDED.oauth_expires_at" \
    -c "SELECT id, ggg_account_name, oauth_expires_at FROM users WHERE id = '$ID'"
