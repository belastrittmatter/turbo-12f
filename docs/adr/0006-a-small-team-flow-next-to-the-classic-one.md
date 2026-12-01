---
status: accepted
---

# A small-team flow next to the classic one, measured before it replaces it

The classic flow runs eleven steps per part, each check in its own session (Analyzer, Engineer, QC, UI check, Deslop,
Red team, Code review, merge policy, merge, deploy dry run, SRE), and asks a Strategist session where a failed check goes.
Nothing shows that all of it pays for itself (ADR 0003), and the role names are hard to explain to a client or a new
maintainer. So a second flow, `team`, is named like a small development team and keeps only what such a team does:

| Team member | Does | Classic parts it takes over |
|---|---|---|
| Product Owner | Talks with the person and writes the spec with its scenarios | Context creator |
| Tech Lead | Splits the work into parts, files a GitHub issue for each, plans each part | Strategist, Analyzer |
| Developer | Builds the part and its tests | Engineer |
| QA | Runs the tests, takes the screens, then one review; stops at the first that fails | QC, UI check, Code review |
| DevOps | Merge policy, merge, deploy dry run (scripts) | Merge policy, Merge, Deploy dry run |

Each part costs three agent sessions (plan, build, review) instead of five, a QA finding goes straight back to the
Developer as a fix attempt, and no Strategist session is asked. Deslop, Red team and SRE do not run per part; the
release checks are the same in both flows.

## Decisions

- **One codebase, one switch.** A project chooses with the `flow` preference (`team`, the default since the measurement
  below, or `classic`). A conversation records its flow in a `flow-chosen` event before its first part starts and keeps
  it; everything that reads a conversation (orchestrator, rollups, the web) takes the steps from that event. A
  conversation whose parts ran before flows existed keeps `classic`.
- **The record, the cage, the merge queue, the release gate and sign-off are shared.** The team flow changes which steps
  run, not what counts as evidence.
- **Measured, then decided.** The same request runs once in each flow with the same model; we compare whether the hidden
  or release checks pass, wall time, cost, agent sessions and how often a person was needed. If `team` does not lose,
  it becomes the default and classic steps come back one at a time, each only if it beats `team` (ADR 0003).

## Measured 2026-12-01: team becomes the default

The personal time-planner request (the same first message and answers, agy `gemini-4-hydrogen`, production cloud):
classic as conversation `r-20261130-094841-0342`, team as `r-20261201-044831-b2ed` on a fresh project. The reports,
per-role numbers and the team run's agent spans are kept in `docs/evidence/flow-comparison-2026-12-01/`.

| | Classic | Team |
|---|---|---|
| Parts merged, release checks (E2E and build, every screen, red team) | 7 of 7, pass | 6 of 6, pass |
| Model fees | $16.64 | $8.21 |
| Tokens | 31.0 M | 15.5 M |
| Session time | 2 h 57 min | 2 h 15 min |
| Extra tries | 8 | 1 |
| Agent sessions | 103 | 50 |
| Problems the checks caught | 15 | 1 |

Six factory bugs stopped the team run and each needed a person; they are fixed and were not the flow's doing (cloud
project init, approving in the cloud, test files in a plan, toast and multi-screen shots, the review budget). The team
catches fewer problems because it runs fewer checks; the release checks passed in both. One run each is evidence, not
proof: a classic step comes back only when a stored comparison like this one, on the same request and model, shows it
wins.

## Learned from the team run (2026-12-01)

150 of its 809 tool calls failed, each costing a model turn that re-reads the session's context: 129 reads of files
that do not exist (guessed names) and 19 commands the account's sandbox policy refused, mostly `ls`, `find` and `git
status` run to learn the layout. Every session now starts with the worktree's file list. Half of the first in-session
checks failed on the same few things (a step binding written twice, React's set-state-in-effect lint rule,
`exactOptionalPropertyTypes`); the Engineer's prompt names them. The release red team starts on a whole-app budget
instead of running out once on a single part's.

## How to change a flow

A step is a constant in `internal/orchestrator`, a `StepFunc` in `cli.runSession.steps`, an entry in the flow's
`Steps` (and `Owners` for the team), a `found_by` rule in `assets/strategist/rules.json` and a label in the web's
`lib/steps.ts`. `TestEveryFlowStepIsWiredAndOwned` fails until the step is wired, owned and routed.

## Consequences

- The fixed rule "No role can be switched off" now reads "No step of the conversation's flow can be switched off".
- A team conversation's lane grid shows the team member under each step.
