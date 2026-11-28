#!/usr/bin/env bash
# Sourced by the other scripts. Not run directly.
#
# One verification run owns one scratch root, T12V_ROOT. Nothing outside it (and the
# evidence dir) is ever written, and every t12 command runs with an isolated environment.

set -euo pipefail

T12V_SKILL_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# factory/ is the Go module; the skill lives at factory/.claude/skills/verify.
T12V_MODULE="$(cd "$T12V_SKILL_DIR/../../.." && pwd)"
T12V_MARKER=".t12-verify-root"

t12v_die() { echo "t12v: $*" >&2; exit 1; }

# t12v_require_root: T12V_ROOT must be a directory this skill created (marker file inside).
t12v_require_root() {
  [ -n "${T12V_ROOT:-}" ] || t12v_die "T12V_ROOT is not set; run: eval \"\$(scripts/launch.sh)\" (or prefix the command with T12V_ROOT=<dir>)"
  [ -f "$T12V_ROOT/$T12V_MARKER" ] || t12v_die "$T12V_ROOT has no $T12V_MARKER: not a root made by launch.sh, refusing to use it"
  T12V_EVIDENCE="${T12V_EVIDENCE:-$(cat "$T12V_ROOT/evidence-dir")}"
  export T12V_ROOT T12V_EVIDENCE
}

# t12v_tree_hash: identity of the module source as it is on disk now: modified, deleted and untracked
# files (this skill's own directory excluded). The doctor compares it with the value taken at launch.
t12v_tree_hash() {
  ( cd "$T12V_MODULE" && { git diff HEAD --name-only --relative -z -- . ':!.claude'; git ls-files -o --exclude-standard -z -- . ':!.claude'; } | sort -zu |
      while IFS= read -r -d '' f; do
        if [ -e "$f" ]; then printf '%s  %s\n' "$(sha256sum < "$f" | cut -c1-16)" "$f"; else printf 'deleted  %s\n' "$f"; fi
      done | sha256sum | cut -c1-16 )
}
