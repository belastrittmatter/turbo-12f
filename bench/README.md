# t12 bench

Runs the t12 core (Context creator, orchestrator, roles) on end-to-end tasks from request intake to merged lanes, grades the built app with hidden functional checks outside the product repository, and reports each run to a local FactoryBench.
Nothing can push because `t12 confirm` omits `--github`, so the release pull request body is only stored.

## Data directory

The scripts, checks, fixtures, and tasks live here in `factory/bench/`. Everything a run writes or needs that is not code lives in the data directory `T12_BENCH_HOME` (default `~/projects/t12-bench`), never in this repository:

| Path | What |
|---|---|
| `fb/` | FactoryBench binary (`fb/factorybench`), its `fb.db`, and arm tokens (`fb/tokens/<arm>`) |
| `fb.sh` | Starts FactoryBench: intake on `127.0.0.1:18180`, dashboard on `127.0.0.1:18201` |
| `bin/` | Put first on `PATH` (holds `factorybench` and built `t12-bench`) |
| `claude-config/` | Claude Code login used by the `claude` harness |
| `login.sh` | Copies the default `omp` profile login into `t12-worker` |
| `factories/<sha>/` | One detached worktree of this repository per factory commit, built once |
| `homes/` | One state home per run |
| `baselines/` | `baseline.sh` summaries |

## Run

```sh
"${T12_BENCH_HOME:-$HOME/projects/t12-bench}/fb.sh" &  # FactoryBench: intake :18180, dashboard http://127.0.0.1:18201
cd factory/bench
./bench.sh tasks/plant-sitting.json                  # one run with omp
./bench.sh tasks/plant-sitting.json claude           # the same task with Claude Code
./bench.sh tasks/brownfield-notes-search.json omp    # adopted brownfield repo task
./bench.sh tasks/multi-issue-reversal.json omp       # multi-issue + mid-interview reversal task
./baseline.sh                                        # default REPEATS=3 across tasks
REPEATS=1 TASKS="tasks/plant-sitting.json" ./baseline.sh
HARNESSES="omp claude" REPEATS=3 ./baseline.sh
```

`bench.sh TASK.json [omp|claude] [ARM]` executes per run:

1. **Pre-flight checks.** Validates required task fields (`id`, `sentence`, `type`, `acceptor`, `check`, and `issue` or `issues[]`) and verifies the `check` script (plus optional `fixture_setup` and `issues_file`) exists and is executable before starting any model session.
2. **Build resolution.** Builds `t12` from `FACTORY_REF` (default `origin/main`) into `$T12_BENCH_HOME/factories/<sha>/` unless `T12_BIN` is set (usable with both `omp` and `claude`). Builds `t12-bench` from `factory/` (or uses `T12_BENCH_HELPER`).
3. **Brownfield setup (when `fixture_setup` is set).** Populates `$home/product` with `main` holding existing code (no `.t12/`) and `staging` holding `.t12/product.json` and `.t12/preferences.json`, records `pre_main_sha`, and passes `--product-dir "$product"` to `t12 ask`.
4. **Interview and build.** Runs `t12 ask` (passing `--issues-file` and `--issue` when configured), consumes all scripted `interview_steps` (`add_issue`, `remove_issue`, `set_issues`, `answer`) before calling `t12 confirm` on `^ready:`, and drives `t12 run` until done.
5. **Hidden functional grading.** After `t12 run` exits 0 and the event log confirms all lanes merged with zero paused or blocked lanes, runs `t12-bench grade` outside the product repo inside the configured container image via `served.App` against an isolated detached checkout of `staging` (verifying `refs/heads/main` did not move for brownfield runs). A failing hidden check sets `result=fail`, prints the failing assertion, and sends `status: "failed"` to FactoryBench.
6. **Token counting and reporting.** Sums `input + output + cache_read + cache_write` across `session` events via `t12-bench tokens` (without double-counting `reasoning`), prints `bench: pass|fail ... tokens=$tokens ...`, and emits `attempt.finished` to FactoryBench.

`MAX_WALL_S` (default 7200) is a hard wall-clock cap; it, Ctrl-C, TERM, and HUP stop `t12`, its process groups, and `t12.lane=<request>` cages, marking the run failed.

To test the scripts offline without a model, run `./selftest.sh`, which builds `t12-bench`, copies the scripts into a temp directory, and exercises every control-flow path with stubs without touching `T12_BENCH_HOME`.

## Multi-repeat summaries and arms

FactoryBench merges every run of one factory on one issue into one unit, so each arm and each repeat round uses its own `ARM` (default `t12-<harness>`; `baseline.sh` uses `t12-<harness>-r<k>`). `baseline.sh` defaults to `REPEATS=3` (`REPEATS=1` remains supported for smoke runs) and appends `t12-bench summarize` (`pass@1`, `pass@k`, `pass^k`, and median plus IQR for duration and tokens) alongside `factorybench report factories --by config`.

## Tasks

| Task | Source | Flow | Hidden check |
|---|---|---|---|
| `plant-sitting` | `t12-bench/bench#1` | Greenfield `web-blog` Contact page | Playwright DOM check (`Gartenweg 5, 10115 Berlin`, `mailto:mara@example.com`) |
| `bike-hours` | `t12-bench/bench#2` | Greenfield `web-blog` Opening hours page | Playwright DOM check (weekday table, `Hauptstrasse 1, 10115 Berlin`) |
| `brownfield-notes-search` | `t12-bench/bench#3` | Brownfield Node.js `notes-vault` repo | HTTP/HTML regression check + `?q=` and `?tag=` filtering |
| `brownfield-tasks-status` | `t12-bench/bench#4` | Brownfield Node.js `tasks-board` repo | HTTP/HTML regression check + `PATCH`, `?status=`, `/api/summary` |
| `multi-issue-reversal` | `fixtures/multi-issue-issues.json` | Multi-issue `add`/`remove`/`set` + reversal | Playwright DOM check for retained `#10`/`#13` and absence of dropped `#11`/`#12` |

Hidden check scripts in `checks/` always live outside product git repositories and worker worktrees so workers cannot read or weaken them.

## Maintenance

- Old builds: `$T12_BENCH_HOME/factories/<sha>/` are git worktrees of this repository; remove them with `git worktree remove "$T12_BENCH_HOME/factories/<sha>"`.
- `omp` workers fail with "No API key found": run `omp`, then `/login`, then `$T12_BENCH_HOME/login.sh`.
- Run `./selftest.sh` after any change to `bench.sh`, `baseline.sh`, `checks/`, or `fixtures/`.
