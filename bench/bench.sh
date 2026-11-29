#!/usr/bin/env bash
# One new-core t12 request, from a first sentence to merged lanes and hidden functional checks, reported to FactoryBench.
#   ./bench.sh tasks/<task>.json [omp|claude] [ARM]
# Env: T12_BENCH_HOME (the run data: homes/, fb/, factories/, bin/, claude-config/; default ~/projects/t12-bench),
#      FACTORY_REF (default origin/main of this repository), MAX_WALL_S (default 7200),
#      MAX_TURNS (Context creator answers, default 8), MAX_RUNS (t12 run calls, default 6),
#      T12_BIN (a built factory/bin to use instead of building FACTORY_REF; for testing the script),
#      T12_BENCH_HELPER (a built t12-bench binary to use instead of building cmd/t12-bench).
# Prints one line `bench: pass|fail ...` and exits 0 on pass, 1 on fail, 2 on bad usage, and sends that result to
# FactoryBench as the attempt's attempt.finished (the attempt `t12 run` printed).
# Nothing can push: confirm gets no --github, so the release pull request body is only stored.
set -euo pipefail
B="$(cd "$(dirname "$0")" && pwd)"
D="${T12_BENCH_HOME:-$HOME/projects/t12-bench}"
usage() { echo "usage: $0 tasks/<task>.json [omp|claude] [ARM]" >&2; exit 2; }
[ -f "${1:-}" ] || usage
task="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
harness="${2:-omp}"
arm="${3:-t12-$harness}"
case "$harness" in omp | claude) ;; *) usage ;; esac

for k in id sentence type acceptor check; do
  [ "$(jq -r ".$k // empty" "$task")" ] || { echo "$task: no $k" >&2; exit 2; }
done
if [ -z "$(jq -r '.issue // (.issues[0] // empty)' "$task")" ]; then
  echo "$task: no issue or issues[]" >&2
  exit 2
fi
id="$(jq -r .id "$task")"

resolve_bench_path() {
  case "$1" in
    /*) printf '%s\n' "$1" ;;
    *)  printf '%s\n' "$B/$1" ;;
  esac
}

check_path="$(resolve_bench_path "$(jq -r .check "$task")")"
if [ ! -f "$check_path" ] || [ ! -x "$check_path" ]; then
  echo "$task: hidden check '$check_path' does not exist or is not executable" >&2
  exit 1
fi

fixture_rel="$(jq -r '.fixture_setup // empty' "$task")"
fixture_path=""
if [ -n "$fixture_rel" ]; then
  fixture_path="$(resolve_bench_path "$fixture_rel")"
  if [ ! -f "$fixture_path" ] || [ ! -x "$fixture_path" ]; then
    echo "$task: fixture_setup '$fixture_path' does not exist or is not executable" >&2
    exit 1
  fi
fi

issues_file_rel="$(jq -r '.issues_file // empty' "$task")"
issues_file_path=""
if [ -n "$issues_file_rel" ]; then
  issues_file_path="$(resolve_bench_path "$issues_file_rel")"
  [ -f "$issues_file_path" ] || { echo "$task: issues_file '$issues_file_path' does not exist" >&2; exit 1; }
fi

if [ -n "${T12_BENCH_HELPER:-}" ]; then
  [ -x "$T12_BENCH_HELPER" ] || { echo "T12_BENCH_HELPER '$T12_BENCH_HELPER' is not executable" >&2; exit 1; }
  t12_bench="$T12_BENCH_HELPER"
else
  [ -f "$B/../go.mod" ] || { echo "cannot build t12-bench: no go.mod at $B/.. and T12_BENCH_HELPER is unset" >&2; exit 1; }
  mkdir -p "$D/bin"
  go -C "$B/.." build -o "$D/bin/t12-bench" ./cmd/t12-bench
  t12_bench="$D/bin/t12-bench"
fi

# Every harness runs one factory build: the commit FACTORY_REF names, built once into a detached worktree under
# $D/factories/<sha>, so the run's factory_config_version names the commit (turbo-12f@<sha>), never `unknown`.
if [ -n "${T12_BIN:-}" ]; then
  bin="$T12_BIN"
else
  src="$(git -C "$B" rev-parse --show-toplevel)"
  ref="${FACTORY_REF:-origin/main}"
  sha="$(git -C "$src" rev-parse --short=7 "$ref^{commit}")"
  wt="$D/factories/$sha"
  bin="$wt/factory/bin"
  if [ ! -x "$bin/t12" ]; then
    [ -d "$wt" ] || git -C "$src" worktree add -q --detach "$wt" "$sha"
    (cd "$wt/factory" && go build -o bin/ ./cmd/...)
  fi
  # An unknown T12_HARNESS silently falls back to agy: refuse before any paid session.
  grep -q "Harnesses *= *\[\]string{.*\"$harness\"" "$wt/factory/internal/project/project.go" ||
    { echo "factory $ref ($sha) has no $harness harness in the new core" >&2; exit 1; }
  echo "factory: $ref = $sha"
fi
export PATH="$D/bin:$bin:$PATH"
unset GITHUB_TOKEN GITLAB_TOKEN BITBUCKET_TOKEN

export T12_HARNESS="$harness"
case "$harness" in
  omp)
    export T12_MODEL=anthropic/claude-sonnet-5-5 T12_OMP_PROFILE=t12-worker
    hv="$(omp --version 2>/dev/null | tail -1)" || true
    [[ $hv == omp/19.* ]] || { echo "omp on PATH is '$hv' ($(command -v omp)); the factory needs omp 19" >&2; exit 1; } ;;
  claude)
    # Claude Code runs on the bench's own login ($D/claude-config/), never the operator's ~/.claude.
    export T12_MODEL=claude-sonnet-5-5 CLAUDE_CONFIG_DIR="$D/claude-config"
    hv="$(claude --version 2>/dev/null | cut -d' ' -f1)" || true ;;
esac
[ -n "$hv" ] && [[ $hv != *'{'* ]] || { echo "$harness --version printed nothing usable ('$hv')" >&2; exit 1; }

# One FactoryBench factory per arm: FactoryBench merges every run of a factory on an issue into one unit,
# so each arm (and each repeat round) needs its own factory id. Registered on first use.
tok="$D/fb/tokens/$arm"
if [ ! -s "$tok" ]; then
  mkdir -p "$D/fb/tokens"
  ( umask 077
    "$D/fb/factorybench" factory add "$arm" --commit-email "$arm@users.noreply.github.com" --db "$D/fb/fb.db" |
      grep -o 'fbt_[0-9a-f]*' >"$tok" ) || { rm -f "$tok"; echo "registering FactoryBench factory $arm failed" >&2; exit 1; }
fi
export FACTORYBENCH_URL=http://127.0.0.1:18180 FACTORYBENCH_TOKEN="$(cat "$tok")"
curl -s -o /dev/null "$FACTORYBENCH_URL/" || { echo "FactoryBench is not running: start ./fb.sh first" >&2; exit 1; }

home="$D/homes/$arm/$id-$(date +%Y%m%d-%H%M%S)-$$"
mkdir -p "$home"
project="$home/project"
acceptor="$(jq -r .acceptor "$task")"
out="$home/last.txt"

pre_main_sha=""
is_brownfield=0
if [ -n "$fixture_path" ]; then
  "$fixture_path" "$project"
  pre_main_sha="$(git -C "$project" rev-parse --verify refs/heads/main)"
  is_brownfield=1
fi

echo "arm: $arm  harness: $harness ($hv)  home: $home"

say() { "$@" 2>&1 | tee "$out"; }
answer() { jq -r --arg k "$1" --argjson i "$2" '.[$k][$i] // "You decide."' "$task"; }

append_flag_values() {
  local flag="$1" json_payload="$2" key="$3"
  local val
  while IFS= read -r val; do
    [ -n "$val" ] && step_cmd+=("$flag" "$val")
  done < <(jq -r --arg k "$key" '(.[$k] // empty) | if type == "array" then .[] else . end' <<<"$json_payload")
}

flow() {
  local req turn=0 step_idx=0 step_count ans="" runs=0 ans_idx
  local -a ask_cmd step_cmd
  ask_cmd=(t12 ask --home "$home" --type "$(jq -r .type "$task")")
  if [ "$is_brownfield" = 1 ]; then
    ask_cmd+=(--project-dir "$project")
  fi
  if [ -n "$issues_file_path" ]; then
    ask_cmd+=(--issues-file "$issues_file_path")
    while IFS= read -r ref; do
      [ -n "$ref" ] && ask_cmd+=(--issue "$ref")
    done < <(jq -r '.issues[]? // empty' "$task")
  else
    ask_cmd+=(--source "$(jq -r .issue "$task")")
  fi
  ask_cmd+=("$(jq -r .sentence "$task")")

  say "${ask_cmd[@]}" || return 1
  req="$(sed -n 's/^request: \([^ ]*\).*/\1/p' "$out" | head -1)"
  [ -n "$req" ] || return 1
  echo "$req" >"$home/request"

  step_count="$(jq -r '(.interview_steps // []) | length' "$task")"
  while true; do
    if [ "$step_idx" -lt "$step_count" ]; then
      [ "$turn" -lt "${MAX_TURNS:-8}" ] || { echo "bench: exceeded MAX_TURNS ($turn) during interview_steps"; return 1; }
      local step_json step_ans
      step_json="$(jq -c --argjson i "$step_idx" '.interview_steps[$i]' "$task")"
      step_cmd=(t12 ask --home "$home" --request "$req")
      [ -z "$issues_file_path" ] || step_cmd+=(--issues-file "$issues_file_path")
      append_flag_values "--add-issue" "$step_json" "add_issue"
      append_flag_values "--remove-issue" "$step_json" "remove_issue"
      append_flag_values "--set-issues" "$step_json" "set_issues"
      step_ans="$(jq -r '.answer // empty' <<<"$step_json")"
      [ -z "$step_ans" ] || step_cmd+=(--answer "$step_ans")
      say "${step_cmd[@]}" || return 1
      step_idx=$((step_idx + 1))
      turn=$((turn + 1))
      continue
    fi
    if grep -q '^ready:' "$out"; then
      say t12 confirm --home "$home" --request "$req" --acceptor "$acceptor" --project-dir "$project" --name "$id" && break
      grep -q 'start gate is open' "$out" || return 1
    fi
    [ "$turn" -lt "${MAX_TURNS:-8}" ] || { echo "bench: still asking after $turn answers"; return 1; }
    ans_idx=$((turn - step_count))
    say t12 ask --home "$home" --request "$req" --answer "$(answer answers "$ans_idx")" || return 1
    turn=$((turn + 1))
  done
  for ((n = 1; n <= ${MAX_RUNS:-6}; n++)); do
    say t12 run --home "$home" --request "$req" ${ans:+--answer "$ans"} && return 0
    ans=""
    if grep -q '^the \(Engineer\|Analyzer\) asks:' "$out"; then
      ans="$(answer run_answers "$runs")"
      runs=$((runs + 1))
    elif grep -q 'waiting for approval' "$out"; then
      for lane in $(sed -n 's/^- lane \([^:]*\):.*/\1/p' "$out"); do
        t12 approve --home "$home" --request "$req" --lane "$lane" --by "$(id -un)" || true
        t12 approve --home "$home" --request "$req" --lane "$lane" --by "$acceptor" || true
      done
    else
      return 1
    fi
  done
  echo "bench: still running after ${MAX_RUNS:-6} t12 runs"
  return 1
}

started=$(date +%s)
under() { local p; for p in $(pgrep -P "$1"); do echo "$p"; under "$p"; done; }
stop() {
  local pids p sig
  touch "$home/$1"
  pids="$(under "$pg")"
  for sig in TERM KILL; do
    # shellcheck disable=SC2086 # one pid per word
    kill -"$sig" -- "-$pg" $pids 2>/dev/null || true
    for p in $pids; do kill -"$sig" -- "-$p" 2>/dev/null || true; done
    [ "$sig" = KILL ] || sleep 5
  done
}
set -m
(flow && rc=0 || rc=$?; echo "$rc" >"$home/flow.rc") 2>&1 | tee "$home/bench.log" &
pg="$(jobs -p %%)"
(sleep "${MAX_WALL_S:-7200}" && kill -USR1 $$) 2>/dev/null &
dog=$!
trap 'kill -- "-$dog" 2>/dev/null; stop interrupted' INT TERM HUP
trap 'stop timed-out' USR1
wait "$pg" || true
kill -- "-$dog" 2>/dev/null || true
trap - INT TERM HUP USR1
set +m

if [ -f "$B/../scripts/container-engine.sh" ]; then
  # shellcheck disable=SC1091
  source "$B/../scripts/container-engine.sh"
  t12_ensure_container_engine "bench" 0 >/dev/null 2>&1 || true
fi

req="$(cat "$home/request" 2>/dev/null || true)"
if [ -n "$req" ]; then
  ids="$(docker ps -aq --filter "label=t12.lane=$req" 2>/dev/null || true)"
  # shellcheck disable=SC2086 # one id per word
  [ -z "$ids" ] || docker rm -f $ids >/dev/null 2>&1 || true
fi

ev="$home/events.export.jsonl"
if [ -n "$req" ]; then "$t12_bench" events --home "$home" --request "$req" > "$ev" 2>/dev/null || rm -f "$ev"; fi
read -r lanes merged paused blocked open < <(
  if [ -n "$req" ] && [ -f "$ev" ]; then
    jq -rs '([.[] | select(.type == "task-added") | .lane] - [.[] | select(.type == "lane-split") | .lane] | unique) as $l
      | ([.[] | select(.type == "merged") | .lane] | unique) as $m
      | "\($l | length) \([$l[] | select(IN($m[]))] | length) \([.[] | select(.type == "problem")] | length) \([.[] | select(.type == "request-blocked" or .type == "answer")] | if last.type == "request-blocked" then 1 else 0 end) \([.[] | select(.type | IN("question", "human-contact", "request-blocked", "answer", "human-response", "input"))] | if (last.type // "") | IN("question", "human-contact", "request-blocked") then 1 else 0 end)"' "$ev"
  else echo "0 0 0 0 0"; fi
)

result=fail
[ "$(cat "$home/flow.rc" 2>/dev/null)" = 0 ] && [ "$lanes" -gt 0 ] && [ "$merged" -eq "$lanes" ] && [ "$paused" -eq 0 ] && [ "$blocked" -eq 0 ] && result=pass
why=""
for f in timed-out interrupted; do [ ! -e "$home/$f" ] || { result=fail why=" $f"; }; done
[ "$(cat "$home/flow.rc" 2>/dev/null)" = 0 ] || why="$why flow-exit=$(cat "$home/flow.rc" 2>/dev/null || echo none)"

tokens=0
if [ -n "$req" ] && [ -f "$ev" ]; then
  tokens="$("$t12_bench" tokens --home "$home" --request "$req" 2>/dev/null || echo 0)"
fi

if [ "$result" = pass ]; then
  grade_cmd=("$t12_bench" grade --home "$home" --request "$req" --repo "$project" --check "$check_path")
  if [ -n "$pre_main_sha" ]; then
    grade_cmd+=(--main-sha "$pre_main_sha")
  fi
  if grade_out="$("${grade_cmd[@]}" 2>&1)"; then
    printf '%s\n' "$grade_out"
  else
    result=fail
    printf '%s\n' "$grade_out" >&2
    grade_reason="$(printf '%s' "$grade_out" | tr '\r\n' '  ' | sed 's/[[:space:]]\{1,\}/ /g; s/^ //; s/ $//' | cut -c1-300)"
    why="$why hidden-check=${grade_reason:-failed}"
  fi
fi

att="$(sed -n 's/^factorybench attempt: *\([^ ]*\).*/\1/p' "$home/bench.log" | tail -1)"
if [ -z "$att" ]; then
  echo "factorybench: t12 printed no 'factorybench attempt:' line; attempt.finished not sent"
else
  [ "$open" = 0 ] || "$D/fb/factorybench" emit human.resumed --attempt "$att" --key abandoned \
    --json '{"reason":"bench ended with the question unanswered"}' ||
    echo "factorybench: emit human.resumed failed; attempt $att not finished"
  "$D/fb/factorybench" emit attempt.finished --attempt "$att" --key finished --json "$(jq -nc \
    --arg s "$([ "$result" = pass ] && echo completed || echo failed)" \
    --arg r "bench $result: lanes=$merged/$lanes paused=$paused blocked=$blocked$why" '{status: $s, reason: $r}')" &&
    echo "factorybench: attempt $att finished ($result)" ||
    echo "factorybench: emit attempt.finished failed; attempt $att not finished"
fi
echo "bench: $result arm=$arm task=$id request=${req:-none} lanes=$merged/$lanes paused=$paused blocked=$blocked elapsed=$(($(date +%s) - started))s tokens=$tokens$why home=$home"
[ "$result" = pass ]
