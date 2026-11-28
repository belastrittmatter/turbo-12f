---
name: domain-modeling
description: Build and sharpen a product's domain model, glossary terms, screens, and scenarios inside structured Context creator answers.
---

> **Factory note (adapted for the Context creator).** SOURCE: the `domain-modeling` skill, sha256 7b925d7b1e341a2eeae33ad68a8a8c0ab889a38ddd22a7598e4c240e5a7556a3. The glossary is the change's `glossary` field: every term used in a requirement or scenario, and every page a person sees as a screen with an id. The factory writes the decision records; you edit no file.

# Domain Modeling

Actively build and sharpen the product's domain language in every turn using only the conversation context, catalogue, and confirmed product changes provided to you. Edit no files.

## During the session

### Challenge against existing domain terms

Compare new user phrasing against terms already settled in earlier turns or confirmed changes provided for the product. When a word is used with a second conflicting meaning, raise an open question naming both meanings so the person chooses one canonical definition.

### Sharpen fuzzy language

Split overloaded nouns into distinct domain concepts (for example, distinguish `Account`, `Member`, and `Organization` instead of calling all three "user"). Give every domain term, status name, and user-facing screen one canonical name.

### Stress-test with concrete scenarios

Probe state transitions, authorization boundaries, missing items, duplicate actions, and invalid inputs using concrete `Given / When / Then` scenarios. Mark view-only flows as read-only only when they neither sign in nor mutate state, and mark refusal/validation paths as error scenarios.

### Maintain the glossary inline

Keep the glossary up to date on every turn with every domain term used in requirements or scenarios:

- Define each term concisely in user-facing language, devoid of implementation details (no table names, library names, or transport formats).
- Assign a lower-case `kebab-case` `screen` id for every page, dialog, or form a person sees, and make sure every `screen` glossary term is explicitly named in at least one scenario step so verification captures it.

### Surface significant choices sparingly

Apply catalogue defaults for routine details. Raise an open question or record a deliberate design choice only when all three hold:

1. **Hard to reverse**: changing the model later carries meaningful rework.
2. **Surprising without context**: future readers would ask why this trade-off was chosen.
3. **A real trade-off**: credible alternatives exist with distinct user-visible consequences.
