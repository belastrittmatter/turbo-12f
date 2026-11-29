import { expect, test } from "vite-plus/test"

import type { BoardCard, BoardColumn, BoardColumnId } from "@/api/types"
import { applyMove, assigneeView, beforeOf, cardMatches, initials, noFilters, sameSpot, startDrop, stepDrop, withDrop } from "@/lib/board"

const card = (id: string, column: BoardColumnId, extra: Partial<BoardCard> = {}): BoardCard => ({
  id,
  number: Number(id.slice(1)),
  title: `Card ${id}`,
  excerpt: "",
  column,
  confidence: 0,
  assignee: "",
  labels: [],
  createdAt: 1700000000,
  updatedAt: 1700000000,
  ...extra,
})

const cols = (): BoardColumn[] => [
  { id: "backlog", name: "Backlog", automations: [], cards: [card("c1", "backlog"), card("c2", "backlog"), card("c3", "backlog")] },
  { id: "implement", name: "Implement", automations: [], cards: [card("c4", "implement")] },
  { id: "verify", name: "Verify", automations: [], cards: [] },
  { id: "done", name: "Done", automations: [], cards: [] },
]

const ids = (c: BoardColumn[], col: BoardColumnId) => c.find((x) => x.id === col)?.cards.map((x) => x.id)

test("scope, label, assignee, confidence and search filters combine", () => {
  const c = card("c1", "backlog", { title: "Add wish list", labels: ["feature", "ux"], assignee: "lan@example.com", confidence: 3, github: { repository: "acme/shop", number: 41, url: "https://github.com/acme/shop/issues/41" } })
  expect(cardMatches(c, noFilters, "lan@example.com")).toBe(true)
  expect(cardMatches(c, { ...noFilters, scope: "mine" }, "lan@example.com")).toBe(true)
  expect(cardMatches(c, { ...noFilters, scope: "mine" }, "someone@example.com")).toBe(false)
  expect(cardMatches(c, { ...noFilters, scope: "unassigned" }, "lan@example.com")).toBe(false)
  expect(cardMatches(card("c2", "backlog"), { ...noFilters, scope: "unassigned" }, "x")).toBe(true)
  expect(cardMatches(c, { ...noFilters, labels: ["feature", "ux"] }, "")).toBe(true)
  expect(cardMatches(c, { ...noFilters, labels: ["feature", "bug"] }, "")).toBe(false)
  expect(cardMatches(c, { ...noFilters, minConfidence: 4 }, "")).toBe(false)
  expect(cardMatches(c, { ...noFilters, minConfidence: 3 }, "")).toBe(true)
  expect(cardMatches(c, { ...noFilters, query: "WISH" }, "")).toBe(true)
  expect(cardMatches(c, { ...noFilters, query: "#41" }, "")).toBe(true)
  expect(cardMatches(c, { ...noFilters, query: "checkout" }, "")).toBe(false)
})

test("withDrop previews a card in another column at an index", () => {
  const shown = withDrop(cols(), { id: "c1", column: "implement", index: 0 })
  expect(ids(shown, "backlog")).toEqual(["c2", "c3"])
  expect(ids(shown, "implement")).toEqual(["c1", "c4"])
  expect(shown.find((c) => c.id === "implement")?.cards[0]?.column).toBe("implement")
  expect(withDrop(cols(), null)).toEqual(cols())
})

test("beforeOf names the card the dragged card lands in front of, or nothing at the end", () => {
  expect(beforeOf(cols(), { id: "c1", column: "backlog", index: 1 })).toBe("c3")
  expect(beforeOf(cols(), { id: "c1", column: "backlog", index: 2 })).toBe("")
  expect(beforeOf(cols(), { id: "c1", column: "implement", index: 0 })).toBe("c4")
  expect(beforeOf(cols(), { id: "c1", column: "done", index: 0 })).toBe("")
})

test("applyMove reorders optimistically", () => {
  expect(ids(applyMove(cols(), "c3", "backlog", "c1"), "backlog")).toEqual(["c3", "c1", "c2"])
  expect(ids(applyMove(cols(), "c1", "backlog", ""), "backlog")).toEqual(["c2", "c3", "c1"])
  expect(ids(applyMove(cols(), "c2", "verify", ""), "verify")).toEqual(["c2"])
})

test("keyboard steps move a card across columns and within one, staying in range", () => {
  const start = startDrop(cols(), "c2")
  expect(start).toEqual({ id: "c2", column: "backlog", index: 1 })
  if (!start) throw new Error("no drop")
  expect(stepDrop(cols(), start, "up")).toEqual({ id: "c2", column: "backlog", index: 0 })
  expect(stepDrop(cols(), start, "down")).toEqual({ id: "c2", column: "backlog", index: 2 })
  expect(stepDrop(cols(), { ...start, index: 2 }, "down").index).toBe(2)
  expect(stepDrop(cols(), start, "right")).toEqual({ id: "c2", column: "implement", index: 1 })
  expect(stepDrop(cols(), { id: "c2", column: "implement", index: 1 }, "right")).toEqual({ id: "c2", column: "verify", index: 0 })
  expect(stepDrop(cols(), start, "left").column).toBe("backlog")
  expect(sameSpot(cols(), start)).toBe(true)
  expect(sameSpot(cols(), { ...start, index: 0 })).toBe(false)
})

test("assignees read as people, agents or unassigned", () => {
  expect(assigneeView("", []).kind).toBe("none")
  expect(assigneeView("agent:implement", [])).toEqual({ id: "agent:implement", name: "implement agent", kind: "agent" })
  expect(assigneeView("gh:octocat", []).name).toBe("octocat (GitHub)")
  expect(assigneeView("lan@example.com", [{ id: "lan@example.com", name: "Lan", kind: "person" }]).name).toBe("Lan")
  expect(initials("lan.tran@example.com")).toBe("LT")
  expect(initials("octocat (GitHub)")).toBe("OC")
  expect(initials("")).toBe("?")
})
