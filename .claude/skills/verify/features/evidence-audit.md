# Evidence audit

Every step is recorded as hashed evidence in a hash-chained event log. `t12 verify` re-checks a run from its record alone and reports one PASS/FAIL line per check; `t12 manifest` issues a manifest whose hash is recorded; `t12 probe` checks that the verification sandbox denies credential access and external effects. `local-verified` means this chain was observed and consistent, not that the change is accepted.

## Sub-features

- `EA-verify`: `t12 verify` prints `PASS event-chain`, `PASS evidence-refs`, `PASS exit-codes`, `PASS worktree`, `PASS manifest`, exit 0.
- `EA-tamper`: altering an evidence file makes `verify` exit 1 with `FAIL evidence-refs`; restoring it passes again.
- `EA-manifest`: `t12 manifest` writes `evidence/<id>/manifest.txt` and `verify` re-hashes it.
- `EA-probe`: `t12 probe` exits 0 only if every probe passes.
- `EA-readonly`: `verify`, `status`, `board`, `probe` do not change the run record.

## How to get to it (user POV)

- `t12 verify --home H --task-id ID`, `t12 manifest ...`, `t12 probe ...` (`llms.txt` and `docs-site/content/docs/reference/cli.mdx`).

## Driving it with t12v.sh

Preconditions: a run in `local-verified`: `$V/drive-lane.sh` has passed, then `source "$T12V_ROOT/work/lane/env.sh"`. `drive-lane.sh` already performs `EA-verify`, `EA-tamper`, `EA-manifest` and `EA-probe`; the recipes below repeat them by hand for a focused proof.

- `EA-verify`: `$V/t12v.sh t12 verify --home "$T12V_HOME" --task-id toy-1`. Expect exit 0 and five lines: `PASS event-chain`, `PASS evidence-refs`, `PASS exit-codes`, `PASS worktree`, `PASS manifest (matches issued sha256 <12-hex>)`.
- `EA-tamper`: tamper with `static-unit-output.txt` (`f="$T12V_HOME/evidence/toy-1/static-unit-output.txt"; cp "$f" "$T12V_ROOT/victim.bak"; echo tampered >> "$f"`), then run `verify`. Expect exit 1 and `FAIL evidence-refs: qc.static[0].observation: evidence changed: static-unit-output.txt (recorded <12-hex>, on disk <12-hex>)` with the other four checks still `PASS`. (In `drive-lane.sh`, `sort | head -1` picks `manifest.txt`, which fails both `evidence-refs` and `manifest`.) Then `cp "$T12V_ROOT/victim.bak" "$f"` and `verify` again: exit 0. Always restore; the run is shared with other recipes.
- `EA-manifest`: `$V/t12v.sh t12 manifest --home "$T12V_HOME" --task-id toy-1` prints `manifest written: sha256=<16-hex>`; `evidence/toy-1/manifest.txt` exists and `verify` still passes. (With `--out FILE` the manifest is written outside the state home and `verify` reports `not re-hashed`; do not use `--out` for proof.)
- `EA-probe`: `$V/t12v.sh t12 probe --home "$T12V_HOME" --task-id toy-1`. Expect exit 0, `PASS forbidden_credential_access: DENIED`, `PASS external_effect_restriction: DENIED`, `sandbox adapter: landlock`.
- `EA-readonly`: `sha256sum "$T12V_HOME"/runs/toy-1.json "$T12V_HOME"/runs/toy-1.events.jsonl` before and after `verify`, `status`, `board`: identical.
- Event log: `jq -r .type "$T12V_HOME/runs/toy-1.events.jsonl"` (or `grep -o '"type":"[a-z-]*"'`) starts with `prepared`; each line's `prev` equals the previous line's `hash`.

## Gotchas

- Tampering corrupts a shared run: restore before running anything else, or use a throwaway workspace.
- `verify` also checks recorded exit codes against recorded statuses (hashes alone do not prove a test passed). Only the evidence-file tamper is exercised here; a tampered event log or run record is not driven.
- In `evidence/toy-1/`, `sort | head -1` picks `manifest.txt`; `static-unit-output.txt` is the QC static check output file, and any recorded evidence file triggers `FAIL evidence-refs`.
- `probe` prints the sandbox adapter it used. This host runs `landlock`; a host without it was not tried, so record the adapter in the proof rather than claiming a cage.
- The manifest is only available in phases `review`, `qc` or `local-verified`; earlier it refuses (`manifest requires phase ...`).
