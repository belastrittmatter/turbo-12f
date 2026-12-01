# Handing over the factory

This is for the person who runs and maintains the factory next. It assumes you can read Go and use a shell; the
[README](../README.md) gets a machine running, and [`docs/factory/design.md`](../../docs/factory/design.md) is the
target design every part follows.

## What it does

A person asks for something in plain words. The factory turns it into a confirmed spec, builds it in lanes on
the project's repository, checks every lane, merges what passes into `staging`, and assembles one release that a
person signs off and merges into `main`. Nothing a model says counts by itself: every pass rule is a script, and
every step leaves a record in the state home.

```mermaid
flowchart LR
  A[t12 ask: conversation] --> B[t12 confirm: spec on staging]
  B --> C[t12 run: Strategist splits tasks]
  C --> D[lane: Analyzer, Engineer, QC, UI check, Red team, Deslop, Code review]
  D -->|blocking finding| D
  D --> E[merge to staging, deploy dry-run]
  E --> F[release: checks, gate, PR body]
  F --> G[bug bash and sign-off]
  G --> H[t12 release merge: main, promote, delivered]
  H --> I[SRE watch and triage]
```

## Running it

| You want to | Command (or the app) |
|---|---|
| Start a request | `t12 ask --home H "..."`, then `--request R --answer "..."` until it is ready; or the app's home page |
| Confirm it | `t12 confirm --home H --request R --acceptor NAME --project-dir DIR --name SLUG` |
| Build it | `t12 run --home H --request R`; it resumes after the last finished step, `--answer` replies to the Engineer |
| See where it stands | `t12 status`, `t12 report [--detailed]`, `t12 decisions`, `t12 watch` (all `--home H --request R`) |
| Check the record | `t12 request verify --home H --request R` (the hash chain and every referenced file) |
| Give an OK merge policy asks for | `t12 approve --home H --request R --lane L --by NAME`, or "OK, go ahead" on the Sign-off page |
| Release | `t12 run --release`, then `t12 release gate|signoff|hold|merge`, or the Sign-off page |
| Bug bash | the Bug bash tab; `t12 bugbash mark|report` underneath |
| Change a setting | `t12 config set --repo DIR --home H --key K --value V --by NAME --why TEXT`; safety keys wait for `t12 config approve` |
| Run the app | `t12 ui --home H` ([hosting](hosting.md), [email](smtp.md)); `scripts/evaluation-profile.sh` for a public evaluation |
| Watch production | `t12 sre watch`, `t12 sre triage [--rollback]` |

`scripts/demo-bakery.sh WORKDIR` and `scripts/demo-bakery-2.sh WORKDIR "BUG"` run the bakery proof end to end.

## Where things are on disk

The state home (`--home`) holds everything the factory knows; the project repository holds only the project and
its spec.

| Path | What |
|---|---|
| `requests/<id>/events.jsonl` | The request's hash-chained event log: the source of truth for every view |
| `requests/<id>/reports/`, `evidence/`, `decisions/` | Role reports, the files they cite (screen shots, logs), decision records |
| `requests/<id>/context/` | The Context creator's conversation |
| `worktrees/<id>@<lane>` | Each lane's checkout; `@release` is the release checks' |
| `artifacts/<project>/<tree>/` | What a staging dry-run built, kept by git tree hash for promotion |
| `release/<project>/` | Release checks by tree, sign-offs and holds |
| `access/` | People, teams, testers, sessions and the access log (mode 600) |
| `proposals/` | Setting changes waiting for an Operator, and the decided ones |
| `ui-baselines/`, `qc-cache/`, `deslop/`, `sre/` | UI check baselines, cached test results, Deslop statistics, SRE incidents |

Secrets live only in `~/.config/t12/env` (mode 600, refused otherwise). Agent sessions never see it.

## Where the code is

| Part | Package |
|---|---|
| Commands | `internal/cli` (one file per verb group: `factory.go` holds `ask`, `confirm`, `run`; `releasing.go`, `bugbash.go`, ...) |
| The Orchestrator (lanes, retries, routing table) | `internal/orchestrator` |
| Roles | `internal/roles/<role>`: `context`, `strategist`, `analyzer`, `engineer`, `qc`, `uicheck`, `redteam`, `deslop`, `codereview`, `devops`, `release`, `sre`, `explorer` |
| The record | `internal/record` (events, reports, evidence), `internal/rollup` (every view of it) |
| Specs | `internal/spec` (OpenSpec files, the SRS, plain and UAT views, the spec-gate lint) |
| Project settings | `internal/project` (the schema in `schema.go`, `t12 config set` in `set.go`) |
| Agent sessions | `internal/readonlysession`, `internal/agyrpc`, `internal/omprpc`; prompts in `prompts/`, skills in `skills/` |
| The cage | `internal/sandbox`, `internal/runner`, `internal/served` (a build served fresh) |
| The app | `internal/ui` (React SPA in `internal/ui/web/`, embedded into `t12-ui`), `internal/access` |
| Programs that link `net/http` | `cmd/t12-adapter`, `cmd/t12-ui`, `cmd/t12-cc`, `cmd/t12-runner`, `cmd/t12-queue`, `cmd/t12-job`; `cmd/t12`, `cmd/t12-cage`, and `cmd/t12-container` link no `net/http` (v2 `t12` invokes local subprocess adapters `ghcli`, `ghissue`, `ghrepo` and local model harnesses) |

## Changing it safely

- **A pass rule is a script.** When a role's judgment matters (Code review, Red team, the explorer), its answer is
  schema-checked and, where it claims a bug, replayed on a fresh app; only what replays counts.
- **The app writes no evidence.** Every button runs `t12 ... --by <email>`; add a verb first, then the button.
- **A new setting** is one line in `preferenceSettings` (`internal/project/schema.go`) plus its field on
  `Preferences`. Mark it `safety: true` when changing it could hide a problem; the Preferences page picks it up.
- **A new prompt** goes in `prompts/` with a `Version:` line; the factory embeds the folder.
- **Describe checking work as verification.** Models' safety filters refuse sessions whose text reads as
  attacking or breaking into something, and a refused session writes no report. Prompts and skills give harmless
  fixed test inputs (`<b>t12-check</b>`, `O'Brien`) and say what a correct page does with them;
  `tests/unit/skillmap/wording_test.go` fails on the words to avoid.
- **Never overwrite `bin/t12` while a run uses it.** Build test copies elsewhere (`go build -o /tmp/t12d/ ./cmd/...`)
  and point scripts at them with `T12_BIN`.
- **Tests:** `go test ./tests/unit/...` (add `-short` on a busy machine). New behavior gets a test that a user
  would notice failing; see [`CONTRIBUTING.md`](../CONTRIBUTING.md) for the tiers.
- **Every change gets a two-line entry in [`CHANGELOG.md`](../CHANGELOG.md)** naming its PR; what was verified live
  goes in the PR.

## When things go wrong

| Symptom | Cause and fix |
|---|---|
| Unit tests time out on an Intel Mac | Set `T12_UNIT_LIMIT_S=30` in the env file; QC's Did line names the limit used |
| A lane stops at Analyze with a failed install | The dependency install timed out or was cut; `node_modules` may be half there. Reinstall in the cage (`docker run ... npm ci`) and answer the run |
| `t12 run` says blocked | `t12 report --detailed` names the finding; fix the cause, then `t12 run` again (it resumes) |
| The UI check fails with many "unpredicted" shots | A shared change (navigation, layout) touched pages the plan did not list. The Analyzer routes it; check the before and after pairs on the Sign-off page |
| `request verify` reports a broken chain | Someone edited a request file by hand. The record is no longer evidence; start the request again |
| The Docker cage is slow or stuck | Colima profile `t12` (4 CPU, 6 GiB): `colima restart t12` |

Known test failures on macOS, not regressions: `TestACommandJobKeepsPathAndLang` and
`TestACommandThatCannotBeStartedExits1WithOneCheckCommandFinding` (jobrun).
These fail under load and pass alone: `TestTheDeployWaitsForAQuietMergeQueue` (orchestrator), and
`TestBootstrapMakesTheRepoAndIsIdempotent` and `TestProjectGateBlocksOnAMissingBase` (devops). The devops package
takes about 10 minutes on its own on an Intel Mac, since it runs the Docker cage.

## What is not done

- **No cloud account (decision H10):** deploys and promotion are dry runs; SRE reports that nothing is deployed.
- **No project repository on GitHub:** the GitHub mirror (D32), its privacy warning (E4), CI drift reading and
  branch protection wait for one.
- **The benchmark (D38 to D41, E9, E10):** needs the stored run metrics of the compared flows (`docs/evidence/`) and a judge from a different model family.

[`docs/factory/handoff.md`](../../docs/factory/handoff.md) has the latest state of the build plan and of the demo
runs.
