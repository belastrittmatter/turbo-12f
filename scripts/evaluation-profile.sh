#!/usr/bin/env bash
# The evaluation profile (Build plan E5) on one project, then t12 ui at a public HTTPS address.
#   scripts/evaluation-profile.sh HOME PROJECT_DIR [PORT]
# - merge_policy.mode = auto: a rule match is recorded, never blocks. It is a safety key; the Operator's own
#   `config set` applies it directly and records it as a decision (no proposal).
# - qc.explorer = true: the explorer runs at every release.
# - t12 ui behind a Cloudflare quick tunnel (no account): a public https://*.trycloudflare.com address that lives
#   as long as this script. Every page still needs a sign-in link; stop with Ctrl-C.
set -euo pipefail
H="${1:?usage: evaluation-profile.sh HOME PROJECT_DIR [PORT]}"
P="${2:?usage: evaluation-profile.sh HOME PROJECT_DIR [PORT]}"
PORT="${3:-8790}"
BIN="${T12_BIN:-$(cd "$(dirname "$0")/.." && pwd)/bin}" # T12_BIN: another build's folder
[ -x "$BIN/t12" ] && [ -x "$BIN/t12-ui" ] || { echo "build first: go build -o bin/ ./cmd/... (from the repository root)" >&2; exit 1; }
command -v cloudflared >/dev/null || { echo "install cloudflared for the public address" >&2; exit 1; }
BY="$(id -un)"

# Settings live on staging; a profile already in place is left as it is.
STAGING="$(git -C "$P" show "$(jq -r '.branches.staging // "staging"' "$P/.t12/config.json"):.t12/preferences.json")"
if [ "$(echo "$STAGING" | jq -r '.merge_policy.mode')" != "auto" ]; then
  "$BIN/t12" config set --repo "$P" --home "$H" --key merge_policy.mode --value auto --by "$BY" \
    --why "evaluation profile: matches are recorded, never block"
fi
if [ "$(echo "$STAGING" | jq -r '.qc.explorer')" != "true" ]; then
  "$BIN/t12" config set --repo "$P" --home "$H" --key qc.explorer --value true --by "$BY" --why "evaluation profile: the explorer runs at every release"
fi

LOG="$(mktemp "${TMPDIR:-/tmp}/t12-tunnel.XXXXXX")"
cloudflared tunnel --no-autoupdate --url "http://127.0.0.1:$PORT" >"$LOG" 2>&1 &
TUNNEL=$!
trap 'kill $TUNNEL 2>/dev/null; rm -f "$LOG"' EXIT
URL=""
for _ in $(seq 1 60); do
  URL="$(grep -o 'https://[a-z0-9-]*\.trycloudflare\.com' "$LOG" | head -1 || true)"
  [ -n "$URL" ] && break
  sleep 1
done
[ -n "$URL" ] || { echo "the tunnel gave no address in 60 s:" >&2; tail -20 "$LOG" >&2; exit 1; }
echo "public address: $URL"
"$BIN/t12-ui" --home "$H" --addr "127.0.0.1:$PORT" --url "$URL"
