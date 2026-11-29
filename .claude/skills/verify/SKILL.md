---
name: verify
description: "Drive and prove turbo-12f (the `factory/` Go module: the offline `t12` CLI and its t12-* helpers) the way an operator does, in a disposable git repo and state home. Use after changing anything under factory/ (internal/cli, internal/model, internal/tdd, internal/evidence, delivery, profile) or when asked to verify, smoke-test or demo `t12 prepare`, the TDD lane, `t12 verify`, pause/resume/stop or `t12 deliver`. Never touches the user's real state home, network, forge, Asana or a model."
---

# Verify turbo-12f (`factory/`)

Surface: a **CLI**. `t12 <verb>` links no `net/http`: its v1 verbs driven by this skill are deterministic local steps on the state home (no network, no model, no credential), while v2 verbs invoke local harnesses and subprocess adapters. `t12-ui`, `t12-runner`, `t12-adapter`, `t12-queue`, `t12-job`, `t12-cc`, `t12-wizard`, `t12-cage`, `t12-container`, and `t12-mutate` are separate programs, built from `cmd/`. There is no server for this skill: *launch* is a build, *drive* is a sequence of commands against a scratch project repo (a real git repo) and a scratch **state home** (`--home`, where runs, evidence and worktrees live). The workers are played by hand: a tool call is a JSON file given to `t12 act`, a green patch is a real `git diff`. That is the same method the repo's own e2e tests use (`tests/e2e/core`, `tests/support/toyrepo`), so what you prove here is what a runner with omp workers would hit.

Read `features/README.md` first. It lists what can be driven, what cannot (and why), and one recipe file per feature. Linux only (Landlock sandbox).

All paths below are relative to the repo root `ConvoRelay/`. `V=factory/.claude/skills/verify/scripts`.

## Launch

```sh
eval "$($V/launch.sh)"        # builds, then exports T12V_ROOT and T12V_EVIDENCE
```

- Builds `go -C factory build -buildvcs=false -o $T12V_ROOT/bin/ ./cmd/...` (about 30 s cold, seconds warm; the module is stdlib-only with zero external dependencies, so no network is needed). `-buildvcs=false` is needed because `.git` is above the module.
- Creates `T12V_ROOT=/tmp/t12-verify-XXXXXX` (binaries, `home/`, `work/`, timed lock) and `T12V_EVIDENCE=/tmp/t12-verify-evidence/<root name>` (outside the root, survives cleanup).
- Ready = stderr says `t12v: ready` and `t12` with no arguments prints `usage: t12 {act,board,...} ...` with exit 2. All stdout is `export` lines, so `eval` is safe.
- If your shell does not keep variables between tool calls, copy the two `export` lines and prefix every later command: `T12V_ROOT=/tmp/t12-verify-abc123 $V/doctor.sh`.
- One launch per verification run. Never reuse a root you did not create; every script refuses a directory without the `.t12-verify-root` marker.
- Empty data dir is the normal starting state: `scratch-repo.sh` creates the repo and runs `t12 init` itself. There are no migrations or seed data.

## Doctor

```sh
$V/doctor.sh          # read-only; exit 0 = worth driving
```

Checks every `cmd/*` program is built and runs, the binaries match the checkout (HEAD plus a hash of modified and untracked `factory/` files: edit code after launching and it says **relaunch**), `git`/`go`/`sh` exist, Landlock is an active LSM, the evidence dir is outside the root, HOME for t12 is the scratch one, and reports forge tokens in your shell (the wrapper strips them anyway). Run it first, and again whenever a result looks odd, before blaming the code.

## Drive

One command proves the core lane end to end:

```sh
$V/drive-lane.sh      # about 4 s; exit 0 = every assertion held
```

It makes the scratch repo `lane` (`$V/scratch-repo.sh lane`), then drives `toy-1` through `prepare` → analyzer → red → (refused no-op green) → green → refactor → `no_cheat_left` → `tdd-step` → `qc` (static, verification) → `verification_done` (the verifier, by hand) → `review` → `check` → `manifest` → `verify` → `probe`, and finally corrupts one evidence file to prove `t12 verify` fails, then restores it. It prints `PASS`/`FAIL <assertion>` per step.

For anything else, use the wrappers and the recipes in `features/`:

```sh
eval "$($V/scratch-repo.sh <name>)"     # new project repo + state home + task file; exports T12V_REPO T12V_HOME T12V_TASK T12V_TASK_ID
                                        # (also saved in $T12V_ROOT/work/<name>/env.sh). Optional: --profile-extra '"key": value,'
$V/t12v.sh t12 prepare --home "$T12V_HOME" --task "$T12V_TASK"
$V/t12v.sh t12 status  --home "$T12V_HOME" --task-id "$T12V_TASK_ID"
```

Stable handles: command names and exit codes (0 ok, 1 refused or failed, 2 usage), the one-line stdout of each command (`ready: task=...`, `red verified for T1`, `local-verified: task=...`), `t12 status` JSON (`phase`, `candidate`, `tdd.*`), `t12 board --json`, the run record `$T12V_HOME/runs/<id>.json`, the event log `$T12V_HOME/runs/<id>.events.jsonl`, and files in `$T12V_HOME/evidence/<id>/`. Always go through `t12v.sh`: it isolates the environment and logs the proof. Phases in order: `ready` → `tdd` → `qc` (steps `static`, `verification`, `verifier`, `review`, `passed`) → `local-verified` (or `paused`, `stopped`).

## Evidence

Everything lands in `$T12V_EVIDENCE` (printed by launch):

- `transcript.log`: every command through `t12v.sh` with stdout (`  |`), stderr (`  !`) and `exit=`.
- `lane/summary.txt`: PASS/FAIL per assertion, plus the sandbox adapter the run recorded.
- `lane/`: `toy-1.json` (run record), `toy-1.events.jsonl` (hash chain), `evidence-files/` (the stored test outputs, patches, review, manifest), `verify.txt`, `verify-tampered.txt`, `probe.txt`, `status.json`, `board.txt`, `analyzer-context.txt`.
- For other recipes: copy what proves the feature (`cp -r "$T12V_HOME/evidence/$T12V_TASK_ID" "$T12V_EVIDENCE/<feature>/"`, plus `runs/*.json`) **before** cleanup.

Proof standards for this repo:

- Exercise the real command path (`t12 act` with a tool-call JSON file, a real `git diff` as patch). Never edit `runs/*.json` or the event log to set state, except in a recipe that says it is a tamper control and restores the file.
- Capture the action and the resulting state: the command's output **and** `t12 status`/`t12 verify` plus the side effect (`git -C "$T12V_REPO" branch --list 'task/*'`, `git show task/toy-1:app.sh`, files in `evidence/`). A refusal must be checked for what it left behind (no worktree, no branch, no run record) and for what it recorded.
- A success claim needs a negative control when one exists (the lane proves a no-op green is refused and a tampered evidence file fails `verify`).
- Dry-runs: observe, do not trust the name. `t12 calibrate` without `--apply` is documented as a dry run; check `ls $T12V_HOME | grep limits` before and after. `t12 verify`, `status`, `board`, `report`, `retro`, `probe` are read-only on run state; check by hashing `runs/` before and after if a change touches them.
- `local-verified` is **not** acceptance. Say "locally verified", never "merged" or "approved".
- Mocks: none here. The only boundaries replaced are the model/omp (you play the worker) and the forge (you write the adapter's report by hand). Say so in the report.

## Cleanup

```sh
T12V_ROOT=<root> $V/cleanup.sh        # or just $V/cleanup.sh when the variable is exported
```

Stops only processes whose cwd or command line is inside `$T12V_ROOT` (never by name), then removes the root (scratch repos, state homes, worktrees, HOME, binaries). It keeps `$T12V_EVIDENCE` and lists it. Run it after a failed iteration too. Afterwards confirm `ls "$T12V_EVIDENCE"` still shows the proof, `ls /tmp | grep t12-verify-` shows only evidence dirs you want, and `git status --short` shows no change you did not make (the toy repos are never inside this checkout).

## Helpers

All in `factory/.claude/skills/verify/scripts/`, all executable:

| Script | Invocation | What it does |
|---|---|---|
| `launch.sh` | `eval "$($V/launch.sh)"` | build binaries into a fresh root, print exports |
| `doctor.sh` | `$V/doctor.sh` | read-only health check, exit 1 if not drivable |
| `t12v.sh` | `$V/t12v.sh t12 <verb> ...` (or `git ...`) | isolated env (HOME, git config, timed lock, tokens stripped) + transcript |
| `scratch-repo.sh` | `eval "$($V/scratch-repo.sh <name> [--profile-extra '"k": v,'])"` | shell-toy project repo on `main` with `.t12/project.json` v3, task file, `t12 init` |
| `drive-lane.sh` | `$V/drive-lane.sh` | the full lane proof described above; leaves `work/lane` at `local-verified` |
| `cleanup.sh` | `$V/cleanup.sh` | remove the root, keep the evidence |
| `common.sh` | sourced only | root/marker checks |

## Isolation and limits

- Two runs side by side are fine: each has its own root, home, lock and repo. The machine-wide timed-run lock is replaced by `$T12V_ROOT/timed.lock` (`T12_TIMED_LOCK`), so a real factory on this machine is neither blocked nor measured. Do not point `--home` at a real state home or `--repo` at a real project.
- Never run `t12-adapter github|gitlab|bitbucket|asana|*-issues`, `t12-runner` with a `delivery` profile, or `t12-wizard` here: they reach the network or omp. Delivery is verified through the offline `t12 deliver` with a hand-written report (`features/delivery-record.md`).
- The toy project is a few shell files, not Go, so a tier costs milliseconds. The Go-toolchain path (`go test` unit tier, `T12_TOOLCHAIN_DIRS`) is covered by `go -C factory test -p 2 ./tests/e2e/...`, not by this skill. The sandbox adapter is whatever the host gives (`landlock` here; `docker` and `none` paths are not driven).
- Stand-ins: the worker (you play omp by hand) and the forge (a hand-written report). Everything else, including git, the Landlock sandbox and the timed runner, is real. Setup the stand-in did that a live operator run will not: `GIT_CONFIG_GLOBAL=/dev/null` and a throwaway HOME (a real run uses your git identity and HOME), a private timed-run lock, and a shell toy instead of a Go project. Those stay unverified for a real project repo.
