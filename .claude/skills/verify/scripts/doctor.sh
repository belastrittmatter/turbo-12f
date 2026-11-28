#!/usr/bin/env bash
# Read-only: is this verification root worth driving? Exit 0 = yes, 1 = no (reasons on stdout).
#
#   T12V_ROOT=/tmp/t12-verify-abc123 scripts/doctor.sh
#
# Checks: the root is ours; every cmd/ program is built and runs; the binaries were built from the
# checkout as it is NOW (same commit, same uncommitted module changes); git and go exist; the
# sandbox situation (Landlock) is reported, since verification sandboxes tests with it; the user's
# real HOME/state is not what we would touch; no forge or model token is visible to t12v.sh.
source "$(dirname "${BASH_SOURCE[0]}")/common.sh"
set +e
t12v_require_root
bad=0
ok()   { echo "ok    $*"; }
no()   { echo "FAIL  $*"; bad=1; }
note() { echo "note  $*"; }

# 1. binaries: one per directory under cmd/.
for d in "$T12V_MODULE"/cmd/*/; do
  n="$(basename "$d")"
  [ -x "$T12V_ROOT/bin/$n" ] && ok "bin/$n built" || no "bin/$n missing: re-run launch.sh"
done
usage="$("$T12V_ROOT/bin/t12" 2>&1)"; [ $? = 2 ] && [[ "$usage" == "usage: t12 {"* ]] && ok "t12 prints its usage (exit 2)" || no "t12 does not print its usage"

# 2. build matches the checkout.
want_head="$(git -C "$T12V_MODULE" rev-parse HEAD)"
want_dirty="$(t12v_tree_hash)"
have_head="$(sed -n 's/^head=//p' "$T12V_ROOT/build.info")"; have_dirty="$(sed -n 's/^dirty=//p' "$T12V_ROOT/build.info")"
[ "$want_head" = "$have_head" ] && ok "built from HEAD ${have_head:0:10}" || no "built from ${have_head:0:10} but checkout is at ${want_head:0:10}: relaunch"
[ "$want_dirty" = "$have_dirty" ] && ok "module changes since build: none" || no "module source changed since the build: relaunch"

# 3. tools the drives need.
for tool in git go sh sha256sum; do command -v "$tool" >/dev/null && ok "$tool on PATH" || no "$tool missing"; done
note "$(sed -n 's/^go=//p' "$T12V_ROOT/build.info")"

# 4. sandbox: verification runs tests under Landlock (Linux) or Docker; with neither the adapter is "none".
if grep -qw landlock /sys/kernel/security/lsm 2>/dev/null; then ok "Landlock is an active LSM (tests run caged; drive-lane.sh records the adapter actually used)"
else note "Landlock not listed in /sys/kernel/security/lsm: verification runs uncaged here (adapter none)"; fi

# 5. isolation: the root is not the user's real state, evidence dir is outside the root.
case "$T12V_EVIDENCE" in "$T12V_ROOT"*) no "evidence dir is inside the root; cleanup would delete it" ;; *) ok "evidence dir outside the root: $T12V_EVIDENCE" ;; esac
[ "$T12V_ROOT" != "$HOME" ] && ok "t12 HOME will be $T12V_ROOT/home, not $HOME" || no "root equals HOME"
t="$(env | grep -c -E '^(GITHUB_TOKEN|GITLAB_TOKEN|BITBUCKET_TOKEN|ASANA_TOKEN)=')"
[ "$t" = 0 ] && ok "no forge/tracker token in the environment" || note "$t forge/tracker token(s) set in your shell; t12v.sh strips them from every command"

# 6. stale state: leftover scratch homes from earlier drives of THIS root.
n="$(find "$T12V_ROOT/work" -mindepth 1 -maxdepth 1 -type d 2>/dev/null | wc -l)"
note "$n scratch workspace(s) under $T12V_ROOT/work (scratch-repo.sh refuses a name it already used)"

[ "$bad" = 0 ] && echo "doctor: OK" || echo "doctor: NOT OK"
exit "$bad"
