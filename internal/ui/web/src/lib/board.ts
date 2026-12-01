import type { BoardAssignee, BoardCard, BoardColumn, BoardColumnId, BoardTicketKind } from "@/api/types"

export const columnOrder: BoardColumnId[] = ["backlog", "implement", "verify", "done"]

/** The kinds of ticket a person files; the kind is the card's first label and the issue's label on GitHub. */
export const ticketKinds: { value: BoardTicketKind; label: string; hint: string }[] = [
  { value: "feedback", label: "Feedback", hint: "Something to change or improve" },
  { value: "bug", label: "Bug", hint: "Something that does not work" },
  { value: "feature", label: "Feature", hint: "Something new you would like" },
]

export function kindOf(labels: string[]): BoardTicketKind | null {
  return ticketKinds.find((k) => labels.includes(k.value))?.value ?? null
}

/** Labels the factory keeps on its own: the board shows them as the card's state, not as labels a person set. */
export function isFactoryLabel(label: string): boolean {
  return label.startsWith("t12:") || label.startsWith("status:")
}

/** The labels a person reads on a card: the kind and the factory's own labels are shown another way. */
export function visibleLabels(labels: string[]): string[] {
  const kind = kindOf(labels)
  return labels.filter((l) => l !== kind && !isFactoryLabel(l))
}

/** The card to look at next when a person presses an arrow key on one: the neighbour in its lane, or the nearest card in the lane beside it. */
export function neighbour(columns: BoardColumn[], id: string, step: "left" | "right" | "up" | "down"): string | null {
  const at = findCard(columns, id)
  if (!at) return null
  if (step === "up" || step === "down") return columns.find((c) => c.id === at.column)?.cards[at.index + (step === "up" ? -1 : 1)]?.id ?? null
  const from = columnOrder.indexOf(at.column)
  const dir = step === "left" ? -1 : 1
  for (let i = from + dir; i >= 0 && i < columnOrder.length; i += dir) {
    const cards = columns.find((c) => c.id === columnOrder[i])?.cards ?? []
    if (cards.length > 0) return cards[Math.min(at.index, cards.length - 1)]!.id
  }
  return null
}

export type BoardScope = "all" | "mine" | "needs" | "unassigned"

export type BoardFilters = {
  scope: BoardScope
  labels: string[]
  assignee: string
  minConfidence: number
  query: string
}

export const noFilters: BoardFilters = { scope: "all", labels: [], assignee: "", minConfidence: 0, query: "" }

export function activeFilterCount(f: BoardFilters): number {
  return f.labels.length + (f.assignee ? 1 : 0) + (f.minConfidence > 0 ? 1 : 0)
}

export function cardMatches(card: BoardCard, f: BoardFilters, viewer: string): boolean {
  if (f.scope === "mine" && !(card.mine === true || card.assignee === viewer)) return false
  if (f.scope === "needs" && !card.run?.needs) return false
  if (f.scope === "unassigned" && card.assignee !== "") return false
  if (f.assignee && card.assignee !== f.assignee) return false
  if (f.labels.length > 0 && !f.labels.every((l) => card.labels.includes(l))) return false
  if (card.confidence < f.minConfidence) return false
  const q = f.query.trim().toLowerCase()
  if (q === "") return true
  const hay = [card.title, card.excerpt, `#${card.number}`, card.labels.join(" "), card.github ? `#${card.github.number}` : ""].join(" ").toLowerCase()
  return hay.includes(q)
}

export function filterColumns(columns: BoardColumn[], f: BoardFilters, viewer: string): BoardColumn[] {
  return columns.map((c) => ({ ...c, cards: c.cards.filter((card) => cardMatches(card, f, viewer)) }))
}

export type DropTarget = { id: string; column: BoardColumnId; index: number }

export function findCard(columns: BoardColumn[], id: string): { card: BoardCard; column: BoardColumnId; index: number } | null {
  for (const c of columns) {
    const index = c.cards.findIndex((card) => card.id === id)
    const card = c.cards[index]
    if (card) return { card, column: c.id, index }
  }
  return null
}

export function startDrop(columns: BoardColumn[], id: string): DropTarget | null {
  const at = findCard(columns, id)
  return at ? { id, column: at.column, index: at.index } : null
}

export function withDrop(columns: BoardColumn[], drop: DropTarget | null): BoardColumn[] {
  if (!drop) return columns
  const at = findCard(columns, drop.id)
  if (!at) return columns
  const moved: BoardCard = { ...at.card, column: drop.column }
  return columns.map((c) => {
    const rest = c.cards.filter((card) => card.id !== drop.id)
    if (c.id !== drop.column) return rest.length === c.cards.length ? c : { ...c, cards: rest }
    const index = Math.min(Math.max(drop.index, 0), rest.length)
    return { ...c, cards: [...rest.slice(0, index), moved, ...rest.slice(index)] }
  })
}

export function beforeOf(columns: BoardColumn[], drop: DropTarget): string {
  const col = columns.find((c) => c.id === drop.column)
  if (!col) return ""
  const rest = col.cards.filter((card) => card.id !== drop.id)
  return rest[drop.index]?.id ?? ""
}

export function applyMove(columns: BoardColumn[], id: string, column: BoardColumnId, before: string): BoardColumn[] {
  const col = columns.find((c) => c.id === column)
  if (!col) return columns
  const rest = col.cards.filter((card) => card.id !== id)
  const at = before ? rest.findIndex((card) => card.id === before) : -1
  return withDrop(columns, { id, column, index: at >= 0 ? at : rest.length })
}

export function sameSpot(columns: BoardColumn[], drop: DropTarget): boolean {
  const at = findCard(columns, drop.id)
  return at !== null && at.column === drop.column && at.index === drop.index
}

export type DropStep = "left" | "right" | "up" | "down"

export function stepDrop(columns: BoardColumn[], drop: DropTarget, step: DropStep): DropTarget {
  const ci = columnOrder.indexOf(drop.column)
  const size = (id: BoardColumnId, without: string) => (columns.find((c) => c.id === id)?.cards.filter((card) => card.id !== without).length ?? 0)
  switch (step) {
    case "up":
      return { ...drop, index: Math.max(0, drop.index - 1) }
    case "down":
      return { ...drop, index: Math.min(size(drop.column, drop.id), drop.index + 1) }
    case "left":
    case "right": {
      const next = columnOrder[Math.min(columnOrder.length - 1, Math.max(0, ci + (step === "left" ? -1 : 1)))] ?? drop.column
      return { ...drop, column: next, index: Math.min(drop.index, size(next, drop.id)) }
    }
  }
}

export function columnName(columns: BoardColumn[], id: BoardColumnId): string {
  return columns.find((c) => c.id === id)?.name ?? id
}

export type AssigneeView = { id: string; name: string; kind: "person" | "agent" | "none" }

export function assigneeView(id: string, assignees: BoardAssignee[]): AssigneeView {
  if (id === "") return { id, name: "Unassigned", kind: "none" }
  const known = assignees.find((a) => a.id === id)
  if (known) return known
  if (id.startsWith("agent:")) return { id, name: `${id.slice(6)} agent`, kind: "agent" }
  if (id.startsWith("gh:")) return { id, name: `${id.slice(3)} (GitHub)`, kind: "person" }
  return { id, name: id, kind: "person" }
}

export function initials(name: string): string {
  const base = name.replace(/\(GitHub\)/, "").trim().split("@")[0] ?? ""
  const parts = base.split(/[\s._-]+/).filter(Boolean)
  const head = parts[0]
  if (!head) return "?"
  const first = head[0] ?? "?"
  const second = parts[1]?.[0] ?? head[1] ?? ""
  return (first + second).toUpperCase()
}

const githubHost = /^https:\/\/github\.com\//

export function safeGitHubURL(url: string | undefined): string | undefined {
  return url && githubHost.test(url) ? url : undefined
}

export type BoardMutation = {
  ok: true
  issue: BoardCard
  notes: string[]
  warnings: string[]
}

export type BoardSyncResult = {
  ok: true
  imported: number
  updated: number
  pushed: number
  conflicts: number
  moved: number
  skipped: string
  notes: string[]
  warnings: string[]
}

/** True when a sync's warnings say the repository's issues could not be read, so an empty Backlog means "unknown", not "none". */
export function githubUnreadable(warnings: string[]): boolean {
  return warnings.some((w) => /could not read github/i.test(w))
}

export const confidenceLabels = ["No evidence yet", "Early signs", "Partly proven", "Mostly proven", "Well proven", "Fully proven"]
