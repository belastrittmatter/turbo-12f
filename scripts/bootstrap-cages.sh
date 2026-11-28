#!/usr/bin/env bash
# Pulls pinned cage and red-team scanner images, builds t12-web-blog:2, and populates the offline OSV npm cache.
set -euo pipefail

source "$(cd "$(dirname "$0")" && pwd)/container-engine.sh"
t12_append_standard_paths

NODE_IMAGE="node:26-bookworm"
WEB_IMAGE="t12-web-blog:2"
GO_IMAGE="golang:1.27"
GITLEAKS_IMAGE="ghcr.io/gitleaks/gitleaks@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f"
OSV_IMAGE="ghcr.io/google/osv-scanner@sha256:a70ffffc2bfd33482953e5d6b64c6fcdb30239717a07b0f0d3ab2859ce3e4cde"

DIR="${REPO_DIR:-$(cd "$(dirname "$0")/../.." && pwd)}"
ROOT="${T12_ROOT:-}"
OSV_CACHE="${T12_OSV_CACHE:-}"
USER_SPEC=""
ENGINE_ARG=""
COLIMA_PROFILE_ARG=""

while [ $# -gt 0 ]; do
  case "$1" in
    --root)
      [ $# -ge 2 ] || { echo "bootstrap-cages: --root requires a directory" >&2; exit 2; }
      ROOT="$2"; shift 2 ;;
    --osv-cache)
      [ $# -ge 2 ] || { echo "bootstrap-cages: --osv-cache requires a directory" >&2; exit 2; }
      OSV_CACHE="$2"; shift 2 ;;
    --user)
      [ $# -ge 2 ] || { echo "bootstrap-cages: --user requires uid:gid" >&2; exit 2; }
      USER_SPEC="$2"; shift 2 ;;
    --repo-dir)
      [ $# -ge 2 ] || { echo "bootstrap-cages: --repo-dir requires a directory" >&2; exit 2; }
      DIR="$2"; shift 2 ;;
    --engine)
      [ $# -ge 2 ] || { echo "bootstrap-cages: --engine requires a value" >&2; exit 2; }
      ENGINE_ARG="$2"; shift 2 ;;
    --colima-profile)
      [ $# -ge 2 ] || { echo "bootstrap-cages: --colima-profile requires a value" >&2; exit 2; }
      COLIMA_PROFILE_ARG="$2"; shift 2 ;;
    -h|--help)
      cat <<'EOF'
Usage: bootstrap-cages.sh [--root DIR] [--osv-cache DIR] [--user UID:GID] [--repo-dir DIR] [--engine auto|docker|colima] [--colima-profile PROFILE]
EOF
      exit 0 ;;
    *)
      echo "bootstrap-cages: unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [ -n "$ENGINE_ARG" ]; then
  T12_CONTAINER_ENGINE="$ENGINE_ARG"
fi
if [ -n "$COLIMA_PROFILE_ARG" ]; then
  T12_COLIMA_PROFILE="$COLIMA_PROFILE_ARG"
fi
export T12_CONTAINER_ENGINE="${T12_CONTAINER_ENGINE:-auto}"
export T12_COLIMA_PROFILE="${T12_COLIMA_PROFILE:-}"

t12_ensure_container_engine "bootstrap-cages" 1

if [ -z "$OSV_CACHE" ]; then
  if [ -n "$ROOT" ]; then
    OSV_CACHE="${ROOT%/}/cache/osv"
  else
    OSV_CACHE="$HOME/t12/cache/osv"
  fi
fi

if [ -z "$USER_SPEC" ]; then
  if [ -n "${T12_CONTAINER_USER:-}" ]; then
    USER_SPEC="$T12_CONTAINER_USER"
  elif [ "$(uname -s)" = "Darwin" ]; then
    USER_SPEC="0:0"
  else
    USER_SPEC="$(id -u):$(id -g)"
  fi
fi

for image in "$GO_IMAGE" "$NODE_IMAGE" "$GITLEAKS_IMAGE" "$OSV_IMAGE"; do
  docker image inspect "$image" >/dev/null 2>&1 || docker pull "$image"
done

docker image inspect "$WEB_IMAGE" >/dev/null 2>&1 ||
  docker build --build-arg DEBIAN_MIRROR="${DEBIAN_MIRROR:-http://deb.debian.org}" \
    -t "$WEB_IMAGE" -f "$DIR/factory/container/web-blog.Dockerfile" "$DIR/factory/container"

LEGACY_OSV="$HOME/.cache/t12/osv"
if [ ! -s "$OSV_CACHE/osv-scalibr/npm/all.zip" ] && [ -s "$LEGACY_OSV/osv-scalibr/npm/all.zip" ]; then
  mkdir -p "$OSV_CACHE"
  cp -R "$LEGACY_OSV/." "$OSV_CACHE/"
fi

LOCK="$DIR/factory/catalogue/templates/web-react/package-lock.json"
if [ ! -s "$OSV_CACHE/osv-scalibr/npm/all.zip" ]; then
  mkdir -p "$OSV_CACHE"
  docker run --rm --user "$USER_SPEC" -v "$OSV_CACHE:/osv" -v "$LOCK:/scan/package-lock.json:ro" \
    -e OSV_SCANNER_LOCAL_DB_CACHE_DIRECTORY=/osv \
    "$OSV_IMAGE" scan source --offline-vulnerabilities --download-offline-databases -L /scan/package-lock.json >/dev/null || true
  if [ ! -s "$OSV_CACHE/osv-scalibr/npm/all.zip" ]; then
    echo "bootstrap-cages: osv-scanner did not download its npm database into $OSV_CACHE" >&2
    exit 1
  fi
fi
