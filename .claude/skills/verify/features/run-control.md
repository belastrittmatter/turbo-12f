# Run control and reports

A human can pause a run, have a worker (or the human) escalate a question that blocks the run until answered, resume it, stop it for good, or supersede a stopped run with a fresh one. `board`, `report`, `retro` and `calibrate` show every run's state and budgets. These are the "bounded autonomy" controls: a run waiting for a human says exactly what it waits for.

## Sub-features

- `RC-pause`: `t12 pause --reason` moves the run to `paused`; `board` says `human: resume (was <phase>)`.
- `RC-escalate`: `t12 escalate --question` pauses with an open question; `resume` without `--answer` is refused.
- `RC-resume`: `resume --answer TEXT` records the reply and returns to the previous phase.
- `RC-stop`: `t12 stop --reason` is terminal; plain `prepare` is refused, `prepare --supersede` starts fresh.
- `RC-board`: `t12 board [--json]` one row per run.
- `RC-reports`: `t12 report`, `t12 retro` summarize runs; `t12 calibrate` is a dry run and refuses with fewer than 3 completed runs.

## How to get to it (user POV)

- `t12 pause|resume|stop|escalate`, `t12 board`, `t12 report`, `t12 retro`, `t12 calibrate [--apply]` (`docs-site/content/docs/reference/cli.mdx`).
- `t12 board` shows each run's status; `t12 resume --answer` answers a paused run.

## Driving it with t12v.sh and scratch-repo.sh

Preconditions: baseline from `README.md` in this directory; a fresh scratch workspace for the control cases (`eval "$($V/scratch-repo.sh ctl)"`, then `prepare`). Use `H="--home $T12V_HOME --task-id toy-1"`.

- `RC-pause`: `$V/t12v.sh t12 pause $H --reason "verify: operator hold"` → `paused: task=toy-1 (was ready) — verify: operator hold`; `t12 board --home "$T12V_HOME"` row `toy-1  paused ... human: resume (was ready)`. `t12 resume $H` → `resumed: task=toy-1 phase=ready`.
- `RC-escalate` + `RC-resume`: `t12 escalate $H --question "Which greeting wording?"` → `escalated to human (run paused): Which greeting wording?`; board `NEXT` is `human: answer 'Which greeting wording?'`. `t12 resume $H` → exit 1, `run is waiting on a human answer to: 'Which greeting wording?'; resume with --answer`. `t12 resume $H --answer "Use v2"` → exit 0 `resumed: task=toy-1 phase=ready`.
- `RC-stop`: `t12 stop $H --reason "verify: done"` → `stopped: task=toy-1 — verify: done`; board `NEXT` `stopped: verify: done`. `t12 prepare --home "$T12V_HOME" --task "$T12V_TASK"` → exit 1 `run already exists for task "toy-1"; refusing to overwrite — stop it, then re-run prepare with --supersede`. With `--supersede` → exit 0 `ready: task=toy-1 ...` and `t12 verify $H` all `PASS` (`manifest (not issued yet)`).
- `RC-board`: `t12 board --home "$T12V_HOME" --json` is an array of objects with `task_id`, `phase`, `next`, `candidate`, `busy`, `unit`.
- `RC-reports`: with `lane` finished: `t12 report --home "$T12V_ROOT/work/lane/state"` prints `runs: 1 total (1 verified, ...)`, a per-run budget line and `calibration: not enough data (1 completed runs, need at least 3)`; `t12 retro --home ...` ends `retro changes nothing; ...`; `t12 calibrate --home ...` exits 1 `not enough data: 1 completed runs, need at least 3` and `ls "$T12V_ROOT/work/lane/state"` shows no `limits.json`; `--apply` gives the same refusal and still no `limits.json`.

## Gotchas

- `calibrate` needs 3 completed runs in one state home. With the single-task scratch workspace the dry-run-versus-`--apply` difference (`dry run: re-run with --apply to write limits.json`) cannot be observed here; it is covered by `go -C factory test ./tests/e2e/reports/...`. Do not report it verified from this skill.
- The paused/stopped runs of a scratch workspace show `TIME 599s OPS 50 REPAIRS 2` in `board` while paused: that is budget left, not spent.
- Time a run spends `paused` does not count against its time budget.
- `resume` re-validates from disk; if the worktree moved since the pause it can refuse. Not tried here.
- `stop` is terminal: use a throwaway workspace, never the shared `lane` run.
