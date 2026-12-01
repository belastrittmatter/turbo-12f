import type { ModelUse, RoleCost } from "@/api/types"
import { ownerOf, ownerOrder } from "@/lib/owners"
import { formatReasoning } from "@/lib/reasoning"
import { stepLabel } from "@/lib/steps"

/** A step the factory ran itself: no model, no harness. Its work has runs and time, never tokens or cost. */
export const isScript = (u: ModelUse): boolean => !u.model && !u.harness

export function modelName(u: ModelUse): string {
  return u.model || (u.harness ? `${u.harness} default model` : "")
}

export function reasoningName(u: ModelUse): string {
  if (u.thinking) return formatReasoning(u.thinking)
  return u.harness ? `${u.harness} default effort` : "Model default effort"
}

export type UseRow = { role: string; use: ModelUse }

export const toUseRows = (roles: RoleCost[]): UseRow[] => roles.flatMap((r) => r.models.map((use) => ({ role: r.role, use })))

/** Agent work and scripted steps are different things: the table lists the first, the "Scripted checks" list the second. */
export const splitUseRows = (rows: UseRow[]): { models: UseRow[]; scripts: UseRow[] } => ({
  models: rows.filter((r) => !isScript(r.use)),
  scripts: rows.filter((r) => isScript(r.use)),
})

/** A row whose model reported tokens but no price shows "Cost not reported"; it sorts as free. */
export const rowCost = (r: UseRow): number => Math.max(0, r.use.usd)

export type SortKey = "owner" | "role" | "model" | "reasoning" | "runs" | "tokens" | "time" | "cost"
export type Sort = { key: SortKey; dir: "asc" | "desc" }

/** The team in the order it works, the most expensive work first inside each member. */
export const defaultSort: Sort = { key: "owner", dir: "asc" }

/** Words sort A to Z first, numbers largest first. */
export const firstDirection = (key: SortKey): Sort["dir"] => (key === "owner" || key === "role" || key === "model" || key === "reasoning" ? "asc" : "desc")

const ownerRank = (r: UseRow) => ownerOrder.indexOf(ownerOf(r.role).id)

const by: Record<SortKey, (a: UseRow, b: UseRow) => number> = {
  owner: (a, b) => ownerRank(a) - ownerRank(b),
  role: (a, b) => stepLabel(a.role).localeCompare(stepLabel(b.role)),
  model: (a, b) => modelName(a.use).localeCompare(modelName(b.use)),
  reasoning: (a, b) => reasoningName(a.use).localeCompare(reasoningName(b.use)),
  runs: (a, b) => a.use.runs - b.use.runs,
  tokens: (a, b) => a.use.tokens - b.use.tokens,
  time: (a, b) => a.use.seconds - b.use.seconds,
  cost: (a, b) => rowCost(a) - rowCost(b),
}

export function sortRows(rows: UseRow[], sort: Sort): UseRow[] {
  const sign = sort.dir === "asc" ? 1 : -1
  return rows.toSorted((a, b) => sign * by[sort.key](a, b) || rowCost(b) - rowCost(a) || by.role(a, b) || by.model(a, b))
}

/** One choice of the role filter: everyone (""), a team member ("owner:qa"), or one role ("role:qc"). */
export type Filters = { q: string; role: string; model: string; harness: string }

export const noFilters: Filters = { q: "", role: "", model: "", harness: "" }

export const filtersOn = (f: Filters): boolean => f.q.trim() !== "" || f.role !== "" || f.model !== "" || f.harness !== ""

export function filterRows(rows: UseRow[], f: Filters): UseRow[] {
  const q = f.q.trim().toLowerCase()
  return rows.filter((r) => {
    if (f.role.startsWith("owner:") && ownerOf(r.role).id !== f.role.slice(6)) return false
    if (f.role.startsWith("role:") && r.role !== f.role.slice(5)) return false
    if (f.model && modelName(r.use) !== f.model) return false
    if (f.harness && r.use.harness !== f.harness) return false
    if (!q) return true
    return [ownerOf(r.role).name, stepLabel(r.role), r.role, modelName(r.use), reasoningName(r.use), r.use.harness].some((t) => t.toLowerCase().includes(q))
  })
}
