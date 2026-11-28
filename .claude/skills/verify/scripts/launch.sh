#!/usr/bin/env bash
# Launch = build every factory binary once into a fresh scratch root.
#
#   eval "$(factory/.claude/skills/verify/scripts/launch.sh)"     # exports T12V_ROOT, T12V_EVIDENCE
#
# stdout is ONLY the two `export` lines (so eval is safe); progress goes to stderr.
# Ready = bin/ holds t12 and the t12-* programs, and `t12` with no args prints its usage (exit 2).
# t12 is a short-lived CLI, so there is no server to keep alive: each drive runs its own commands.
source "$(dirname "${BASH_SOURCE[0]}")/common.sh"

root="$(mktemp -d "${TMPDIR:-/tmp}/t12-verify-XXXXXX")"
mkdir -p "$root/bin" "$root/home" "$root/work"
touch "$root/$T12V_MARKER"
# Evidence lives OUTSIDE the root so cleanup.sh never removes it.
evidence="${T12V_EVIDENCE:-${TMPDIR:-/tmp}/t12-verify-evidence/$(basename "$root")}"
mkdir -p "$evidence"
echo "$evidence" > "$root/evidence-dir"

echo "t12v: building ./cmd/... from $T12V_MODULE into $root/bin" >&2
# -buildvcs=false: the module sits in a monorepo whose .git is above it. Stdlib-only: no network needed.
go -C "$T12V_MODULE" build -buildvcs=false -o "$root/bin/" ./cmd/... >&2

# Build identity the doctor compares against: the commit plus a hash of uncommitted module changes.
{
  echo "head=$(git -C "$T12V_MODULE" rev-parse HEAD)"
  echo "dirty=$(t12v_tree_hash)"
  echo "go=$(go version)"
} > "$root/build.info"

# Ready check: usage text, exit 2.
set +e
usage="$("$root/bin/t12" 2>&1)"; code=$?
set -e
[ "$code" = 2 ] && [[ "$usage" == "usage: t12 {"* ]] || t12v_die "built t12 did not print its usage (exit $code): $usage"

echo "t12v: ready; root=$root evidence=$evidence" >&2
echo "export T12V_ROOT='$root'"
echo "export T12V_EVIDENCE='$evidence'"
