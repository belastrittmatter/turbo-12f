import type { ModelUse, RoleCost } from "@/api/types"
import { formatReasoning } from "@/lib/reasoning"
import { stepLabel } from "@/lib/steps"

/** Where in the work a role runs: the conversation and plan before anything is built, or the build and its checks. */
export type Stage = "before" | "build"

const beforeBuild = new Set(["context-creator", "strategist"])

export const stageOf = (role: string): Stage => (beforeBuild.has(role) ? "before" : "build")

export const stageLabel: Record<Stage, string> = { before: "Before the build", build: "Build and checks" }

export function modelName(u: ModelUse): string {
  if (u.model) return u.model
  return u.harness ? `${u.harness} default model` : "Script (no model)"
}

export function reasoningName(u: ModelUse): string {
  if (!u.model && !u.harness) return "None: a script"
  if (u.thinking) return formatReasoning(u.thinking)
  return u.harness ? `${u.harness} default effort` : "Model default effort"
}

export type UseRow = { role: string; use: ModelUse }

export const toUseRows = (roles: RoleCost[]): UseRow[] => roles.flatMap((r) => r.models.map((use) => ({ role: r.role, use })))

/** A row whose model reported tokens but no price shows "Cost not reported"; it sorts as free. */
export const rowCost = (r: UseRow): number => Math.max(0, r.use.usd)

export type SortKey = "role" | "model" | "reasoning" | "runs" | "tokens" | "time" | "cost"
export type Sort = { key: SortKey; dir: "asc" | "desc" }

/** Highest cost first. */
export const defaultSort: Sort = { key: "cost", dir: "desc" }

/** Words sort A to Z first, numbers largest first. */
export const firstDirection = (key: SortKey): Sort["dir"] => (key === "role" || key === "model" || key === "reasoning" ? "asc" : "desc")

const by: Record<SortKey, (a: UseRow, b: UseRow) => number> = {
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

/** One choice of the role filter: everything (""), a stage ("stage:before"), or one role ("role:qc"). */
export type Filters = { q: string; role: string; model: string; harness: string }

export const noFilters: Filters = { q: "", role: "", model: "", harness: "" }

export const filtersOn = (f: Filters): boolean => f.q.trim() !== "" || f.role !== "" || f.model !== "" || f.harness !== ""

export function filterRows(rows: UseRow[], f: Filters): UseRow[] {
  const q = f.q.trim().toLowerCase()
  return rows.filter((r) => {
    if (f.role.startsWith("stage:") && stageOf(r.role) !== f.role.slice(6)) return false
    if (f.role.startsWith("role:") && r.role !== f.role.slice(5)) return false
    if (f.model && modelName(r.use) !== f.model) return false
    if (f.harness && r.use.harness !== f.harness) return false
    if (!q) return true
    return [stepLabel(r.role), r.role, modelName(r.use), reasoningName(r.use), r.use.harness].some((t) => t.toLowerCase().includes(q))
  })
}

export type Totals = { runs: number; tokens: number; usd: number; seconds: number }

/** What the roles of each stage used. The seconds add up every run, so parts running side by side count twice; the
 * conversation's own work time counts them once. */
export function stageTotals(roles: RoleCost[]): Record<Stage, Totals> {
  const out: Record<Stage, Totals> = { before: { runs: 0, tokens: 0, usd: 0, seconds: 0 }, build: { runs: 0, tokens: 0, usd: 0, seconds: 0 } }
  for (const r of roles) {
    const t = out[stageOf(r.role)]
    t.runs += r.runs
    t.tokens += r.tokens
    t.usd += r.usd
    t.seconds += r.seconds
  }
  return out
}
