---
name: run-event-chain
description: Use when a change touches how t12 writes a run's hash-chained event log (runs/<id>.events.jsonl), the run record (runs/<id>.json) or a lane record while several commands run at once - model/model.go AppendEventTo, VerifyChain and the run, lane and integration locks, cli/lanehost.go saveWith (lane and integrating branches, runMoved, model.ApplyChanges), parallel TDD lanes, integrate, pause, stop, probe, or the superseded-run rejection in act. It model-checks every interleaving of those writers with TLA+ (TLC) and stress-tests the real code. Not for QC, evidence-hash or queue changes.
---

# run-event-chain: concurrent writers of one run

## What this verifies

**Property.** However lane commands, an integration, a pause or stop, a probe and a `t12 verify` interleave on one run, the event log stays one unbroken hash chain, `t12 verify` finds the run record equal to what the last event recorded, no lane's update is lost from the run record's lane table, and a run that was paused or stopped is not put back by an unrelated save.

**Harm if it breaks.** `t12 verify` and `t12 check` refuse to certify a run (`local-verified` is unreachable), or worse, a lane's merge or a halt silently disappears from the record, after the agents have already spent the budget. The tests run one command at a time and almost never reach the interleaving.

Why this target: parallel TDD lanes moved the run lock off the whole command and onto a short write, so every lane step, the integrator and the serial commands now race for a single chain. That is the only place the factory's "append-only, hash-chained, verifiable" promise depends on lock timing rather than on a hash.

## Run it

```
factory/.claude/skills/run-event-chain/check.sh           # model + real code, ~105 s
factory/.claude/skills/run-event-chain/check.sh model     # TLC only, ~60 s
factory/.claude/skills/run-event-chain/check.sh real      # real-code stress test, ~30 s
factory/.claude/skills/run-event-chain/check.sh trace mutant-lane-no-phase-recheck   # one counterexample, one action per line
```

Needs `java` (11+), `go`, `curl`, `git`. The first run downloads `tla2tools.jar` v1.8.0 into `${XDG_CACHE_HOME:-~/.cache}/t12-formal/` (not the repo), checks its SHA-256 against the value pinned in `bootstrap.sh`, and refuses a jar that does not match. `TLA_TOOLS_JAR=/path/to/tla2tools.jar` uses a jar you already have, still checked against the pin. `RUN_EVENT_CHAIN_ROUNDS=200` raises the number of real-code rounds (default 30; each round is a fresh run).

Exit status: `0` every result is the expected one (open findings count as expected); `1` a property that must hold failed; `2` tooling could not run; `3` a result differs from the recorded expectation (a mutant passed, or a finding stopped reproducing).

A good run prints `ok` for `core`, `core-wide`, `core-repeat`, the `fixed-*` and `mutant-*` lines, `known` for the one open finding below (F3), and `RESULT: every check is as expected.`

## Does my change touch the verified code?

Yes if it changes any file or function in the coverage table, or adds a new writer of `runs/<id>.json`, `runs/<id>/lanes/*.json` or an events log. The script's first lines compare the covered files with the sync commit and print `DRIFT:` with the changed files. A `DRIFT` plus a pass means "the model passes, nobody has checked it still describes the code": read the diff against the model-to-code map below before trusting it.

## Coverage record

Sync commit: `eb11ffc610ee7333853b0465b0a8145b5ea78fd6` (working tree of the covered files was identical to this commit when the model was verified and run).

Move the sync commit forward only after you have confirmed, for each row below, that the model still describes the code at the new commit (and `check.sh` is green or fails only on the findings). Then update the commit in this line and in nothing else; `check.sh` reads it from here.

| Model element (`model/RunChain.tla`) | Real code it mirrors | What one model step is |
|---|---|---|
| `AppendRead`, `AppendWrite` | `internal/model/model.go: AppendEventTo` | read the whole log (a torn trailing line is dropped, which the model has no crash step for) and take the last `hash` as `prev`; then one `O_APPEND` line with `seq = len+1`, `prev`, `state_sha` of the in-memory record |
| `ChainOK`, `Verify`, `ChainIntact`, `VerifyClean` | `model.go: VerifyChain`, `internal/cli/verify.go: cmdVerify` | under the run lock: `seq`, `task_id`, `prev`, `hash` per event and `state_sha` of the last event against the stored record |
| `runLock`, `LLock`, `LLockTimeout`, `ILock`, `ILockTimeout`, `XStart` | `model.go: WithRunLock`, `withFlock`; wrapped by `cli/cli.go: withRunActivity` / `withHomeActivity` (`active.lock` `LOCK_SH`, commit `3f905437`) | `flock` acquired, or given up after 2 s (`run ... is busy`) with nothing written |
| `laneLock`, `LStart` | `internal/model/lanes.go: WithLaneLock`; wrapped by `cli/cli.go: withLaneActivity` (`active.lock` `LOCK_SH`); `cli/act.go` and `cli/pause.go` choose it for `--unit` | per-lane lock held for the whole lane command |
| `integLock`, `IStart`, `IInteg` | `lanes.go: WithIntegrationLock`; wrapped by `cli/cli.go: withHomeActivity` / `withLaneActivity`; `cli/lanes.go: integrateLane`; `cli/tdd_step.go: cmdTddStep` | the merging lane's lock, then the integration lock, held across the merge |
| `LRead`..`LSaveLane` (lane command) | `internal/cli/lanehost.go: stepHost.saveWith`, `h.lane != nil` branch and `runMoved`; callers `cli/lanes.go: cmdEscalateLane`, `escalateLane`, `cli/act.go: actCall.act` | early unlocked phase check; `WithRunLock`; `LoadRun`; `runMoved` (`LLoad`: refuses a run that is `paused`, `stopped` or `local-verified`, or has a new `run_id`); `SyncLaneRow`; `SaveRun`; `SaveLane`; `AppendEvent` |
| `ISnap`..`ISaveRun` (integrator) | `lanehost.go: saveWith`, `h.base != nil` branch, `integratingHost`, `runMoved`; `model/lanes.go: ApplyChanges`; `cli/lanes.go: integrateLane`; `cli/act.go: actCall.act`, `toIntegrationGreen` | unlocked `LoadRun` + merge work on a copy (`h.run`; `h.base` keeps the record as loaded); then lock, reload, `runMoved` with the start phase, `ApplyChanges(fresh, base, mine)` (only the keys the integrator changed are carried over; `OverlayOnlyChanged`), `SyncLaneRow`, `SaveLane`, `SaveRun`, `AppendEvent` |
| `XStart`, `XLoad`, `XSaveRun` (`H` pause/stop, `P` probe) | `cli/pause.go: runCommand`, `withRunHost`, `cmdPause`, `cmdStop`; `cli/probe.go: cmdProbe`; `saveWith` default branch | the run lock held for the whole command; load, edit, `SaveRun`, `AppendEvent` |
| `RStart`..`RDone` (rejecters, only when `Rej` is not empty) | `internal/model/supersede.go: RejectSuperseded` called from `cli/act.go: actCall.act` | read the archived log's tail, append one rejection line, no lock |
| each `run' =`, `laneFile' =` step | `internal/store/store.go: AtomicWrite` (temp file, `fsync`, `rename`); `store.go` also holds v2 JSONL helpers (`AppendJSONLine`, `ReadJSONLinesAs`, `LastLine`) unused by v1 `AppendEventTo` | one atomic file replacement |

Every `t12` command wraps its run, lane, or integration lock in the outer shared home activity lock (`cli/cli.go: withHomeActivity`, `withRunActivity`, `withLaneActivity`, acquiring `LOCK_SH` on `<home>/active.lock` from commit `3f905437`) so `t12-ui --drain` can detect active CLI commands via `TryExclusiveActivity` (`LOCK_EX`). Because CLI commands all take `LOCK_SH`, `active.lock` does not serialize concurrent commands against each other or alter any modeled interleaving of `runLock`, `laneLock`, or `integLock`.

`model.UpgradeRuns` (`internal/model/upgrade.go`, called by the startup migration `internal/migrate`) is one more writer of `runs/<id>.json` and the log: per live version 7 run it takes `WithRunLock`, loads, renames the `product*` keys, appends one `migrated` event, then `SaveRun` (the event first, so a kill leaves a record the next run upgrades to the digest the log already holds). It has the shape of `XStart..XSaveRun` and was read, not model-checked separately; the sync commit below predates it, so `check.sh` prints `DRIFT` for `model.go` until the model is re-confirmed. Every other caller of `model.AppendEvent` (`cli/prepare.go`, `cli/qc.go`, `cli/probe.go`) runs inside one `WithRunLock` (wrapped in `withRunActivity`) and has the shape of `XStart..XSaveRun`; that was read, not model-checked separately. `t12 repair` (`cli/verify.go: cmdRepair`, `model.go: Repair`) is an explicit human command with the same shape minus `SaveRun`: under the run lock it appends one `recovered` event (and drops a torn trailing line) when the record digest differs from the last event's `state_sha`; it is listed under "Not covered", not modeled. `run.go: ArchiveRun` (supersession, record moved last) and `prepare.go: supersededRun` (refuses while a lane lock is held) are covered files that the model does not step through either.

Properties (all in `RunChain.tla`):

| Name | Plain words | Config |
|---|---|---|
| `ChainIntact` | the log is one chain: `seq` counts 1..n, every `prev` is the hash before it, every hash matches its event | `core*`, `mutant-lane-no-run-lock` |
| `VerifyClean` | `t12 verify` never prints `FAIL event-chain` | `core*` |
| `LaneRowsMatchFiles` | with nobody writing, each lane's row in the run record equals that lane's own record | `core*`, `mutant-overlay-lanes` |
| `PhaseSticky` | a run that is `paused` is never moved back to `tdd` by an unrelated save | `core*`, `mutant-overlay-phase` |
| `NoWorkAfterHalt` (F1, fixed) | no lane result or merge is recorded after the run was paused | `fixed-halt`, `mutant-lane-no-phase-recheck`, `mutant-integrator-no-phase-recheck` |
| `NoLostRunWrite` (F2, fixed) | a probe result that was saved is still in the run record afterwards | `fixed-probe`, `mutant-overlay-probes` |
| `ArchiveChainIntact` (F3, open) | a superseded run's archived log stays one intact chain | `finding-archive`, `fixed-archive` |

## What the check found

The main property holds on the current code (`core*` pass, and the real-code stress test passes): the chain of the live log, `verify`, the lane table and the phase stay consistent. The review-fix change (PR #29, 2026-11-18) fixed F1 and F2, which the first run of this skill had found; F3 is still open.

**F1, fixed (regression test `TestChainLaneEventNotRecordedAfterPause`; model `fixed-halt`).** `cmdEscalateLane` and `actCall.act` check "run is paused/stopped, no worker output is accepted" with an unlocked `LoadRun`, then work holding only the lane lock, while `t12 pause` and `t12 stop` take only the run lock. The lane branch of `saveWith` used to record its result into the run anyway (`prepared -> paused -> human-contact`). It now reloads the run under the run lock and calls `runMoved`, which refuses a `paused`, `stopped` or `local-verified` run and a run whose `run_id` changed, before saving the lane, the run or an event. The test holds the run lock to put `pause` into the window deterministically; its pause is the same load, `Transition`, `SaveRun`, `AppendEvent` that `cmdPause` performs, not a second process. It asserts a non-zero exit, no `human-contact` after `paused`, and an unchanged lane record. The model covers the phase half of `runMoved` (`LaneRechecksPhase`); the `run_id` half needs a supersede step the model does not have. `mutant-lane-no-phase-recheck` is the old code and fails `NoWorkAfterHalt`.

**F2, fixed (model `fixed-probe`; not driven on the real code).** `saveWith`'s integrating branch used to copy every key of its stale in-memory run (except `laneShared`) over the freshly loaded record, so a `t12 probe` that finished during a merge had its `probes` reverted while the log said a newer probe ran. It now carries over only what the integrator changed since it loaded: `model.ApplyChanges(fresh, base, mine)` (a three-way merge; a key the integrator did not change keeps the fresh value, a key both changed keeps the fresh value, objects merge key by key), and the same for every lane record it saves, so stale lane records no longer overwrite lane progress either. `laneShared` is gone. `mutant-overlay-probes` (the old overlay) fails `NoLostRunWrite` and `mutant-overlay-lanes` (the old overlay without the lane table kept) fails `LaneRowsMatchFiles`. Still [INFERENCE] as far as the real code goes: `saveWith` is unexported and the integration needs git, so the real-code test cannot drive the integrating branch, and no test referencing `model.ApplyChanges` existed when this was written.

**F3, open, reproduced on the real code (`TestFindingConcurrentRejectionsForkTheArchivedLog`).** When a worker that started on a superseded run delivers its output with `t12 act --unit U --run-id <old>`, `act` takes only the lane lock of `U`, and `RejectSuperseded` appends `worker-output-rejected` to the old run's archived log with no lock. Two lanes' stale workers delivering together both read the same tail and both append: two events with the same `seq` and `prev`. `model.VerifyChain` on that archived log then reports `event 4: seq is 3, expected 4` and `prev link broken`. Six concurrent rejections broke it in round 0. Harm: the audit trail of the superseded run is forked; `t12 verify` only checks the live run's log, so only a later reader of the archive would notice. The model and the code are left as they are.

`check.sh` expects F3 to keep failing (`known ...` lines). If it stops failing (the code was fixed), the script exits `3`: move `ArchiveChainIntact` into `core.cfg`'s invariants, promote the Go test to a `TestChain*` test, and delete the finding config and this paragraph. `fixed-archive` is the same model with the missing lock added; it passes, which shows the property can be satisfied and what the guard would have to do. It is not a proposal to apply.

## Evidence that each check can fail

Recorded at the sync commit. Model mutants are configs of the same spec with one guard off; real-code mutants are scratch edits that were reverted (the covered files were byte-identical to the sync commit afterwards).

| Break | Where | Caught by | Observed |
|---|---|---|---|
| lane branch of `saveWith` without `WithRunLock` | model: `mutant-lane-no-run-lock` | `ChainIntact` | TLC trace: lane `U1` and a pause both `AppendRead` the same tail, then both `AppendWrite` |
| same | real: `lanehost.go` `case h.lane != nil` run through a no-op wrapper | `TestChainSurvivesConcurrentLaneAndRunCommands` | round 1: `event 5: seq is 4, expected 5`, `prev link broken` (recorded at the first sync commit, not repeated for PR #29) |
| the old overlay of the stale copy, lane table not kept | model: `mutant-overlay-lanes` (`OverlayOnlyChanged = FALSE`, `OverlayKeepsLanes = FALSE`) | `LaneRowsMatchFiles` | an integrator save overwrites a lane's newer row with its stale one |
| the old overlay of the stale copy (F2 before the fix) | model: `mutant-overlay-probes` | `NoLostRunWrite` | an integrator save puts its stale `probes` over a probe's newer result |
| the old overlay and no phase recheck in the integrating branch | model: `mutant-overlay-phase` | `PhaseSticky` | a paused run is saved back as `tdd` by the integrator |
| no phase recheck in the integrating branch (overlay as now) | model: `mutant-integrator-no-phase-recheck` | `NoWorkAfterHalt` | a merge is recorded after the run was paused |
| lane branch without `runMoved` (F1 before the fix) | model: `mutant-lane-no-phase-recheck` | `NoWorkAfterHalt` | a lane result is recorded after the run was paused |
| `SyncLaneRow(fresh, h.lane)` removed from the lane branch | real | `TestChain...` | round 1: run record row `status: active`, lane's own record `status: paused` (first sync commit, not repeated) |
| `AppendEventTo` ignores the last event's hash | real: `model.go`, the `if len(events) > 0` block | `TestChain...` | round 0: `event 2: prev link broken` and every later one (first sync commit, not repeated) |

## Reading a TLC counterexample without a statechart tool

At the time of writing no statechart-drawing skill was available in this environment, so read TLC's output directly. `check.sh trace NAME` prints it already shortened.

- The trace is the shortest list of steps that reaches a bad state. Each line `State n: <Action("X")>` is one step by one process; `Action` names are the steps in the map above. `U1`/`U2`/`U3` are lanes, `I` the integrator, `H` pause/stop, `P` probe, `R1`/`R2` stale rejecters.
- Translate it to code: `LStart` is `WithLaneLock`; `LRead` is the early `LoadRun` plus phase check; `LLock` is `WithRunLock`; `LLoad`, `LSync`, `LSaveRun`, `LSaveLane` are `LoadRun`, `SyncLaneRow`, `SaveRun`, `SaveLane`; `AppendRead`/`AppendWrite` are the two halves of `AppendEventTo`; `Unlock` is the deferred unlock.
- The two steps that matter in a broken chain are two `AppendRead`s before either `AppendWrite`: two writers read the same tail. For a lost update look for a `LLoad`/`IFresh` (copy of the record) followed by someone else's `*SaveRun` before the copy's own `*SaveRun`.
- For the full state at each step run `java -cp <jar> tlc2.TLC -noTE -deadlock -config model/cfg/NAME.cfg model/RunChain.tla`; the jar path is what `bootstrap.sh` prints.

## A failure: bug or modeling error?

1. `core*` fails, real tests pass: read the counterexample. If it describes an order the real code cannot produce (a lock the code does hold, a step the code does not have), the model is wrong: fix the model to match the code and say what you changed. Do not delete the property, narrow the bounds, or turn a guard on in the `.cfg` to make it pass.
2. `core*` fails and so do the real tests: a real bug in the change. Fix the change.
3. A `mutant-*` passes: the property no longer detects what it was written for; fix the model or property, never the expectation in `check.sh`.
4. Exit `3` on a finding: the code was fixed or changed; see the findings section.
5. Real-code test flaky? The stress test samples schedules; a failure is real, a pass is not proof. Raise `RUN_EVENT_CHAIN_ROUNDS` to look harder. A real-code failure never needs the model to reproduce.

## When the change is intended

If you add or change a writer of the run record, lane records or event log: add or adjust the matching step in `RunChain.tla` with a comment naming the function, add a row to the coverage table, add the file to `covered` in `check.sh`, run `check.sh`, run the matching mutant, and only then move the sync commit. If you add a lock, a new lock order, or a new kind of command, model it as a new process like `H` or `P`. Raising `/maintain-formal-verification-skill` is the right tool when the code moved and the model did not.

## Bounds and what is not covered

- **Model bounds.** Two lanes with two commands each (`core-repeat`), three lanes with one each (`core-wide`), one integrator merging `U1`, one pause/stop, one probe, a verifier that can run at any time, two stale rejecters for F3. TLC covers every interleaving inside those bounds (about 3,400 to 132,000 distinct states per config), which is not a proof for more lanes or more commands. 3 lanes with 2 commands each was tried and did not finish in four minutes.
- **Abstractions.** A record is four fields (phase, lane rows, "other" keys, probes). A hash is a function of the event's content. File replacement is atomic and `flock` is exclusive; a waiter may give up at any moment while it waits. Lane versions are counters, not contents. The integrator writes one lane record, the merging lane whose lane lock it holds, so the lane-record half of `saveWith`'s three-way merge (`ApplyChanges(cur, was, lane)` for lanes it did not lock) has no model step; `ApplyChanges` is modeled as "the integrator's own keys (`other`, the merging lane's row) are written, nothing else". The `run_id` half of `runMoved` has no model step: the model has no supersede process, only the phase half (`LaneRechecksPhase`, `IntegratorRechecksPhase`).
- **Real-code test.** It drives `cli.Main` for `escalate --unit` and `pause`, `act --unit` for rejections, a stand-in for a serial command (the same `WithRunLock`, `LoadRun`, `SaveRun`, `AppendEvent` calls), and a verifier doing what `cmdVerify` does for the chain. It samples schedules of the real flocks in one process, 30 rounds by default; it cannot make a missed lock certain to show.
- **Not covered:** a crash between `SaveRun` and `AppendEvent`, or one that tears the last log line (`AppendEventTo` now drops a torn trailing line; the state-digest mismatch a crash leaves is reported by `verify` and cleared only by the explicit human command `t12 repair`: `model.go: Repair`, run lock held, one `AppendEventTo` of a `recovered` event). The model has no crash step and no `repair` process; one would have the shape of `XStart` with `AppendRead`/`AppendWrite` and no `SaveRun`, and was skipped because with no crash step nothing in the model produces the mismatch it repairs. Also not covered: `ArchiveRun`'s move of evidence and its crash ordering (record last), `supersededRun`'s refusal while a lane is busy, `resumeLane`'s reload of the run under the run lock before `verifyChainOrError`; power loss and `fsync` semantics; two machines or a network file system; `mutate` in `saveWith` (`roles` and `bindings` writes); the integrate's `Integrate` merge logic, test reruns and `git`; `resume`, `qc`, `check`, `review` as writers (read as `XStart..XSaveRun` shape, not modeled one by one); `RunLock` busy time-outs under real load (a lane command can fail `busy` while a long serial command such as `probe` holds the lock; that is a liveness cost, not checked here); the queue's lock (`internal/queue`); evidence hashing (`internal/evidence`).

## Files

- `model/RunChain.tla`: the model. `model/cfg/*.cfg`: `core*` must pass; `fixed-*` pass (the fixed findings F1, F2 and, as a what-if, F3); `finding-*` fail (open findings: F3); `mutant-*` fail (the checks can fail).
- `realcheck/real_test.go`: the real-code tests (`TestChain*` must pass, including the F1 regression test; `TestFinding*` fail while a finding is open: F3). Not under `go test ./...`: a directory below `.claude` is skipped by wildcards; `check.sh` names it explicitly.
- `bootstrap.sh`: pinned, checksum-verified `tla2tools.jar` in a cache outside the repo. `check.sh`: the one command.

End-to-end run of this skill on a scratch break: with `WithRunLock` taken out of the lane branch of `saveWith` (`lanehost.go`), `check.sh real` printed `DRIFT: ... factory/internal/cli/lanehost.go`, then `FAIL TestChain*` with `round 1: the event log is not one intact chain: ["event 5: seq is 4, expected 5" ...]`, and exited `1`. After the edit was reverted, `check.sh` printed `sync: covered files are unchanged` and `RESULT: every check is as expected.` (exit `0`, 27 s). Note that the model configs do not read the code: only the real-code half and the DRIFT line notice a code edit; the model half is only as good as the map above.
