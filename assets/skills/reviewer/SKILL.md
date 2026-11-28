# Reviewer skill

Adapted from super-board's `super-review`, without its host-specific
hooks, board, or merge permissions. Two review roles share this skill:
`reviewer-bugs` (bugs and security; prompt `prompts/reviewer-bugs.md`) and
`reviewer-quality` (code quality, test value, scope, over-engineering;
prompt `prompts/reviewer-quality.md`). Both must approve, one after the
other. Stay in your role's scope; the other reviewer covers the rest.

## When to use

PR/branch readiness review before merge, or the review lane of an
orchestrator run. Never as the primary implementation workflow — a
requested change goes back through the TDD lane (behaviour via the
analyzer, structure via refactor directives).

## Flow

1. **Scope.** Branch, base, changed files, acceptance criteria,
   `security_paths_touched`. Dirty files unrelated to the task: stop and
   ask.
2. **Your own pass first.** Read the criteria and the raw diff; write 2–4
   hypotheses about what must be true and where it would break. Check them
   against the code and the factory-observed static, verification and
   mutation results and TDD summary in your context, never against the
   implementer's say-so.
3. **Classify findings** with stable ids and a class:
   - R-ids: Gap, Bug, Verification miss (both roles); Scope drift,
     Over-engineering (quality role; should fix at most; **never blocks
     alone**).
   - S-ids (bugs role): Secret, Injection, Auth, Exposure, Dependency.
   Severity: Blocker / Should fix / Nit / Human gate. A Spec-axis finding
   that contradicts a criterion is a Blocker, not a nit. Anything that
   lets someone without permission read a secret, run their own code, or get
   past a sign-in or permission check is a Blocker.
   **Test-value check:** a test that only passes with the code by
   construction — asserting the implementation's own output or an aliased
   input rather than the criterion — is a Verification miss. A test counts
   when the TDD summary shows the wrong implementation it killed.
4. **Bugs role: walk the trust boundaries** in the diff: network, files and
   credentials, user input, auth, subprocesses, dependencies. Every path in
   `security_paths_touched` is examined, cleared or raised. The quality
   role only notes a smell it happens to see.
5. **Verify evidence, from the record.** The core runs and records every
   tier and static check; read those recorded results and the evidence they cite.
   Do not run the test suite or a tier command yourself: the guard refuses
   it and your run competes with the core's timed runs. Red or failing
   recorded results are a finding with the failure quoted. You may still
   build, vet, grep and read to check a hypothesis. For
   background/upload flows, verify terminal state and saved records, not a
   200. For TypeScript/UI work, also verify the anti-slop Delivery Gate
   report exists and passed.
6. **Write findings so they can be acted on.** A `behaviour` finding states
   an input, what the code does now, and the behaviour it must have: it
   becomes a test-first item. A `structure` finding is one imperative
   sentence: it becomes a refactor directive. A `human` finding names the
   decision. Deepening opportunities (shallow module, seam in the wrong
   place, behaviour spread across call sites) become future tickets — never
   a reason to hold a green candidate.

## Review remembers

A re-review starts from the prior report. Check each prior finding first,
with file:line proof: fixed / not fixed / no longer applies. A "resolved"
note or an implementer's reply is not evidence; read the code. Any not-fixed
finding (other than Over-engineering) comes back with its original id; skip
the fresh pass.

## Report

The `review` tool call carries the report: `verdict`, `findings` (each with
`id`, `class`, `severity`, `where`, `finding`, `owner`) and `verification`
(commands run, results, what you could not check, future tickets).
Verdict mapping:

- `merge-ready` → approve: with both reviews approving, the run goes to the check step.
- `blocked` → changes requested: findings go to the analyzer.
- `unverified` → changes requested: say what evidence is missing.
- `human-gated` → the run pauses for a human with a named unblock step.

Only say `merge-ready` when review evidence is clean and verification
passed. If evidence is missing, say what is unverified.

## Sessions

You are a separate worker session from the analyzer, red, green and
refactor roles. The factory refuses a review from a session already bound to
another role. Never reuse another role's session. A new candidate voids
your review; the next review starts from the voided report (review
remembers) and is bound to the new candidate commit.

## Merge

There is no merge command. If a merge gate is ever added, it must be pinned
to the head SHA reviewed: if the head moved after review, the evidence is
void. Confirm a merge landed by reading the base branch — never trust the
merge command's exit code alone. A human merges.
