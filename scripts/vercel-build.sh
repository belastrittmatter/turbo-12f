#!/usr/bin/env bash
set -euo pipefail

BUN_VERSION="1.4.5"
export BUN_INSTALL="${HOME}/.bun"
export PATH="${BUN_INSTALL}/bin:${PATH}"

if [ "$(bun --version 2>/dev/null || true)" != "${BUN_VERSION}" ]; then
  curl -fsSL https://bun.sh/install | bash -s "bun-v${BUN_VERSION}"
fi

cd internal/ui/web
bun install --frozen-lockfile
VITE_VERCEL_ANALYTICS=1 bun run build
