---
status: accepted
---

# Every factory feature must beat the baseline factory or be deleted

The factory grew large (29k lines of Go, 10 programs) with no proof that it delivers better than something simpler. So we measure it against a baseline factory: one deep Claude Code session per task with the whole pstack loaded (`/poteto-mode`, Lauren Tan's "go deep first"), followed by the same deterministic checks and the same two Opus 5.5 reviewers, with the same worker model on both sides (the ConvoRelay-bench repository, a sibling of this one that was `factory/bench/` until it moved out). Both run a fixed set of tasks with acceptance tests the workers never see, and report to FactoryBench. A feature (blind green and refactor, a separate red session, the analyzer, lanes, the devil pass, the cage, the container) stays only if removing it makes wall time per issue, cost or the hidden-test pass rate worse.

## Consequences

- Evidence integrity (the hash-chained event log, locked test blobs) is a limit, not judged on speed, and is never deleted for being slow.
- Lanes are frozen and switched off in every comparison until the single-track factory beats the baseline.
- A deleted feature also loses its glossary term and its row in the rule table.

## Amended 2026-11-22

The redesign keeps this ADR and changes how it is applied. The decisions are in [Evolve or replace turbo-12f, and the cut list](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/81) and the hand-off record on [Wayfinder: redesign the software factory (turbo-12f v2)](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/68). The target design is [design.md](../../../docs/factory/design.md).

- **Cuts made by design need no benchmark run.** A part that has no role in the 11-role catalogue, or that the catalogue replaces, is cut without measuring it. This covers TDD mode (the blind green and refactor, the separate red session), the frozen lanes, the two reviewers, the verifier, `prepare`, `touches`, intake and the wizard. They stay in git history. The role catalogue is in [Role catalogue: inputs, outputs, pass rule, script or agent for all 11 roles](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/75).
- **The rule still applies to what remains.** Every kept or new feature must not lose to the one-session baseline on FactoryBench before the cutover. This includes the new lanes and merge queue, which replace the frozen lanes and are a new feature, not a thawed one.
- **Cutover rule.** The old flow stays usable until the new core delivers the bakery proof scenario end to end and does not lose to the baseline on FactoryBench. The cutover is one change that deletes the cut parts with their tests and their glossary terms.
- **Evidence integrity is unchanged.** The hash-chained events and locked blobs are never cut for speed.
- **Harness changes are measured.** From [Score the target design against the Intern Evaluation Guide](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/84): a FactoryBench smoke A/B runs on every change to role prompts, skills, model or harness preferences, and its result goes into that change's decision record. Each skill added in [Factory configuration: which design choices users can change](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/82) must win an A/B.
- **Confirmed at hand-off (Q10).** On 22 Nov 2026 the user confirmed this ADR still applies: a feature that does not beat the one-session baseline on FactoryBench is cut, and the bakery blog scenario becomes a FactoryBench task. Until then the map had assumed it. Building and benchmarking from the walking skeleton through the cutover is capped at $60 of paid model spend, and a person approves anything above that.

## Amended 2026-12-01

FactoryBench is retired. The factory no longer reports to it, and its code, the `bench/` harness, `t12-bench` and the `FACTORYBENCH_*` settings are deleted. The rule above stays; only the place where the comparison lives changes. Wherever this ADR says "on FactoryBench", read: flows and features are compared by the stored run metrics of the same request and the same model, kept in the repository under `docs/evidence/`. A feature that does not beat the baseline on those metrics is cut.
