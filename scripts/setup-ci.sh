#!/usr/bin/env bash
# One-time setup so GitHub Actions can deploy to the droplet. Run from your laptop: `make ci/setup`.
#   1. Generates a dedicated deploy SSH key and authorizes it for the herald user.
#   2. Lets herald run exactly `systemctl restart bot` and `systemctl reset-failed bot`
#      via sudo without a password (CI has no way to type one). Nothing else gets passwordless sudo.
#   3. Prints the two secrets and the repo variable to add on GitHub.
# Safe to re-run: the key line and sudoers file are replaced, not duplicated.
set -euo pipefail

DEPLOY_HOST="${DEPLOY_HOST:-herald@138.197.67.190}"
HOST_IP="${DEPLOY_HOST#*@}"
KEYDIR=$(mktemp -d)
KEY="$KEYDIR/poe_herald_deploy"

ssh-keygen -q -t ed25519 -N '' -C 'poe-herald-github-actions' -f "$KEY"

echo "==> Authorizing deploy key and installing sudoers rule on $DEPLOY_HOST (sudo will ask for herald's password)"
ssh -t "$DEPLOY_HOST" "set -e
  mkdir -p ~/.ssh && touch ~/.ssh/authorized_keys
  grep -v 'poe-herald-github-actions' ~/.ssh/authorized_keys > ~/.ssh/ak.tmp || true
  echo '$(cat "$KEY.pub")' >> ~/.ssh/ak.tmp
  mv ~/.ssh/ak.tmp ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys
  # mktemp: private (0600) file with an unpredictable name, so no other user can swap it.
  tmp=\$(mktemp)
  trap 'rm -f \"\$tmp\"' EXIT
  echo 'herald ALL=(root) NOPASSWD: /usr/bin/systemctl restart bot, /usr/bin/systemctl reset-failed bot' > \"\$tmp\"
  sudo visudo -cf \"\$tmp\"
  sudo install -m 0440 -o root -g root \"\$tmp\" /etc/sudoers.d/herald-deploy
  sudo visudo -cf /etc/sudoers.d/herald-deploy"

cat <<EOF

==> Done on the server. Now add two secrets at:
    https://github.com/cptleo92/poe-herald/settings/secrets/actions

  DEPLOY_SSH_KEY     = contents of $KEY
                       (cat $KEY)

  DEPLOY_KNOWN_HOSTS = the lines below
$(ssh-keyscan -t ed25519 "$HOST_IP" 2>/dev/null)

Then, on the "Variables" tab of the same page, add:

  DEPLOY_ENABLED     = true
                       (without it the deploy job is skipped and pushes only run tests)

Finally delete the local key: rm -r $KEYDIR
EOF
