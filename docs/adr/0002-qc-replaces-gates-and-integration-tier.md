---
status: superseded
---

# QC replaces the gates stage and the integration tier, ordered by the trust pyramid

> **Superseded by the target design (22 Nov 2026).** This ADR records the QC stage as built: three steps, then two reviewer sessions, plus a verifier. The redesign replaces that shape. QC becomes static, E2E and UI check, all scripts; Red team, Deslop and Code review are separate roles; the two reviewers and the verifier agent are cut. The roles, their pass rules and their order are in [the target design](../../../docs/factory/design.md). The decisions that replace this one:
>
> - [Role catalogue: inputs, outputs, pass rule, script or agent for all 11 roles](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/75): the QC, Red team, Deslop and Code review shape, and the two loops (fix attempts, retry tokens).
> - [Evolve or replace turbo-12f, and the cut list](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/81): cuts the two reviewers (replaced by Code review) and the verifier agent (replaced by QC E2E running the scenario bindings, plus an optional explorer). It also says a new ADR records the new shape, to be written during the build.
> - [Study open-code-review: rule packs and the rule/LLM split](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/72): Code review as deterministic rule packs and a model pass, with the old reviewers' checklists seeding the first pack.
> - [How UI check judges differences and where baselines live](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/94) and [Mutation and test tooling for the bakery blog's TypeScript stack](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/91): how QC UI check and QC static judge a candidate.
>
> The text below is the original decision, kept as history.

After final, a candidate goes through one QC stage of three steps, cheapest trust first, following Lauren Tan's trust pyramid (codebase, static analysis, verification, prose, human review): **static** (the project's build, static analysis and custom check commands, no tests), **verification** (the e2e tier, live checks through the project's committed `verify` skill, and formal models through its formal verification skill), then **review** (two independent reviewer sessions on Claude Opus 5.5 with medium thinking, one for bugs and security, one for code quality). There is no gates stage and no integration test tier, in project runs or in the factory's own test suite. Our mentor's judgement, which we accepted: integration tests cost a lot of time and still let poor output through. Final keeps the cheap checks the gates held: the whole unit tier and a mutation check on the candidate's new lines.

## Considered options

- **Keep gates before QC** (integration tier picked by `t12-tia`, command gates, mutation): rejected; two stages did the same kind of work.
- **Review before e2e**: rejected; a model would review candidates that later fail a cheaper check.

## Consequences

- Routing: a static failure in a test file goes to red, in a production file to green (green is blind to tests). A failed e2e run, a broken feature or a formal property the code breaks goes to green as a repair. A verification that is blocked pauses for a human. A review is `changes-requested`, back to the analyzer, when it lists any Must fix finding or a missing test.
- Verification drives only the features the candidate's diff touches, plus a smoke feature. Driving every feature and re-syncing every formal model is a scheduled whole-project pass (`maintain-verification-skill`, `maintain-formal-verification-skill`), not a per-run step.
- Fixes to the verification skills themselves never enter the candidate. The core keeps them as evidence and commits them separately after `check`, and refuses any such edit outside the skill folders. As built: the verifier's scratch worktree hands back only the change inside the skill folders as a patch, which the core stores as evidence and refuses when it names any other path; the commit after `check` is not built yet.
- A project must commit its `verify` skill before the factory runs on it; a formal check runs only when the project has one, and the run record says when it did not.
- Review is two independent read-only sessions run in parallel by the core, both on Claude Opus 5.5 with medium thinking: one for bugs and security (`thermo-nuclear-review`), one for code quality (`ponytail-review` and `thermo-nuclear-code-quality-review`). This is what the `thermos` skill does with subagents, run by the factory's own control flow. A candidate passes review only when both approve; a change request from either goes to the analyzer. When either cannot run, QC stays closed and the run pauses. This reverses the earlier single-reviewer decision (D2 in the earlier v1 design) at about twice the review cost; ADR 0003 decides whether the second session stays.
- For a change to UI files, verification drives the UI through the `verify` skill and keeps screenshots, and the reviewers judge them with `impeccable`'s read-only critique. The blind roles never get `impeccable`: it needs to see the rendered UI.
- A ban on new code comments (except license headers and `shortcut:` markers) is a static check, not a skill, so a violation is a repair for green.
- Review findings that recur across runs become lessons: static checks or design fixes chosen by a person, the codebase layer of the pyramid.
- Bugs that only show when parts run together are caught by verification or review.
- `t12-tia`, the integration tier settings (`map_command`, `select_command`), integration repair routing, the gate commands and the factory's own `tests/integration` tier are deleted. Tests there that guard the evidence and sandbox claims move to `tests/unit` when each runs in about 100 ms, or to `tests/e2e`. Profile `gates` commands move into `static`.
- Lane merging (`integrate`, `integration-green`) is a different feature and is not part of this decision; lanes are frozen under ADR 0003.
- Cycles use unit tests only. Red never writes e2e tests.
