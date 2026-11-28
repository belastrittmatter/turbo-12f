# Prepare and the project profile

An operator binds a product repo to a state home (`t12 init`) and admits a task file (`t12 prepare`). `prepare` reads the profile from `.t12/project.json` on the trunk branch, validates the task, creates the branch `task/<id>` and a worktree in the state home, and records the run in phase `ready`. A bad profile or task is refused with a message and leaves no run behind.

## Sub-features

- `PP-init`: `t12 init --repo --home` creates the state home layout.
- `PP-prepare`: a valid task becomes a run in phase `ready` with branch and worktree.
- `PP-unknown-key`: a profile with an unknown key is refused.
- `PP-old-version`: a profile with `"version": 2` is refused with the migration hint.
- `PP-task-loosens`: a task file that sets a profile-only key (`intake`) is refused.
- `PP-no-overwrite`: preparing the same task id again is refused until stopped and `--supersede`d (see `run-control.md`).

## How to get to it (user POV)

- `t12 init --repo /path/to/product --home /path/to/state-home`, then `t12 prepare --home ... --task task.json` (`README.md` v1 quick start).
- Profile and task keys: `docs-site/content/docs/reference/configuration.mdx` and `examples/task.json`.

## Driving it with t12v.sh and scratch-repo.sh

Preconditions: baseline from `README.md` in this directory; each case below uses its own scratch name.

- `PP-init` + `PP-prepare`: `eval "$($V/scratch-repo.sh pp)"` (this runs `t12 init`: stderr `init: repo=... trunk=main home=...`). Then `$V/t12v.sh t12 prepare --home "$T12V_HOME" --task "$T12V_TASK"`. Expect exit 0 and `ready: task=toy-1 worktree=<home>/worktrees/toy-1 branch=task/toy-1`. Observe: `t12 status --home "$T12V_HOME" --task-id toy-1` shows `"phase": "ready"`; `git -C "$T12V_REPO" branch --list 'task/*'` lists `task/toy-1`; `$T12V_HOME/worktrees/toy-1/app.sh` exists; `$T12V_HOME/runs/toy-1.json` and `toy-1.events.jsonl` exist (first event type `prepared`).
- `PP-unknown-key`: `eval "$($V/scratch-repo.sh ppk --profile-extra '"bogus_key": 1,')"` then `prepare`. Expect exit 1 and `error: .t12/project.json: unknown keys [bogus_key]`. Observe nothing left: `ls $T12V_HOME/worktrees` empty, `git -C "$T12V_REPO" branch --list 'task/*'` empty, `git -C "$T12V_REPO" worktree list` shows only the repo itself, and there is no `runs/toy-1.json` (an empty `runs/toy-1.lock` is expected).
- `PP-old-version`: `eval "$($V/scratch-repo.sh ppv)"`; `sed -i 's/"version": 3/"version": 2/' "$T12V_REPO/.t12/project.json"`; `git -C "$T12V_REPO" commit -qam v2` (the profile is only read from a commit on `main`; an uncommitted edit is ignored); `prepare`. Expect exit 1 and `version 2 is no longer read; set "version" to 3`.
- `PP-task-loosens`: on a scratch repo, `sed -i 's/"op_limit": 50,/"op_limit": 50, "intake": {"adapter":"x"},/' "$T12V_TASK"`; `prepare`. Expect exit 1 and `error: intake belongs in .t12/project.json, not in a task file`.
- `PP-no-overwrite`: after a successful `prepare`, run it again. Expect exit 1 and `run already exists for task "toy-1"; refusing to overwrite — stop it, then re-run prepare with --supersede`.

## Gotchas

- The profile is read from the trunk commit, not the worktree or the working tree of `$T12V_REPO`: edit **and commit** on `main`, or the change is silently not seen.
- `prepare` measures the toy's unit tier against the 10 s limit; a loaded machine can refuse (`CONTRIBUTING.md`). The shell toy takes milliseconds, so a refusal here means the machine is badly loaded or the tier command is wrong.
- A refused prepare still creates an empty `runs/<id>.lock`; that is not a leftover run.
- `scratch-repo.sh` fixes task id `toy-1`; a second task in the same home needs a second scratch workspace (own home) or hand-made task file with another `id`.
- Sandbox adapter is auto-detected (`landlock` on this host); a task asking for `"sandbox_adapter": "docker"` is refused unless Docker and the image are present. That path is not driven.
