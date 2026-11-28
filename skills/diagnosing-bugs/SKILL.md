---
name: diagnosing-bugs
description: Diagnosis loop for hard bugs and send-back findings in headless analyzer sessions.
---

> **Factory note (adapted for the Analyzer).** SOURCE: the `diagnosing-bugs` skill, sha256 849198df88cdb65fd0d97236604c1fca7ff2f22d2f705f9724a800d0266b118d. You investigate in the lane cage and hand back a plan; the only file you write is the repro test, which must fail on base. There are no sub-agents; the hypothesis you confirm is the plan's root cause.

# Diagnosing Bugs

A root-cause discipline for headless analysis. Follow your role prompt for which output fields are required (`bug` tasks require a failing `repro` test and `cause_class`; send-back `finding` tasks include `repro` only when a test can demonstrate the finding and omit `cause_class`). Keep production files read-only and leave any repro test uncommitted.

## Redact

Never copy secret values, tokens, or credentials from files, env vars, or test fixtures into plan fields or evidence: write `<REDACTED>` instead.

## Phase 1: Establish a signal

Before guessing causes, inspect the relevant code paths and establish a concrete pass/fail signal matching the reported symptom:

- When writing a repro test (always for bug tasks, and when a test can demonstrate a send-back finding), keep it minimal, deterministic (pinned inputs, clocks, and paths), and matching `TestGlobs`. Assert the exact symptom described in the task (`status`, error message, wrong output, or boundary behavior).
- For non-deterministic races, narrow timing windows or repeat the trigger inside the test until it fails reliably.
- On a bug task, if no failing repro test can be built inside the lane cage with the available facts, stop and call `escalate` naming the missing information. When planning a non-bug send-back finding whose issue is structural or cannot be shown by a unit test, omit `repro` and continue the root-cause diagnosis as directed by the role prompt.

## Phase 2: Reproduce and minimize

Run the repro command inside the allowed runner and confirm it fails on base with the reported symptom. Shrink any repro test to the smallest scenario that still fails by removing non-essential setup until every remaining line is load-bearing, and capture the observed output for `evidence`.

## Phase 3: Hypothesize

Generate **3 to 5 ranked, falsifiable hypotheses** from the observed failure or code paths before selecting a fix approach. For each hypothesis, state what mechanism fails and what observable behavior distinguishes it from competing candidates.

## Phase 4: Verify read-only

Test each hypothesis in rank order through **read-only** inspection of production files, callers, schema definitions, git history, and test runs (never modify production files or add debug instrumentation). Trace the defect back to the first point where state or control flow diverges from the contract.

## Phase 5: Hand off the plan

Before calling `analyzer_plan`:

1. Confirm any written repro test matches `TestGlobs`, still fails on base, and remains uncommitted with all production files untouched.
2. Fill the plan fields according to the role prompt (keeping `cause_class` and mandatory `repro` strictly to bug tasks, and `repro` optional with no `cause_class` on non-bug findings).
