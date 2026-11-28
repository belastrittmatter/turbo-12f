#!/usr/bin/env bash
set -euo pipefail

export T12_ROOT="${T12_ROOT:-/var/lib/t12}"
case "$T12_ROOT" in
  /*) ;;
  *) echo "t12-entrypoint: T12_ROOT must be an absolute path, got '$T12_ROOT'" >&2; exit 1 ;;
esac

export T12_HOME="${T12_HOME:-$T12_ROOT/home}"
export T12_OSV_CACHE="${T12_OSV_CACHE:-$T12_ROOT/cache/osv}"
export TMPDIR="${TMPDIR:-$T12_ROOT/tmp}"
export T12_SANDBOX_ADAPTER="${T12_SANDBOX_ADAPTER:-docker}"
export T12_CONTAINER_USER="${T12_CONTAINER_USER:-0:0}"
export T12_ADMIN_SOCKET="${T12_ADMIN_SOCKET:-/run/t12/admin.sock}"

mkdir -p "$T12_ROOT" "$T12_HOME" "$T12_OSV_CACHE" "$TMPDIR"
chmod 700 "$T12_HOME" "$TMPDIR"

sock_dir="$(dirname "$T12_ADMIN_SOCKET")"
mkdir -p "$sock_dir"
case "$sock_dir" in
  /|/tmp|/run|/var/run) ;;
  *) chmod 700 "$sock_dir" ;;
esac

trust_ts="${T12_TRUST_TAILSCALE:-false}"
case "${trust_ts,,}" in
  true|1)
    pub_url="${T12_PUBLIC_URL:-}"
    if [ -z "$pub_url" ] || [[ "$pub_url" == *"<your-tailnet>"* ]] || [ "$pub_url" = "https://t12-factory.tailnet.ts.net" ]; then
      echo "t12-entrypoint: T12_PUBLIC_URL must be set to your real https://<host>.<tailnet>.ts.net URL when T12_TRUST_TAILSCALE=$trust_ts" >&2
      exit 1
    fi
    ;;
esac

if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
  gh auth setup-git >/dev/null 2>&1 || true
fi

exec /usr/local/bin/t12-ui \
  --home "$T12_HOME" \
  --addr "${T12_UI_ADDR:-127.0.0.1:8790}" \
  --url "${T12_PUBLIC_URL:-http://127.0.0.1:8790}" \
  "$@"
