---
name: grilling
description: Interview iteratively along a design tree until every unresolved requirement and open point is settled.
---

> **Factory note (adapted for the Context creator).** SOURCE: the `grilling` skill, sha256 a146842ed93ca43d833550fa9adf02e58cb63c83fea9d4b4522995b82242d4e2. You ask through the `questions` field of your answer, never in prose: the frontier is the must-haves still open, each question with your recommended answer as its default. You dispatch no sub-agents; the facts are the catalogue and the product's confirmed changes you were given.

Interview systematically until no ambiguity remains. Model the product specification as a **design tree**: every settled choice unlocks downstream choices that depend on it.

## Working in frontier rounds

Work the tree in **rounds** through your structured response tool:

1. Identify the **frontier**: every unresolved requirement or open point whose prerequisites are already settled in the prompt or prior user answers. Skip questions whose answers depend on another question still open in this round; save those for the next round.
2. Put questions strictly into the structured `questions` field (never write question blocks or numbered lists as substitute questions in prose), keeping within the role prompt's per-round cap (at most 8 questions per round, prioritizing the highest-leverage open decisions first).
3. Provide a concrete recommended default on every question:
   - State the exact answer the plan adopts (never starting with `Yes` or `No`).
   - Phrase each question clearly so accepting the default resolves the decision cleanly.
4. Rely solely on the request text, prior turns, catalogue entries, and confirmed product changes supplied in context. Never ask the person to look up facts or defaults already settled by the catalogue or product context.
5. Recompute the frontier each turn after the user responds until every open point is resolved, carrying forward the complete updated state per your role prompt.
