# The TDD lane

A prepared task moves through analyzer, red, green, refactor, `final`, QC (`static`, `verification`, `verifier`, `review` by `reviewer-bugs` and `reviewer-quality`), and `check` to `local-verified`. A worker (omp, or you by hand) ends each step with a tool call that `t12 act` validates; the core runs the tests itself in a sandbox, records the result as hashed evidence, and decides the next step. Refusals are part of the feature: a test that passes at red, a green that leaves the test red, an uncovered criterion.

## Sub-features

- `TL-analyzer`: the test list must cover every acceptance criterion.
- `TL-red`: one failing test per item, failing at the stated assertion line; a passing test is a "tautology" refusal.
- `TL-green`: a patch from the blind worktree is applied and the unit tier must pass; a failing green is refused.
- `TL-roles`: a role may only call its own tools.
- `TL-refactor`: `refactor_done` (or skipped after a small green).
- `TL-final-qc`: `t12 tdd-step` pins the candidate; `t12 qc` runs the `static` checks, then `verification` (the e2e tier, or records it skipped when none is configured); the `verifier` ends its step with `verification_done` (`t12 act --role verifier --patch FILE`; a pass moves QC to review, a fail sends the run back to green, blocked pauses it); `t12 review` records both `reviewer-bugs` and `reviewer-quality`; `t12 check` certifies `local-verified`.
- `TL-parallel`: units/lanes (`--unit`). Not seeded; skip and say so.

## How to get to it (user POV)

- v1 CLI commands (`llms.txt` and `docs-site/content/docs/reference/cli.mdx`): `t12 context`, `t12 act`, `t12 tdd-step`, `t12 qc`, `t12 review`, `t12 check`, `t12 manifest`. The runner does the same with omp workers (not driven here).
- Tool schemas: `t12 tool-schema --role R`.

## Driving it with t12v.sh and scratch-repo.sh

Preconditions: baseline from `README.md` in this directory. The scratch task (`scripts/scratch-repo.sh`) has two criteria (`greet prints v2`, `greet no longer prints v1`), `refactor_skip_max_lines: 0` (so refactor is not skipped), one `static` check `unit` (`["true"]`), a committed `.claude/skills/verify/SKILL.md`, and a profile with a `unit` tier only (so `verification` skips the e2e tier and moves to `verifier`).

- All of `TL-analyzer`..`TL-final-qc` (happy path plus the no-op green negative control): `$V/drive-lane.sh`. Expect final line `lane: ALL PASS (evidence: ...)`, `phase is local-verified`, and `t12 board` row `toy-1  local-verified  <12-hex>  ...  human: merge`.
- `TL-analyzer` refusal: after `prepare`, `act --role analyzer` with a list whose `criteria` is `[0]` only. Expect exit 1, `refusing analyzer: acceptance criteria [1] are covered by no item`, and `"phase": "ready"` still.
- `TL-red` refusal: with an accepted list, write `tests/unit/t.sh` into `$T12V_HOME/worktrees/toy-1` that asserts the *current* behavior (`[ "$(greet)" = v1 ] && exit 0` ...), then `act --role red` with `red_test_ready` (`item_id` `T1`, `test_file` `tests/unit/t.sh`, `test_name` `t.sh`, `last_assertion_line` `3`). Expect exit 1 and `refusing red: tautology: the new test passes`; phase stays `tdd`, the test file is left uncommitted in the worktree (`git -C "$WT" status --short` shows `?? tests/`).
- `TL-green` refusal: covered inside `drive-lane.sh` (a no-op patch): `error: refusing green: tests failed on the green commit`, exit 1, then the real fix is accepted (`green accepted: commit <12-hex>`).
- `TL-roles`: `act --role green` with a `red_test_ready` file. Expect exit 1, `tool 'red_test_ready' is not allowed for a green role; it may call ['escalate', 'green_ready']`.
- Observable end state: `t12 status` has `"phase": "local-verified"`, a `candidate` commit equal to `git -C "$T12V_REPO" rev-parse task/toy-1`, `git show task/toy-1:app.sh` is `greet() { echo v2; }` while `git show main:app.sh` is still v1, and `evidence/toy-1/` holds `tdd-001-red.txt`, `tdd-002-green-tests.txt`, `tdd-003-green-tests.txt`, `tdd-004-final-tests.txt`, `static-unit-output.txt`, `review-reviewer-bugs-1.md`, `review-reviewer-quality-1.md`, and `manifest.txt`.

## Gotchas

- Edit the test file in the worktree **before** `act --role red`; the core commits it. The test must print a line matching the profile's `assertion_pattern` (`FAIL`) and the `last_assertion_line` must be the line that prints it (line 3 in the toy).
- A green/refactor patch is the real `git diff --cached --binary HEAD` made in the worktree, after which you `git reset -q --hard HEAD; git clean -qfd` so the worktree is clean (what `drive-lane.sh` does; a hand-typed patch was not tried).
- A session serves one role: `act --role analyzer --session red-session` after red used that session is refused (`session 'red-session' is already bound to the red role; a separate worker session is required for analyzer`). The drive uses `<role>-session`. Calling a step out of order is refused too (`this call needs tdd step green; the run is in phase 'tdd', step 'red'`).
- After `no_cheat_left` (role `red`) the next command is `t12 tdd-step`, then `t12 qc` for `static` and `verification`, then `t12 act --role verifier` (`verification_done`), then `t12 review` for both `reviewer-bugs` and `reviewer-quality`, then `t12 check`. `t12 qc` takes no role.
- The toy has no e2e tier: `verification: skipped on <12-hex> — the profile has no e2e tier; the verifier next` is the expected output, not a failure.
- Parallel lanes need an analyzer list with two or more units each owning separate files; not seeded. Report it as skipped, not verified.
- Under ADR 0002 there is only `unit` and optional `e2e` (no integration tier). The shell toy runs its unit tier in milliseconds, so a slow-tier refusal means the machine is loaded or the tier command is wrong.
