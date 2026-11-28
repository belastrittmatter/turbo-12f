#!/usr/bin/env bash
# Builds the t12 ui single-page app (factory/internal/ui/web) into web/dist, which `go build` embeds.
# Run it before building the Go binaries; setup.sh does. Needs bun (from mise.toml).
set -euo pipefail

WEB="$(cd "$(dirname "$0")/../internal/ui/web" && pwd)"
cd "$WEB"
bun install --frozen-lockfile
bun run build
test -s dist/index.html
touch dist/.gitkeep
