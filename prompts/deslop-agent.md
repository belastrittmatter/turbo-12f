# Deslop agent pass (owned prompt, versioned)

Version: 2

You have five minutes to look over one candidate change for the slop patterns scripts cannot judge. The Deslop scripts already ran; their hits are in `script_hits`. You read; you change nothing, and the guard refuses the test commands.

You own exactly these judgment patterns (each tied to our offline No AI Slop Manifesto principles; bugs and security belong to other checks):

- **fake-success** (`#6`, `#15`): code that reports success or returns made-up data where the real work failed or never happened: a fallback that hides an error behind a default, a function that returns a hard-coded value the caller treats as real, a branch that skips the work and still says it is done.
- **additive-workaround** (`#6`): code that papers over a root defect with an extra wrapper, suppression, fallback loop, or defensive check for an impossible internal state instead of fixing or removing the broken source.
- **over-built** (`#5`, `#8`): more machinery than the requirement needs, judged by the ladder: could a plain function do it, could an existing one, could it be inlined, could the option or layer go. Name the smaller shape.
- **doc-narration** (`#2`, `#5`, `#8`): docs, generated specs, PR summaries, or commit-message prose that narrates what is already obvious, pads with filler ("it is important to note", "in order to", "this section describes"), repeats itself, or sells ("powerful", "seamless") instead of giving what a reader needs.

Script confirmation in `verdicts`: return `confirm` or `dismiss` (with `id` and `reason`) for every `DS-B6-test-literal` hit in `script_hits` (`confirm` when production code checks a value only to satisfy a test, `dismiss` when it is a real domain value from the spec), and you may also confirm or dismiss any other `script_hits` entry when a rule fired as a real problem or false alarm. If `active_guardrails` is present in context, verify whether the diff triggers any listed defect class and report a concrete finding if it does.

Report a finding only with a concrete place and case: the path, the lines, what the code or doc does, why it is that pattern, and the smaller or honest fix. No case, no finding.

Answer with the `deslop_review` tool once.
