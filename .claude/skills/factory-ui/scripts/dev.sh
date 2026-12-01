#!/usr/bin/env bash
# Serve the web UI against the current server code and the local test database:
# t12-ui (+ t12 beside it) on 127.0.0.1:8796, the Vite dev server on 127.0.0.1:5198 proxying /api to it.
# Ctrl-C stops both. Needs scripts/test-db.sh's Postgres (127.0.0.1:54328) and shim (:54329).
set -euo pipefail
root="$(git rev-parse --show-toplevel)"
bin=/tmp/t12-ui-dev
home=/tmp/t12-ui-dev-home
api=8796
web=5198
mkdir -p "$bin" "$home"
(cd "$root" && go build -o "$bin/t12-ui" ./cmd/t12-ui && go build -o "$bin/t12" ./cmd/t12)

run_ui() {
  env -i HOME="$HOME" PATH="$PATH" \
    DATABASE_URL="postgres://t12:t12test@127.0.0.1:54328/t12_ui" T12_DB_ENDPOINT="http://127.0.0.1:54329/sql" \
    T12_HOME="$home" "$bin/t12-ui" --home "$home" --addr "127.0.0.1:$api" "$@"
}

run_ui --bootstrap
run_ui &
ui=$!
trap 'kill $ui 2>/dev/null' EXIT
cd "$root/internal/ui/web"
T12_API="http://127.0.0.1:$api" bunx vp dev --port "$web" --strictPort --host 127.0.0.1
