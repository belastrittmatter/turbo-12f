# turbo-12f verification map

This directory is the maintained source for verifying the user-facing behavior of turbo-12f's offline core (`t12`). Read this index before driving, then use the matching feature file as the recipe. `SKILL.md` (one level up) covers launch, doctor, evidence and cleanup.

## Baseline preconditions

- `eval "$(factory/.claude/skills/verify/scripts/launch.sh)"` has run; `T12V_ROOT` and `T12V_EVIDENCE` are set (or prefixed on each command).
- `scripts/doctor.sh` printed `doctor: OK` for this root.
- Every command goes through `scripts/t12v.sh` (isolated HOME, git config, timed lock, no tokens; logs `transcript.log`). `V` below means `factory/.claude/skills/verify/scripts`.
- Each recipe starts from its own scratch workspace: `eval "$($V/scratch-repo.sh <name>)"` exports `T12V_REPO`, `T12V_HOME`, `T12V_TASK`, `T12V_TASK_ID` (`toy-1`). Names are single-use per root. Recipes that need a finished run reuse `lane`: `source "$T12V_ROOT/work/lane/env.sh"` after `scripts/drive-lane.sh`.
- Never drive a root, repo or state home this verification run did not create.

## Driving conventions

- Treat every command literally: `t12 <verb> --home "$T12V_HOME" --task-id "$T12V_TASK_ID" ...`. `--home` is the state home, never the product repo.
- Exit codes: 0 ok, 1 refused or failed, 2 usage. A refusal is a correct outcome for a negative recipe; assert the exit code **and** the message fragment given.
- Workers are played by hand: a tool call is `{"tool": "<name>", "args": {...}}` in a file passed to `t12 act --role R --session R-session --input FILE`; green and refactor also pass `--patch FILE` (a real `git diff --cached --binary HEAD` of the worktree, then `git reset --hard; git clean -fd`). `scripts/drive-lane.sh` has working examples of every call.
- The product worktree is `$T12V_HOME/worktrees/$T12V_TASK_ID`, branch `task/$T12V_TASK_ID`, in `$T12V_REPO`. The profile is read from `main` of the product repo only.
- Read state with `t12 status` (JSON), `t12 board [--json]`, `t12 verify`; read evidence from `$T12V_HOME/evidence/<id>/`.
- Do not remove proof artifacts during cleanup: copy them to `$T12V_EVIDENCE/<feature-id>/` first.

## Proof and skip reporting

- CLI proof = the command, stdout, stderr and exit code (all in `transcript.log`) plus a read-only second view of the stored state (`t12 status`, `t12 verify`, `git branch`, evidence file hashes).
- A refusal proof also lists what it left behind (worktrees, branches, run record) and what it recorded (event log, evidence).
- Record the feature ID and the command used with every artifact (`$T12V_EVIDENCE/<feature-id>/`).
- Report an unreachable path with the attempted command and the unmet precondition. Do not report a skipped entry point as verified through another path.
- `local-verified` is not acceptance; report it as "locally verified".

## Not drivable by this skill (report as skipped, never as verified)

| Surface | Why | What covers it instead |
|---|---|---|
| `t12-runner` with omp workers | needs omp and a model login | `go -C factory test ./tests/e2e/...` (fake omp); `adapters/README.md` for runner usage |
| `t12-ui`, `t12-cc` | HTTP server / model sessions | `tests/unit/ui`, `tests/unit/contextcreator`, `docs/hosting.md` |
| `t12-adapter github/gitlab/bitbucket/asana` and `*-issues` intake | network and tokens | `tests/e2e/delivery` (fake forge); only the offline `t12 deliver` is driven here |
| `t12-queue`, `t12-job` | spawn runners | `tests/e2e` queue/job tests |
| `t12-wizard` | interactive, clones repos, calls the network | `tests/e2e/wizard` |
| `t12-cage`, `t12-container`, docker sandbox | needs Docker / cage fixtures | `tests/e2e/system/cage*_test.go`, `cage_container_test.go` |
| `t12-mutate` | mutates this module's own tests, minutes of CPU | `go -C factory run ./cmd/t12-mutate ...` (`CONTRIBUTING.md`) |
| parallel lanes (`--unit`) | needs a multi-unit analyzer list; not seeded | `tests/e2e/lanes` |

## Features

- [Prepare and the project profile](./prepare-and-profile.md) covers `t12 init`, `t12 prepare`, the `.t12/project.json` v3 profile and the refusals that leave nothing behind.
- [The TDD lane](./tdd-lane.md) covers analyzer, red, green, refactor, `tdd-step`, `qc` (static, verification, verifier), `review` (`reviewer-bugs`, `reviewer-quality`), and `check` up to `local-verified`.
- [Evidence audit](./evidence-audit.md) covers `t12 verify`, `manifest`, `probe` and tamper detection.
- [Run control and reports](./run-control.md) covers `pause`, `escalate`, `resume --answer`, `stop`, `--supersede`, `board`, `report`, `retro`, `calibrate`.
- [Delivery record](./delivery-record.md) covers `t12 deliver` with a hand-written adapter report: pinning, the uncertain block and `--resolves`.
