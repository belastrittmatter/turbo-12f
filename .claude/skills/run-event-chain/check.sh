#!/usr/bin/env bash
# One command for the run-event-chain verification.
#
#   .claude/skills/run-event-chain/check.sh              model + real code (about a minute)
#   .claude/skills/run-event-chain/check.sh model        only the TLC model (about 20 s)
#   .claude/skills/run-event-chain/check.sh real         only the real-code stress test
#   .claude/skills/run-event-chain/check.sh trace NAME   print TLC's counterexample for model/cfg/NAME.cfg
#
# Exit status: 0 every result is the expected one (known findings still open count as expected),
#              1 a property that must hold failed: a real bug or a model error (read SKILL.md),
#              2 the tooling could not run, 3 a mutant passed or a finding no longer reproduces: the
#              verification or the code changed in a way SKILL.md must be updated for.
set -uo pipefail

dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
factory="$(cd "$dir/../../.." && pwd)"
skill_rel=".claude/skills/run-event-chain"
mode="${1:-all}"

# name:expectation:property TLC must name when the run is expected to fail
cases=(
  "core:PASS:"
  "core-wide:PASS:"
  "core-repeat:PASS:"
  "fixed-halt:PASS:"
  "fixed-probe:PASS:"
  "fixed-archive:PASS:"
  "finding-archive:FAIL:ArchiveChainIntact"
  "mutant-lane-no-run-lock:FAIL:ChainIntact"
  "mutant-overlay-lanes:FAIL:LaneRowsMatchFiles"
  "mutant-overlay-probes:FAIL:NoLostRunWrite"
  "mutant-overlay-phase:FAIL:PhaseSticky"
  "mutant-integrator-no-phase-recheck:FAIL:NoWorkAfterHalt"
  "mutant-lane-no-phase-recheck:FAIL:NoWorkAfterHalt"
)

# Source files the model describes. Keep in step with the coverage table in SKILL.md.
covered=(
  internal/model/model.go
  internal/model/lanes.go
  internal/model/supersede.go
  internal/store/store.go
  internal/cli/lanehost.go
  internal/cli/lanes.go
  internal/cli/pause.go
  internal/cli/probe.go
  internal/cli/verify.go
  internal/cli/act.go
  internal/cli/tdd_step.go
  internal/cli/steps.go
  internal/cli/prepare.go
  internal/cli/cli.go
  internal/record/active.go
  internal/model/run.go
)

status=0
bump() { # keep the most serious status: 2 > 1 > 3 > 0
  local new="$1"
  case "$status:$new" in
    *:0) ;;
    2:*) ;;
    *:2) status=2 ;;
    1:*) ;;
    *:1) status=1 ;;
    *) status="$new" ;;
  esac
}

scratch="$(mktemp -d "${TMPDIR:-/tmp}/run-event-chain.XXXXXX")"
trap 'rm -rf "$scratch"' EXIT

drift() {
  local sync
  sync="$(sed -n 's/^Sync commit: `\([0-9a-f]\{40\}\)`.*/\1/p' "$dir/SKILL.md" | head -n1)"
  if [[ -z "$sync" ]]; then echo "DRIFT? SKILL.md has no 'Sync commit:' line"; bump 2; return; fi
  if ! git -C "$factory" cat-file -e "$sync^{commit}" 2>/dev/null; then
    echo "DRIFT? sync commit $sync is not in this repository"; bump 2; return
  fi
  local changed
  changed="$(cd "$factory" && git diff --name-only "$sync" -- "${covered[@]}")"
  if [[ -n "$changed" ]]; then
    echo "DRIFT: covered files changed since the sync commit ${sync:0:12}; read the diff against the model before trusting a pass:"
    sed 's/^/  /' <<<"$changed"
    echo "  git -C factory diff ${sync:0:12} -- <file>"
  else
    echo "sync: covered files are unchanged since ${sync:0:12}"
  fi
}

jar=""
need_jar() {
  [[ -n "$jar" ]] && return 0
  if ! jar="$("$dir/bootstrap.sh")"; then echo "FAIL: could not get tla2tools.jar (see bootstrap.sh)"; bump 2; return 1; fi
}

tlc() { # tlc NAME -> output in $scratch/NAME.out, TLC's exit code returned
  local name="$1"
  java -XX:+UseParallelGC -cp "$jar" tlc2.TLC -noTE -deadlock -workers auto -metadir "$scratch/states-$name" \
    -config "$dir/model/cfg/$name.cfg" "$dir/model/RunChain.tla" >"$scratch/$name.out" 2>&1
}

trace() { # the shortest counterexample, one action per line, then the state it ends in
  awk '/^State [0-9]+:/ {print "  " $0} /^Error:/ {print $0}' "$1" | sed 's/ line [0-9]*, col [0-9]* to line [0-9]*, col [0-9]* of module RunChain//'
}

run_model() {
  need_jar || return
  echo "== model (TLC $(basename "$jar"), $(grep -c . <<<"$(printf '%s\n' "${cases[@]}")") configurations)"
  local entry name want prop out
  for entry in "${cases[@]}"; do
    IFS=: read -r name want prop <<<"$entry"
    tlc "$name"; out="$scratch/$name.out"
    local states violated
    states="$(sed -n 's/^\([0-9,]*\) states generated, \([0-9,]*\) distinct.*/\2 distinct states/p' "$out" | head -n1)"
    violated="$(sed -n 's/^Error: \(Invariant\|Action property\|Temporal property\) \(.*\) is violated.*/\2/p' "$out" | head -n1)"
    if grep -q "No error has been found" "$out"; then
      if [[ "$want" == PASS ]]; then
        echo "ok    $name: passes ($states)"
      elif [[ "$name" == finding-* ]]; then
        echo "CHANGED $name: the finding no longer reproduces; the code changed. Update SKILL.md findings and move it into core.cfg"; bump 3
      else
        echo "CHANGED $name: a mutant passed ($states): the properties can no longer catch '$prop'. Fix the model or SKILL.md"; bump 3
      fi
    elif [[ -n "$violated" ]]; then
      if [[ "$want" == FAIL && "$violated" == "$prop" ]]; then
        if [[ "$name" == finding-* ]]; then echo "known $name: $violated is violated, as recorded in SKILL.md (finding still open)"
        else echo "ok    $name: $violated is violated, as a mutant must ($states)"; fi
      elif [[ "$want" == PASS ]]; then
        echo "FAIL  $name: $violated is violated on the code as modeled. Counterexample:"; trace "$out"; bump 1
      else
        echo "CHANGED $name: expected $prop to fail, got $violated"; trace "$out"; bump 3
      fi
    else
      echo "ERROR $name: TLC did not finish; last lines:"; tail -n 15 "$out" | sed 's/^/  /'; bump 2
    fi
  done
}

run_real() {
  command -v go >/dev/null || { echo "FAIL: go is not on PATH"; bump 2; return; }
  echo "== real code (go test ./$skill_rel/realcheck/, ${RUN_EVENT_CHAIN_ROUNDS:-30} rounds)"
  local out="$scratch/real-chain.out"
  if go -C "$factory" test "./$skill_rel/realcheck/" -count=1 -run '^TestChain' >"$out" 2>&1; then
    echo "ok    TestChain*: chain intact, verify clean, no lost event, no lost lane row, no lane result after a pause"
  elif grep -q -- '--- FAIL' "$out"; then
    echo "FAIL  TestChain*: the property does not hold on the real code:"; grep -v '^\(FAIL\|ok\)\s' "$out" | head -n 12 | sed 's/^/  /'; bump 1
  else
    echo "ERROR TestChain*: the test did not run:"; head -n 15 "$out" | sed 's/^/  /'; bump 2
  fi
  local entry test marker
  for entry in "TestFindingConcurrentRejectionsForkTheArchivedLog:FINDING F3"; do
    test="${entry%%:*}"; marker="${entry#*:}"; out="$scratch/real-$test.out"
    if go -C "$factory" test "./$skill_rel/realcheck/" -count=1 -run "^$test\$" >"$out" 2>&1; then
      echo "CHANGED $test: the finding no longer reproduces on the real code. Update SKILL.md findings and promote the test to TestChain"; bump 3
    elif grep -q "$marker" "$out"; then
      echo "known $test: $(grep -o "$marker.*" "$out" | head -n1 | cut -c1-210)"
    else
      echo "ERROR $test: the test did not run as expected:"; head -n 15 "$out" | sed 's/^/  /'; bump 2
    fi
  done
}

case "$mode" in
  trace)
    name="${2:?usage: check.sh trace NAME (a file in model/cfg without .cfg)}"
    need_jar || exit 2
    tlc "$name"; trace "$scratch/$name.out"; grep -E 'No error|distinct states' "$scratch/$name.out"; exit 0 ;;
  model) drift; run_model ;;
  real)  drift; run_real ;;
  all)   drift; run_model; run_real ;;
  *) echo "usage: check.sh [all|model|real|trace NAME]" >&2; exit 2 ;;
esac

case "$status" in
  0) echo "RESULT: every check is as expected." ;;
  1) echo "RESULT: a property that must hold failed. See SKILL.md, 'A failure is a bug or a modeling error'." ;;
  2) echo "RESULT: the tooling could not run." ;;
  3) echo "RESULT: a result differs from the recorded expectation. See SKILL.md, 'When the check changes'." ;;
esac
exit "$status"
