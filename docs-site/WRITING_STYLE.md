# Documentation writing style guide

Write `turbo-12f` docs so a reader understands *what happens* before *how the Go code implements it*. Follow these rules for every new or edited MDX page under `docs-site/content/docs/`.

## Audience tiers

| Tier | Pages | Tone and technical depth |
| --- | --- | --- |
| **Entry & Getting started** | `index.mdx`, `getting-started/*` | Outcome-first, plain language. **Zero** Go package/function names, **zero** SHA-256 digests, and **zero** legacy `v1`/`G1` notes. |
| **Factory fundamentals** | `fundamentals/*` | Conceptual mental models, human-question tables, concrete examples, and guarantees. Keep Go internals in Architecture. |
| **Architecture** | `architecture/*` | Follow **Concept → Map → Internals**: open with 2 plain-English sentences plus a `<StageStrip>` or `<CompareGrid>` mental model; keep prose free of dense Go symbol chains by moving exact function names, lock hierarchies, and struct fields into crisp tables or `<Accordions>`. |
| **Reference & Development** | `reference/*`, `development/*` | Open with an orientation `<StageStrip>` or `<CompareGrid>` plus a copyable common-case snippet, keep every table cell at most 30 words, split 20+ row tables into `<Tabs>`, and fold legacy `v1` or long lists inside `<Accordions>`. |

## Prose budgets

- **Paragraphs:** 2–3 sentences (~40 words max). One idea per paragraph.
- **Bullets:** Bold lead-in followed by 1–2 short sentences (~25 words max). Convert any bullet with 3+ clauses into a subsection or a table row.
- **Parentheticals:** Never pack multi-clause edge cases, timeouts, or Go identifiers into `(...)` inside narrative prose. Move warnings or tips to `<Callout>`, and optional deep dives to `<Accordion>`.
- **Placeholders & MDX safety:** Wrap angle-bracket placeholders like `` `<id>` `` or `` `<project>` `` in backticks, avoid bare `<` comparisons like `<= 2` in prose, and keep `<Accordion>`, `<Tab>`, and `<Callout>` tags flush-left so MDX never confuses closing tags with list continuations.
- **UI + CLI parity:** Keep tutorials focused on one primary flow rather than interrupting every step with alternate UI instructions; summarize UI equivalents cleanly in a callout or tab.

## Fumadocs and visual components

| Component | Use when | Avoid when |
| --- | --- | --- |
| `<StageStrip>` / `<StageItem>` | Summarizing a 3–5 stage workflow or roadmap at the top of a page | Replacing a multi-column comparison table |
| `<CompareGrid>` / `<CompareCard>` | Contrasting two models side by side (e.g., interactive agent vs. factory) | Listing 3+ items or reference options |
| `<Checkpoint>` | Showing an expected state (`status="pass" \| "wait" \| "info"`) after a step | Long troubleshooting explanations |
| `<Takeaway>` | Closing a guide or conceptual page with a 1–2 sentence synthesis | Mid-step warnings (use `<Callout>` instead) |
| `<Callout>` | Prerequisites, warnings (`type="warn"`), or optional tips (`type="info"`) | Stacking multiple callouts back-to-back |
| `<Steps>` / `<Step>` | Sequential setup or tutorial procedures | Non-sequential concepts |
| `<Tabs>` / `<Tab>` | Mutually exclusive options or splitting 20+ row reference tables | Steps that every user must run |
| `<Accordions>` / `<Accordion>` | Go implementation details, troubleshooting entries, legacy `v1` tables | Core concepts needed by everyone |
| `<Cards>` / `<Card>` | Next-step navigation at the bottom of a page | Inline mid-page links |
| `<FactoryDiagram>` | Interactive architecture diagrams registered in `components/mdx/diagrams/` | — |

## Pre-PR verification

Run from `factory/docs-site/` after editing MDX, navigation, or components:

```sh
bun run verify:diagrams
bun run sync:llms
bun run check:llms
bun run types:check
bun run build
```
