#!/usr/bin/env bash
# Remove everything a verification run created, and nothing else. Evidence is kept.
#
#   T12V_ROOT=/tmp/t12-verify-abc123 scripts/cleanup.sh
#
# Removes: $T12V_ROOT (binaries, scratch repos, state homes, worktrees, HOME, lock).
# Keeps:   $T12V_EVIDENCE (default /tmp/t12-verify-evidence/<root name>).
# Kills:   only processes whose command line or cwd is inside $T12V_ROOT (nothing is killed by name).
# t12 leaves no daemon, so normally there is nothing to kill; the check is for a drive that was
# interrupted mid-command (a hung `t12 qc`, a leftover timed-run child).
source "$(dirname "${BASH_SOURCE[0]}")/common.sh"
t12v_require_root
root="$(cd "$T12V_ROOT" && pwd -P)"
case "$root" in /|/tmp|/home|"$HOME") t12v_die "refusing to remove $root" ;; esac

for p in /proc/[0-9]*; do
  pid="${p#/proc/}"; [ "$pid" = "$$" ] && continue
  cwd="$(readlink "$p/cwd" 2>/dev/null || true)"
  cmd="$(tr '\0' ' ' < "$p/cmdline" 2>/dev/null || true)"
  if [[ "$cwd" == "$root"* || "$cmd" == *"$root/"* ]]; then
    echo "t12v: stopping pid $pid started by this run: ${cmd:0:120}" >&2
    kill "$pid" 2>/dev/null || true
  fi
done
sleep 0.3

# Worktrees are registered in the scratch repos only, which live under the root, so removal is enough.
rm -rf "$root"
[ ! -e "$root" ] || t12v_die "could not remove $root"
echo "t12v: removed $root; evidence kept at $T12V_EVIDENCE" >&2
ls -1 "$T12V_EVIDENCE" >&2
