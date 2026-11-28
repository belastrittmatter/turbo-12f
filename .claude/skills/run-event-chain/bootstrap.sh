#!/usr/bin/env bash
# Fetch the pinned TLA+ tools (tla2tools.jar, which holds the TLC model checker) into a cache outside
# the repository, verify its SHA-256, and print the jar's path on stdout. Nothing is installed or
# committed; the jar is never written under the repo.
#
#   TLA_TOOLS_JAR=/path/to/tla2tools.jar   use this jar instead (it must still match the pinned sha256)
#   TLA_TOOLS_CACHE=DIR                    cache directory (default ${XDG_CACHE_HOME:-~/.cache}/t12-formal)
set -euo pipefail

VERSION="v1.8.0"
URL="https://github.com/tlaplus/tlaplus/releases/download/${VERSION}/tla2tools.jar"
SHA256="7e53aa636dac8a3cb0533f343115c0548e03fc0ce5edc7739becf58d3d0fb84f"

command -v java >/dev/null || { echo "bootstrap: java is required to run TLC (Java 11 or newer); install a JDK" >&2; exit 2; }

sum() { sha256sum "$1" | cut -d' ' -f1; }

if [[ -n "${TLA_TOOLS_JAR:-}" ]]; then
  jar="$TLA_TOOLS_JAR"
else
  cache="${TLA_TOOLS_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/t12-formal}"
  mkdir -p "$cache"
  jar="$cache/tla2tools-${VERSION}.jar"
  if [[ ! -f "$jar" || "$(sum "$jar")" != "$SHA256" ]]; then
    tmp="$(mktemp "$cache/download.XXXXXX")"
    trap 'rm -f "$tmp"' EXIT
    echo "bootstrap: downloading tla2tools.jar ${VERSION}" >&2
    curl -fsSL --retry 3 --max-time 180 -o "$tmp" "$URL"
    if [[ "$(sum "$tmp")" != "$SHA256" ]]; then
      echo "bootstrap: the download does not match the pinned sha256 $SHA256 (${VERSION}); refusing to use it" >&2
      exit 2
    fi
    mv "$tmp" "$jar"
    trap - EXIT
  fi
fi

[[ -f "$jar" ]] || { echo "bootstrap: no such jar: $jar" >&2; exit 2; }
if [[ "$(sum "$jar")" != "$SHA256" ]]; then
  echo "bootstrap: $jar does not match the pinned sha256 $SHA256 (${VERSION}); refusing to use it" >&2
  exit 2
fi
echo "$jar"
