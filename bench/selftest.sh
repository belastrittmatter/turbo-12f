#!/usr/bin/env bash
# Checks bench.sh, baseline.sh, and t12-bench control flow with stubs without calling any model or FactoryBench daemon.
#   ./selftest.sh   -> prints `selftest: ok` or the first failed check, exits 0/1.
set -uo pipefail
src="$(cd "$(dirname "$0")" && pwd)"
t="$(mktemp -d)"
trap 'rm -rf "$t"' EXIT
mkdir -p "$t/bin" "$t/t12bin" "$t/fb/tokens" "$t/tasks" "$t/checks" "$t/fixtures"
cp "$src/bench.sh" "$src/baseline.sh" "$t/"
cp "$src/tasks/"*.json "$t/tasks/"
cp "$src/checks/"*.sh "$t/checks/"
cp "$src/fixtures/"* "$t/fixtures/"
echo fbt_stub >"$t/fb/tokens/arm"

if ! go -C "$src/.." build -o "$t/bin/t12-bench.real" ./cmd/t12-bench; then
  echo "selftest: FAIL build cmd/t12-bench"
  exit 1
fi
# The real t12-bench reads a request's events and tokens from the database; the stub `t12 run` below plants an
# events.jsonl instead, so `events` and `tokens` read that file. `grade` and the rest are the real program (grade
# needs DATABASE_URL, which the Go test points at a test schema).
cat >"$t/bin/t12-bench" <<'WRAP'
#!/usr/bin/env bash
sub="${1:-}"
home="" req=""
args=("$@")
for ((i = 1; i < ${#args[@]}; i++)); do
  case "${args[i]}" in --home) home="${args[i+1]}" ;; --request) req="${args[i+1]}" ;; esac
done
ev="$home/requests/$req/events.jsonl"
case "$sub" in
  events) cat "$ev" ;;
  tokens) jq -s '[.[] | select(.type == "session") | .detail.usage[]? | .input + .output + .cache_read + .cache_write] | add // 0' "$ev" ;;
  *) exec "$(dirname "$0")/t12-bench.real" "$@" ;;
esac
WRAP
chmod +x "$t/bin/t12-bench"

stub() { printf '#!/usr/bin/env bash\n%s\n' "$2" >"$1"; chmod +x "$1"; }
stub "$t/bin/curl" 'exit 0'
stub "$t/bin/omp" 'echo "${STUB_OMP:-omp/19.0.1}"'
stub "$t/bin/claude" 'echo "${STUB_CLAUDE:-2.1.0 (Claude Code)}"'
cat >"$t/bin/docker" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "run" ]; then
  if [ "${STUB_DOCKER_FAIL:-}" = 1 ]; then
    echo "FAIL: expected Gartenweg 5, 10115 Berlin" >&2
    exit 1
  fi
  if [ -n "${STUB_FAIL_STATE_FILE:-}" ]; then
    count="$(cat "$STUB_FAIL_STATE_FILE" 2>/dev/null || echo 0)"
    count=$((count + 1))
    echo "$count" >"$STUB_FAIL_STATE_FILE"
    if [ "$count" -eq 2 ]; then
      echo "FAIL: synthetic intermittent check failure on run 2" >&2
      exit 1
    fi
  fi
fi
exit 0
EOF
chmod +x "$t/bin/docker"

cat >"$t/fb/factorybench" <<'EOF'
#!/usr/bin/env bash
echo "$*" >>"$(dirname "$0")/calls"
[ "${STUB_FB:-}" != fail ] || exit 1
case "${1:-}" in
  factory) echo "fbt_stub_01" ;;
  report)  echo "factorybench-report: ok" ;;
esac
EOF
chmod +x "$t/fb/factorybench"

cat >"$t/t12bin/t12" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
cmd="${1:-}"
home="" req="" project="" name=""
for ((i = 1; i <= $#; i++)); do
  next=$((i + 1))
  case "${!i}" in
    --home)        home="${!next:-}" ;;
    --request)     req="${!next:-}" ;;
    --project-dir) project="${!next:-}" ;;
    --name)        name="${!next:-}" ;;
  esac
done
[ -z "${STUB_T12_LOG:-}" ] || echo "$*" >>"$STUB_T12_LOG"
case "$cmd" in
  ask)
    if [ -n "$req" ]; then
      echo "request: $req (turn 2)"
      echo "ready: confirm with ..."
    else
      saw_source=0 saw_issues=0
      for a in "$@"; do
        [ "$a" = "--source" ] && saw_source=1
        [ "$a" = "--issues-file" ] && saw_issues=1
      done
      if [ "$saw_source" = 1 ] && [ "$saw_issues" = 1 ]; then
        echo "selftest t12 stub: --source and --issues-file both passed" >&2
        exit 2
      fi
      echo "request: r-1 (turn 1)"
      echo "ready: confirm with ..."
    fi
    ;;
  confirm)
    if [ -n "$project" ] && [ ! -d "$project/.git" ]; then
      mkdir -p "$project/.t12"
      git -C "$project" init -q -b main
      git -C "$project" -c user.name=stub -c user.email=stub@t12.invalid commit -q --allow-empty -m base
      git -C "$project" checkout -q -b staging
      cat >"$project/.t12/config.json" <<JSON
{
  "schema": 1,
  "name": "${name:-stub-app}",
  "type": "web-blog",
  "stack": "Node.js",
  "cage_image": "t12-web-blog:2",
  "serve_url": "http://127.0.0.1:8787",
  "branches": {"main": "main", "staging": "staging"},
  "delivery": {"target": "cloudflare-workers"},
  "commands": {
    "install": ["true"],
    "build": ["true"],
    "lint": ["true"],
    "typecheck": ["true"],
    "unit": ["true"],
    "unit_files": ["echo", "{files}"],
    "serve": ["node", "server.mjs"],
    "deploy_dry_run": ["true"]
  },
  "globs": {"source": ["src/**"], "test": ["test/**"]}
}
JSON
      echo '{"schema":1}' >"$project/.t12/preferences.json"
      git -C "$project" add -f .t12/config.json .t12/preferences.json
      git -C "$project" -c user.name=stub -c user.email=stub@t12.invalid -c commit.gpgsign=false commit -q -m bootstrap
      git -C "$project" checkout -q main
    fi
    echo "confirmed"
    ;;
  run)
    mkdir -p "$home/requests/r-1"
    cat >"$home/requests/r-1/events.jsonl" <<'EV'
{"seq":1,"type":"task-added","lane":"t1"}
{"seq":2,"type":"session","detail":{"id":"s1","usage":[{"model":"m","input":100,"output":50,"cache_read":25,"cache_write":10,"reasoning":15}]}}
{"seq":3,"type":"merged","lane":"t1"}
EV
    if [ "${STUB_RUN:-ok}" = "question" ]; then
      echo '{"seq":4,"type":"question","lane":"t1"}' >>"$home/requests/r-1/events.jsonl"
    fi
    if [ "${STUB_RUN:-ok}" = "mutate_main" ] && [ -n "$home" ] && [ -d "$home/project/.git" ]; then
      git -C "$home/project" checkout -q main
      git -C "$home/project" -c user.name=stub -c user.email=stub@t12.invalid -c commit.gpgsign=false commit -q --allow-empty -m "bad mutation on main"
    fi
    [ "${STUB_RUN:-ok}" = noline ] || echo "factorybench attempt: t12-att-1"
    [ "${STUB_RUN:-ok}" != hang ] || { echo $$ >"$STUB_PIDFILE"; trap '' TERM; while :; do sleep 1; done; }
    [ "${STUB_RUN:-ok}" = ok ] || [ "${STUB_RUN:-ok}" = noline ] || [ "${STUB_RUN:-ok}" = mutate_main ]
    ;;
esac
EOF
chmod +x "$t/t12bin/t12"

fail=0
check() {
  local name="$1" want_exit="$2" want_fb="$3" task_file="${4:-$t/tasks/bike-hours.json}" harness="${5:-omp}" arm="${6:-arm}"
  local got calls
  T12_BENCH_HOME="$t" T12_BIN="$t/t12bin" T12_BENCH_HELPER="$t/bin/t12-bench" \
    "$t/bench.sh" "$task_file" "$harness" "$arm" >"$t/out" 2>&1
  got=$?
  calls="$(cat "$t/fb/calls" 2>/dev/null)"
  rm -f "$t/fb/calls"
  if [ "$got" != "$want_exit" ] || { [ -n "$want_fb" ] && ! grep -q -- "$want_fb" <<<"$calls"; } || { [ -z "$want_fb" ] && [ -n "$calls" ]; }; then
    echo "selftest: FAIL $name (exit $got, want $want_exit; factorybench calls: ${calls:-none})"; sed 's/^/  /' "$t/out"; fail=1
  fi
}

STUB_RUN=ok check pass 0 'emit attempt.finished --attempt t12-att-1 --key finished --json {"status":"completed","reason":"bench pass: lanes=1/1 paused=0 blocked=0"}'
grep -q '^bench: pass .*tokens=185 ' "$t/out" || { echo "selftest: FAIL tokens=185 missing on bench line"; sed 's/^/  /' "$t/out"; fail=1; }

STUB_RUN=fail check fail 1 'emit attempt.finished --attempt t12-att-1 --key finished --json {"status":"failed","reason":"bench fail: lanes=1/1 paused=0 blocked=0 flow-exit=1"}'
STUB_RUN=question check open-wait 1 'emit human.resumed --attempt t12-att-1 --key abandoned'
STUB_RUN=noline check no-attempt-line 0 ''
grep -q "no 'factorybench attempt:' line" "$t/out" || { echo "selftest: FAIL no-attempt-line is not logged"; fail=1; }
STUB_RUN=ok STUB_OMP=omp/18.22.2 check old-omp 1 ''
STUB_RUN=ok STUB_FB=fail check emit-fails 0 'emit attempt.finished'
grep -q "emit attempt.finished failed; attempt t12-att-1 not finished" "$t/out" || { echo "selftest: FAIL a failed emit is not logged"; fail=1; }
grep -q '^bench: pass ' "$t/out" || { echo "selftest: FAIL a failed emit hides the bench: line"; fail=1; }

STUB_RUN=hang STUB_PIDFILE="$t/stub.pid" MAX_WALL_S=1 check wall-cap 1 'emit attempt.finished --attempt t12-att-1 --key finished --json {"status":"failed","reason":"bench fail: lanes=1/1 paused=0 blocked=0 timed-out'
sleep 1
if kill -0 "$(cat "$t/stub.pid" 2>/dev/null)" 2>/dev/null; then
  echo "selftest: FAIL wall-cap left a process that ignores TERM running"; kill -9 "$(cat "$t/stub.pid")"; fail=1
fi

jq '.check = "checks/does-not-exist.sh"' "$t/tasks/bike-hours.json" >"$t/tasks/missing-check.json"
rm -f "$t/t12.calls"
STUB_T12_LOG="$t/t12.calls" STUB_RUN=ok check preflight-missing-check 1 '' "$t/tasks/missing-check.json"
if [ -s "$t/t12.calls" ]; then
  echo "selftest: FAIL preflight-missing-check invoked t12 before failing"; fail=1
fi

cp "$t/checks/bike-hours.sh" "$t/checks/noexec.sh"
chmod 0644 "$t/checks/noexec.sh"
jq '.check = "checks/noexec.sh"' "$t/tasks/bike-hours.json" >"$t/tasks/noexec-check.json"
rm -f "$t/t12.calls"
STUB_T12_LOG="$t/t12.calls" STUB_RUN=ok check preflight-nonexec-check 1 '' "$t/tasks/noexec-check.json"
if [ -s "$t/t12.calls" ]; then
  echo "selftest: FAIL preflight-nonexec-check invoked t12 before failing"; fail=1
fi
rm -f "$t/tasks/missing-check.json" "$t/tasks/noexec-check.json" "$t/checks/noexec.sh"

STUB_DOCKER_FAIL=1 STUB_RUN=ok check hidden-check-fail 1 '"status":"failed"' "$t/tasks/plant-sitting.json"
if ! grep -q 'Gartenweg 5, 10115 Berlin' "$t/out" || ! grep -q '^bench: fail .*hidden-check=' "$t/out"; then
  echo "selftest: FAIL hidden-check-fail missing assertion text in output"; sed 's/^/  /' "$t/out"; fail=1
fi

STUB_RUN=ok check claude-t12-bin 0 '"status":"completed"' "$t/tasks/bike-hours.json" claude arm-claude

rm -f "$t/t12.calls"
STUB_T12_LOG="$t/t12.calls" STUB_RUN=ok check brownfield-ok 0 '"status":"completed"' "$t/tasks/brownfield-notes-search.json"
grep -q -- '--project-dir .*/project' "$t/t12.calls" || { echo "selftest: FAIL brownfield did not pass --project-dir"; fail=1; }
bf_home="$(sed -n 's/.*home=\([^ ]*\).*/\1/p' "$t/out" | tail -1)"
if [ -z "$bf_home" ] || git -C "$bf_home/project" show refs/heads/main:.t12/config.json >/dev/null 2>&1; then
  echo "selftest: FAIL brownfield main branch contains .t12/config.json"; fail=1
fi

STUB_RUN=mutate_main check brownfield-main-moved 1 '"status":"failed"' "$t/tasks/brownfield-tasks-status.json"
grep -q 'main branch main moved' "$t/out" || { echo "selftest: FAIL brownfield-main-moved did not report main moved"; sed 's/^/  /' "$t/out"; fail=1; }

rm -f "$t/t12.calls"
STUB_T12_LOG="$t/t12.calls" STUB_RUN=ok check multi-issue-steps 0 '"status":"completed"' "$t/tasks/multi-issue-reversal.json"
confirm_line="$(grep -n '^confirm ' "$t/t12.calls" | head -1 | cut -d: -f1)"
add_line="$(grep -n -- '--add-issue t12-bench/bench#12' "$t/t12.calls" | head -1 | cut -d: -f1)"
rem_line="$(grep -n -- '--remove-issue t12-bench/bench#11' "$t/t12.calls" | head -1 | cut -d: -f1)"
set_line="$(grep -n -- '--set-issues t12-bench/bench#10 --set-issues t12-bench/bench#13' "$t/t12.calls" | head -1 | cut -d: -f1)"
if [ -z "$confirm_line" ] || [ -z "$add_line" ] || [ -z "$rem_line" ] || [ -z "$set_line" ] || \
   [ "$add_line" -ge "$confirm_line" ] || [ "$rem_line" -ge "$confirm_line" ] || [ "$set_line" -ge "$confirm_line" ]; then
  echo "selftest: FAIL multi-issue steps did not all run before confirm"; cat "$t/t12.calls"; fail=1
fi
grep -q -- '--issues-file .*/fixtures/multi-issue-issues.json' "$t/t12.calls" || { echo "selftest: FAIL multi-issue missing --issues-file"; fail=1; }

T12_BENCH_HOME="$t" T12_BIN="$t/t12bin" T12_BENCH_HELPER="$t/bin/t12-bench" \
  STUB_RUN=ok REPEATS=1 HARNESSES=omp TASKS="$t/tasks/bike-hours.json" \
  "$t/baseline.sh" >"$t/base1.out" 2>&1
rc1=$?
if [ "$rc1" -ne 0 ] || ! grep -q 'arm=t12-omp-r1 ' "$t/base1.out" || ! grep -q 'pass@1' "$t/base1.out" || grep -qi 'NaN' "$t/base1.out"; then
  echo "selftest: FAIL baseline REPEATS=1 (exit $rc1)"; sed 's/^/  /' "$t/base1.out"; fail=1
fi

T12_BENCH_HOME="$t" T12_BIN="$t/t12bin" T12_BENCH_HELPER="$t/bin/t12-bench" \
  STUB_RUN=ok STUB_FAIL_STATE_FILE="$t/run-counter" HARNESSES="omp claude" TASKS="$t/tasks/bike-hours.json" \
  "$t/baseline.sh" >"$t/base3.out" 2>&1
rc3=$?
if [ "$rc3" -ne 0 ]; then
  echo "selftest: FAIL baseline REPEATS=3 default exited $rc3"; sed 's/^/  /' "$t/base3.out"; fail=1
fi
for want in 'arm=t12-omp-r1' 'arm=t12-omp-r2' 'arm=t12-omp-r3' 'arm=t12-claude-r1' 'arm=t12-claude-r2' 'arm=t12-claude-r3' 'pass@3' 'pass^3' 'elapsed(med/iqr)' 'tokens(med/iqr)' 'factorybench-report: ok'; do
  if ! grep -q -- "$want" "$t/base3.out"; then
    echo "selftest: FAIL baseline REPEATS=3 missing '$want'"; sed 's/^/  /' "$t/base3.out"; fail=1
  fi
done

[ "$fail" = 0 ] && echo "selftest: ok"
exit "$fail"
