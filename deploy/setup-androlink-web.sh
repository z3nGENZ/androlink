#!/usr/bin/env bash
# Deploy the AndroLink full-control web console on Rex.
# Run from the androlink repo checkout on Rex:  ./deploy/setup-androlink-web.sh
# - Generates the Basic Auth password ONCE (if missing) at
#   ~/.deploy-secrets/androlink-web.pass (dir 0700, file 0600).
#   The password is NEVER printed and NEVER committed.
# - Builds androlink-web, installs ~/.local/bin/androlink-web.
# - Installs + enables + starts the systemd user service androlink-web.
# - Verifies with an authenticated curl that the console returns HTTP 200.
set -euo pipefail

REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SECRET_DIR="$HOME/.deploy-secrets"
PASS_FILE="$SECRET_DIR/androlink-web.pass"
BIN="$HOME/.local/bin/androlink-web"
UNIT_DIR="$HOME/.config/systemd/user"
USERNAME="admin"

mkdir -p "$SECRET_DIR" "$HOME/.local/bin" "$UNIT_DIR"
chmod 700 "$SECRET_DIR"

if [ ! -s "$PASS_FILE" ]; then
  umask 077
  openssl rand -base64 24 | tr -d '\n' > "$PASS_FILE"
  echo >> "$PASS_FILE"
  chmod 600 "$PASS_FILE"
  echo "Generated new password file: $PASS_FILE (username: $USERNAME)"
else
  chmod 600 "$PASS_FILE"
  echo "Password file already exists, keeping it: $PASS_FILE (username: $USERNAME)"
fi

cd "$REPO_DIR"
go build -o "$BIN" ./cmd/androlink-web
echo "Built: $BIN"

cp "$REPO_DIR/deploy/androlink-web.service" "$UNIT_DIR/androlink-web.service"
systemctl --user daemon-reload
systemctl --user enable --now androlink-web
sleep 2
systemctl --user status androlink-web --no-pager | head -n 15

PASS="$(head -n 1 "$PASS_FILE")"
echo "Verifying http://127.0.0.1:8082/api/devices ..."
curl -sS -u "$USERNAME:$PASS" -o /tmp/androlink-web-check.json -w "HTTP %{http_code}\n" http://127.0.0.1:8082/api/devices
cat /tmp/androlink-web-check.json; echo
echo "Unauthenticated check (must be 401):"
curl -sS -o /dev/null -w "HTTP %{http_code}\n" http://127.0.0.1:8082/api/devices || true
echo "Done. Console (FULL CONTROL — actions are audit-logged): http://rex:8082 (Basic Auth, user: $USERNAME)"
echo "Password file (do NOT share its contents): $PASS_FILE"
