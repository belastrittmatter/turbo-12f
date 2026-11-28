---
name: code-review
description: "Review the changes against base along two axes: Standards (does the code follow this repo's documented coding standards and rule packs?) and Spec (does the code match what the lane's requirements asked for?)."
---

> **Factory note (adapted for Code review).** SOURCE: the `code-review` skill, sha256 9c921a8d88138a41401d8897ca1bb852088ab1b7b605cdd04edc13e3e8aab6dd. One read-only session reviews the lane's diff against its base; the spec axis is the lane's requirements and the standards axis is the rule packs you were given. There are no sub-agents; you answer with the `code_review` tool and edit nothing.

Two-axis review of the lane's candidate diff against its base commit:

- **Standards**: does the code conform to the provided rule packs, this repo's documented coding standards, and the smell baseline below?
- **Spec**: does the code faithfully implement the requirements and scenarios in the brief?

Execute both axes thoroughly in this single read-only session and report all findings through `code_review`. Edit no files.

## Process

### 1. Gather context

Inspect the base commit, changed files, diff, requirements, and standards rule packs given in the prompt, along with any documented standards files in the repository (such as `CONTRIBUTING.md` or `AGENTS.md`).

Form 2 to 4 initial review hypotheses from the requirements and raw diff before reporting findings. Check every prior finding listed in the prompt and record its status (`fixed`, `not-fixed`, or `no-longer-applies`) with file and line evidence.

### 2. Spec axis

Compare the diff against every requirement and scenario in the brief:

1. Missing or partial requirements or scenarios.
2. Implementations whose behavior contradicts a requirement, scenario, or edge case.
3. Unrequested behavior outside the lane's scope.

Quote the requirement ID and affected file/line range for every Spec finding. Any finding on `axis: "spec"` uses `severity: "blocking"`.

### 3. Standards axis

Check the diff against the provided rule packs and any documented repo coding standards first.

On top of those rules, apply the **smell baseline** below (Fowler, _Refactoring_, ch. 3) as diagnostic heuristics alongside the active `rule_packs`. Two rules bind it:

- **The repo overrides.** Provided `rule_packs` and documented repo standards always win; suppress any baseline smell they endorse.
- **Always map to an active `rule` id.** Every finding in `code_review` must set `rule` to an ID present in the active `rule_packs` for the Standards axis (or `"spec"` for Spec findings); never invent smell names as custom `rule` values. Skip anything tooling already enforces.

Each smell reads *what it is* -> *how to fix*:

- **Mysterious Name**: a function, variable, or type whose name does not reveal what it does or holds -> rename it; if no clear name fits, simplify the design.
- **Duplicated Code**: the same logic shape appears in more than one hunk or file in the diff -> extract one shared helper and call it from both sites.
- **Feature Envy**: a method that reaches into another object's data more than its own -> move the logic onto the data it uses.
- **Data Clumps**: the same few fields or parameters travel together repeatedly -> bundle them into one type.
- **Primitive Obsession**: a primitive or string standing in for a domain concept that deserves validation or methods -> wrap it in a dedicated type.
- **Repeated Switches**: the same conditional dispatch on a type or tag recurs across the diff -> replace with one shared mapping or helper.
- **Shotgun Surgery**: one logical change forces scattered edits across many unrelated files -> gather what changes together into one module.
- **Divergent Change**: one file or module is edited for several unrelated reasons -> split so each unit changes for one reason.
- **Speculative Generality**: abstractions, flags, or hooks added for needs the brief does not have -> delete them until a real need exists.
- **Message Chains**: long `a.b().c().d()` navigation exposing internal structure -> hide the walk behind a focused helper on the caller boundary.
- **Middle Man**: a wrapper that mostly forwards calls untouched -> remove the pass-through and call the target directly.
- **Refused Bequest**: an implementation or subtype that ignores most of its shared contract -> narrow the interface or use direct composition.

### 4. Answer via `code_review`

Populate `hypotheses`, `prior`, `findings`, and `verdict` cleanly without merging or masking either axis. Any finding on `axis: "spec"` or with `severity: "blocking"` requires `verdict: "changes-requested"`; otherwise use `verdict: "approve"`.

## Why two axes

A change can pass one axis and fail the other:

- Code that follows every convention but implements the wrong behavior -> **Standards pass, Spec fail.**
- Code that meets the brief but violates rule packs or maintainability standards -> **Spec pass, Standards fail.**

Reporting them separately with distinct `axis` labels stops strong performance on one axis from masking failures on the other.
