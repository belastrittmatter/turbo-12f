#!/usr/bin/env bash
# Run one factory program in the isolated environment and append the proof to the transcript.
#
#   scripts/t12v.sh t12 status --home "$H" --task-id demo-1     # exit code is passed through
#   scripts/t12v.sh git -C "$REPO" log --oneline                # any other command is fine too
#
# The first word may be a program from $T12V_ROOT/bin (t12, t12-adapter, ...); it is found on PATH.
# Isolation: HOME is $T12V_ROOT/home, git ignores global/system config, the machine-wide timed-run
# lock is $T12V_ROOT/timed.lock (so a run of the user's real factory is never blocked or measured),
# and every forge/tracker token is removed so no command can reach GitHub, GitLab, Bitbucket or Asana.
# The transcript ($T12V_EVIDENCE/transcript.log) gets: command, stdout, stderr, exit code.
source "$(dirname "${BASH_SOURCE[0]}")/common.sh"
t12v_require_root
[ "$#" -gt 0 ] || t12v_die "usage: t12v.sh <program> [args...]"

out="$(mktemp "$T12V_ROOT/out.XXXXXX")"; err="$(mktemp "$T12V_ROOT/err.XXXXXX")"
set +e
env -u GITHUB_TOKEN -u GITLAB_TOKEN -u BITBUCKET_TOKEN -u ASANA_TOKEN -u GH_TOKEN \
    -u OPENAI_API_KEY -u ANTHROPIC_API_KEY -u OMP_PROFILE \
    HOME="$T12V_ROOT/home" XDG_CONFIG_HOME="$T12V_ROOT/home/.config" \
    GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_TERMINAL_PROMPT=0 \
    T12_TIMED_LOCK="$T12V_ROOT/timed.lock" \
    PATH="$T12V_ROOT/bin:$PATH" \
    "$@" >"$out" 2>"$err"
code=$?
set -e

{
  printf '$ %q' "$1"; shift; printf ' %q' "$@"; printf '\n'
  sed 's/^/  | /' "$out"
  [ -s "$err" ] && sed 's/^/  ! /' "$err"
  printf '  exit=%s\n\n' "$code"
} >> "$T12V_EVIDENCE/transcript.log"

cat "$out"; cat "$err" >&2
rm -f "$out" "$err"
exit "$code"
