#!/usr/bin/env bash
# Drive ONE task through the whole core lane to `local-verified`, playing every worker by hand
# (no omp, no model, no network), then audit it with `t12 verify` and prove the audit can fail.
#
#   scripts/drive-lane.sh            # needs T12V_ROOT; makes its own scratch repo named "lane"
#
# Exit 0 only if every assertion below held. Evidence is written to $T12V_EVIDENCE:
#   transcript.log          every command with stdout, stderr and exit code
#   lane/                   run record, event log, evidence files, manifest, status/board/verify output
#   lane/summary.txt        the assertions and their results
# What this covers: prepare, act (analyzer/red/green/refactor/no_cheat_left/verification_done), tdd-step,
# review, qc, check, manifest, verify, probe, board, status. It does NOT cover omp workers, the runner,
# adapters or delivery (see features/delivery-record.md). It leaves the scratch workspace
# ($T12V_ROOT/work/lane, with env.sh) in `local-verified` for the other feature recipes to reuse.
source "$(dirname "${BASH_SOURCE[0]}")/common.sh"
t12v_require_root
set +e   # every step records PASS/FAIL itself; one failure must not hide the later ones
S="$T12V_SKILL_DIR/scripts"
run() { "$S/t12v.sh" "$@"; }

eval "$("$S/scratch-repo.sh" lane)"
H=(--home "$T12V_HOME" --task-id "$T12V_TASK_ID")
WT="$T12V_HOME/worktrees/$T12V_TASK_ID"
out="$T12V_EVIDENCE/lane"; mkdir -p "$out"
tmp="$T12V_ROOT/work/lane/calls"; mkdir -p "$tmp"
: > "$out/summary.txt"
fail=0
expect() { # expect <label> <condition-exit-code>
  if [ "$2" = 0 ]; then echo "PASS $1" | tee -a "$out/summary.txt"; else echo "FAIL $1" | tee -a "$out/summary.txt"; fail=1; fi
}
phase() { run t12 status "${H[@]}" 2>/dev/null | grep -o '"phase": *"[^"]*"' | head -1 | sed 's/.*: *"//; s/"$//'; }
# act <role> <call-file> [patch-file]
act() { local role="$1" call="$2" patch="${3:-}"; local a=(act "${H[@]}" --role "$role" --session "$role-session" --input "$call")
  [ -z "$patch" ] || a+=(--patch "$patch"); run t12 "${a[@]}"; }

# 1. prepare: admits the task, makes branch task/toy-1 and the worktree, records the run.
run t12 prepare --home "$T12V_HOME" --task "$T12V_TASK"; expect "prepare exits 0" $?
[ "$(phase)" = ready ]; expect "phase after prepare is ready" $?
git -C "$T12V_REPO" rev-parse --verify -q refs/heads/task/toy-1 >/dev/null; expect "branch task/toy-1 exists" $?

# 2. analyzer: the test list. The core refuses a list that leaves a criterion uncovered.
run t12 context "${H[@]}" --role analyzer --phase ready > "$out/analyzer-context.txt"; expect "context prints the analyzer step" $?
cat > "$tmp/analyzer.json" <<'EOF'
{"tool":"test_list_ready","args":{"items":[{"text":"greet says v2","kind":"behavior","source":"AC","needed":"","criteria":[0,1],"tier":"unit"}],"gaps":[],"directives":[]}}
EOF
act analyzer "$tmp/analyzer.json"; expect "analyzer test list accepted" $?
[ "$(phase)" = tdd ]; expect "phase after the analyzer list is tdd" $?

# 3. red: one failing test, committed by the core; it must fail at the named assertion line.
mkdir -p "$WT/tests/unit"
printf '. ./app.sh\n[ "$(greet)" = v2 ] && exit 0\necho "FAIL t.sh:3: greet is not v2" >&2\nexit 1\n' > "$WT/tests/unit/t.sh"
cat > "$tmp/red.json" <<'EOF'
{"tool":"red_test_ready","args":{"item_id":"T1","test_file":"tests/unit/t.sh","test_name":"t.sh","last_assertion_line":3,"defeats":"a stub that returns zero","add_items":[]}}
EOF
act red "$tmp/red.json"; expect "red test accepted (it failed at the stated assertion)" $?

# 4. negative control: a green patch that does not fix anything must be refused.
printf 'greet() { echo v1; }\n# noop\n' > "$WT/app.sh"
git -C "$WT" add -A; git -C "$WT" diff --cached --binary HEAD > "$tmp/noop.patch"
git -C "$WT" reset -q --hard HEAD; git -C "$WT" clean -qfd
cat > "$tmp/green.json" <<'EOF'
{"tool":"green_ready","args":{"summary":"make the test pass"}}
EOF
if act green "$tmp/green.json" "$tmp/noop.patch"; then expect "a green patch that leaves the test red is refused" 1; else expect "a green patch that leaves the test red is refused" 0; fi

# 5. green: the real fix, as the real `git diff` a blind worker would send.
printf 'greet() { echo v2; }\n' > "$WT/app.sh"
git -C "$WT" add -A; git -C "$WT" diff --cached --binary HEAD > "$tmp/fix.patch"
git -C "$WT" reset -q --hard HEAD; git -C "$WT" clean -qfd
act green "$tmp/green.json" "$tmp/fix.patch"; expect "green patch accepted" $?

# 6. refactor (nothing to tidy), then the devil pass says nothing cheats.
echo '{"tool":"refactor_done","args":{"summary":"nothing to tidy","changed":false}}' > "$tmp/refactor.json"
: > "$tmp/empty.patch"
act refactor "$tmp/refactor.json" "$tmp/empty.patch"; expect "refactor_done accepted" $?
echo '{"tool":"no_cheat_left","args":{"reason":"the list is covered"}}' > "$tmp/nocheat.json"
act red "$tmp/nocheat.json"; expect "no_cheat_left accepted" $?

# 7. final (deterministic): unit tier + lint on the tip commit in the verification sandbox.
run t12 tdd-step "${H[@]}"; expect "tdd-step (final) exits 0" $?
[ "$(phase)" = qc ]; expect "phase after final is qc" $?

# 8. QC: static checks, verification (e2e tier: none here, recorded as skipped), the verifier (played by hand: a
# passing `verification_done` with an empty skill patch), then both reviews, check, manifest.
qcstep() { run t12 status "${H[@]}" 2>/dev/null | grep -o '"qc": *"[^"]*"' | head -1 | sed 's/.*: *"//; s/"$//'; }
cat > "$tmp/verifier.json" <<'EOF'
{"tool":"verification_done","args":{"outcome":"pass","features":[{"name":"smoke","result":"pass","evidence":". ./app.sh; greet printed v2"}],"formal":{"ran":false,"result":"the toy has no formal skill"},"summary":"drove the smoke feature by hand"}}
EOF
for i in 1 2 3 4 5 6; do
  case "$(qcstep)" in
    review) break ;;
    verifier) act verifier "$tmp/verifier.json" "$tmp/empty.patch"; expect "verification_done accepted (the verifier step)" $? ;;
    *) run t12 qc "${H[@]}" ;;
  esac
done
echo "the toy greet now prints v2; reviewed by hand for verification" > "$tmp/review.md"
for role in reviewer-bugs reviewer-quality; do
  run t12 review "${H[@]}" --role "$role" --session "$role-session" --verdict approve --report "$tmp/review.md"; expect "review approve recorded for $role" $?
done
run t12 check "${H[@]}"; expect "check exits 0" $?
[ "$(phase)" = local-verified ]; expect "phase is local-verified" $?
run t12 manifest "${H[@]}"; expect "manifest written (evidence/manifest.txt, hashed into the event log)" $?

# 9. the audit, and a side-effect check: the product repo's trunk was never touched.
run t12 verify "${H[@]}" | tee "$out/verify.txt"; expect "t12 verify passes on the untouched run" ${PIPESTATUS[0]}
grep -q '^PASS event-chain' "$out/verify.txt"; expect "verify reports PASS event-chain" $?
run t12 probe "${H[@]}" > "$out/probe.txt"; expect "safety probes pass (credential access and external effects are denied in the sandbox)" $?
[ "$(git -C "$T12V_REPO" show main:app.sh)" = 'greet() { echo v1; }' ]; expect "trunk main still has v1 (factory only wrote the task branch)" $?
[ "$(git -C "$T12V_REPO" show task/toy-1:app.sh)" = 'greet() { echo v2; }' ]; expect "candidate branch task/toy-1 has v2" $?

# 10. negative control: corrupt one evidence file; verify must now fail, and pass again once restored.
victim="$(find "$T12V_HOME/evidence/$T12V_TASK_ID" -type f | sort | head -1)"
cp "$victim" "$tmp/victim.bak"; echo tampered >> "$victim"
if run t12 verify "${H[@]}" > "$out/verify-tampered.txt"; then expect "verify FAILS after an evidence file is altered" 1; else expect "verify FAILS after an evidence file is altered" 0; fi
cp "$tmp/victim.bak" "$victim"
run t12 verify "${H[@]}" >/dev/null; expect "verify passes again after the file is restored" $?

# 11. snapshot the run's state for the evidence dir (copies, so cleanup can delete the root).
run t12 status "${H[@]}" > "$out/status.json"
run t12 board --home "$T12V_HOME" > "$out/board.txt"
cp -r "$T12V_HOME/evidence/$T12V_TASK_ID" "$out/evidence-files"
cp "$T12V_HOME"/runs/"$T12V_TASK_ID".json "$T12V_HOME"/runs/"$T12V_TASK_ID".events.jsonl "$out/"
cat "$out/board.txt"

adapter="$(grep -o '"sandbox_adapter": *"[a-z]*"' "$out/toy-1.json" | head -1)"
echo "note sandbox recorded in the run: ${adapter:-none recorded}" | tee -a "$out/summary.txt"

if [ "$fail" = 0 ]; then echo "lane: ALL PASS (evidence: $T12V_EVIDENCE)"; else echo "lane: FAILURES, see $out/summary.txt"; fi
exit "$fail"
