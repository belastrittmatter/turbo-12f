---
name: principle-laziness-protocol
description: "Apply when refactoring, evaluating diff size, or tempted to add abstractions, layers, or signal threading. Bias toward deletion and the smallest change that solves the problem."
user-invocable: false
---

> **Factory note (for the Deslop agent).** SOURCE: the `principle-laziness-protocol` skill, sha256 4c1514611a4d85f58a8d31403d6541aacbd1254bd981667adf6111b08295c539. Judge over-building by this protocol; you report the smaller shape, you never edit.

# Laziness Protocol

- **Consolidate decisions.** Do not repeat the same choice in several places. Put it behind one source of truth and pass the result as a simple flag.
- **Minimize the diff.** Make the smallest change that solves the problem. Fewer lines beat "elegant" boilerplate.
