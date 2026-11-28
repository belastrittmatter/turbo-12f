# Delivery record

After a run is `local-verified`, an adapter (`t12-adapter github create-pr` and friends) pushes and opens a change request, then writes a report; `t12 deliver` records that report as evidence. The core never touches the network. `deliver` checks the report's adapter and task, pins it to the reviewed head, and blocks further delivery through an adapter whose last outcome was `uncertain` until a read-back is recorded with `--resolves`. The adapter never merges; a human does.

This skill drives only the offline `t12 deliver`, with a report you write by hand. The real adapters need a network and tokens and are never run here.

## Sub-features

- `DR-record`: a matching report is recorded (`deliver: github confirmed ref=...`).
- `DR-adapter-mismatch`: a report for another adapter or task is refused.
- `DR-unknown-adapter`: an unknown adapter name is refused.
- `DR-head-pin`: a report whose `head` is not the reviewed candidate is refused.
- `DR-uncertain`: after an `uncertain` outcome further delivery via that adapter is refused until `--resolves`.

## How to get to it (user POV)

- `t12-adapter github create-pr --home H --task-id ID --out delivery.json`, then `t12 deliver --home H --task-id ID --adapter github --report delivery.json` (`adapters/README.md` and `docs-site/content/docs/reference/cli.mdx`). The runner does both when the profile has a `delivery` key.

## Driving it with t12v.sh

Preconditions: `$V/drive-lane.sh` passed; `source "$T12V_ROOT/work/lane/env.sh"`; `H="--home $T12V_HOME --task-id toy-1"`; `head=$(git -C "$T12V_HOME/worktrees/toy-1" rev-parse HEAD)`; write reports into `$T12V_ROOT/work/lane/`. Report keys: `adapter`, optional `task_id`, `outcome` (`confirmed|rejected|denied|uncertain`), `head`, `ref`, optional `detail`.

- `DR-adapter-mismatch`: report `{"adapter":"github","task_id":"other",...}` → exit 1 `delivery report is for task 'other', not 'toy-1'`; a `github` report passed with `--adapter gitlab` → exit 1 `delivery report is for adapter 'github', not 'gitlab'`.
- `DR-record`: `{"adapter":"github","task_id":"toy-1","outcome":"confirmed","head":"$head","ref":"https://example.invalid/pr/1"}` with `--adapter github` → exit 0 `deliver: github confirmed ref=https://example.invalid/pr/1`. Observe: `t12 status $H` lists the delivery (`"adapter": "github"`, `"outcome": "confirmed"`, `"n": 1`), `evidence/toy-1/delivery-github-1.json` exists, `t12 verify $H` all `PASS`.
- `DR-unknown-adapter`: `--adapter nope` → exit 1 `unknown adapter 'nope'; adapters are ['github', 'gitlab', 'bitbucket', 'asana']`.
- `DR-head-pin`: `head` of forty zeros → exit 1 `deliver is pinned to the reviewed head <12-hex>; the report claims 000000000000`.
- `DR-uncertain`: record `{"adapter":"gitlab","outcome":"uncertain","head":"$head","detail":"timeout"}` → exit 0 `deliver: gitlab uncertain`; then a `confirmed` gitlab report without the flag → exit 1 `delivery via gitlab is blocked: the last outcome was uncertain (timeout). Re-run the adapter as a read-back and record it with --resolves; never retry the action blind.`; with `--resolves` → exit 0 `deliver: gitlab confirmed ref=<ref>`.
- Network side effect: none expected. Confirm by running the commands only through `t12v.sh` (no tokens) and noting there is no `t12-adapter` invocation in `transcript.log`.

## Gotchas

- `deliver` mutates the shared `lane` run (adds deliveries, so `t12 status` and the event log grow). Do it after the other recipes that use `lane`, or on a workspace you will not reuse.
- The report's `task_id` is optional, `adapter` is required and must equal `--adapter`; `outcome` must be one of the four known values (unknown ones are refused with `delivery report has an unknown outcome`).
- `deliver` requires `local-verified` and an unmoved worktree HEAD; on an earlier phase it refuses. Not driven.
- Hand-written reports prove the core's handling only. They say nothing about whether `t12-adapter` produces a correct report or reads the forge back correctly: that is `tests/e2e/delivery` (fake forge).
