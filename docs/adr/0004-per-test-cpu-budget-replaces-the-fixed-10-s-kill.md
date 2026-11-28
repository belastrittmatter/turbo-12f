---
status: accepted
---

# A per-new-test CPU budget replaces the fixed 10 s wall-clock kill

The unit tier was killed at a fixed 10 s of wall time. That judged a run by the suite it inherited and by how busy the machine was, and refused correct changes. We keep tests fast so time goes to more valuable work, but the limit now applies to what a run adds: each new test may cost about 100 ms of CPU time (Seemann's per-test rule), and the existing suite may not get slower than the median of three runs measured at `prepare`. A wall-clock kill stays only to stop runaway runs, at about three times the base. The 10 s unit-tier target stays as the profile's goal, shown on the board; a suite already over it is debt for its own task.

## Considered options

- **Keep the fixed 10 s kill**: rejected; it failed runs for load and inherited slowness.
- **Cap the number of new tests (`max_new_tests`)**: rejected; a count says nothing about cost.
- **Time budgets as a CI gate for the factory's own suite**: rejected. Seemann's figures are about the machine you run TDD on, not a shared CI runner, so CI timing would fail changes for the runner's load. The factory's own budgets (about 100 ms per unit test, 10 s for the unit tier, 60 s per e2e package) are a report on the developer's machine.

## Consequences

- Speed is not the only budget: a test must also be worth its cost. A new factory test that kills no mutant on the lines it covers fails CI, since a mutation kill does not depend on the machine. Existing tests that kill nothing are pruned in batches a person approves.

## Amended 2026-11-22

The redesign keeps this ADR. One thing changes: where the suite baseline is measured. The cut list is [Evolve or replace turbo-12f, and the cut list](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/81); the target design is [design.md](../../../docs/factory/design.md).

- **Baseline at the project gate.** The existing suite may not get slower than the median of three runs, and that median is now measured at the project gate, which DevOps runs at bootstrap and after each change to the profile, not at `prepare`. The strict `prepare` is cut and replaced by three readiness gates, as in [Context creator output contract and readiness gate](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/80). The probes and tier-timing checks move into that gate.
- **Budgets are recorded per tier.** The role catalogue has each tier's time budget recorded at bootstrap; going over it is a `should-fix` for the Analyzer, not a wall-clock kill ([Role catalogue: inputs, outputs, pass rule, script or agent for all 11 roles](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/75)).
- **The `limits` package is kept.** It carries the per-test CPU budget and the per-tier time budgets into the new core. For the bakery blog's TypeScript stack, per-test CPU comes from `process.threadCpuUsage()` ([Mutation and test tooling for the bakery blog's TypeScript stack](https://github.com/All-Chat-Bridge-for-CRM/ConvoRelay/issues/91)).
