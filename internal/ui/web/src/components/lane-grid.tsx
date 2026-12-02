import { CaretDown, CaretUp, CaretUpDown, CheckCircle, FlagCheckered, WarningCircle } from "@phosphor-icons/react"
import { useMemo, useState, type CSSProperties, type ReactNode } from "react"

import type { CellRun, Lane, OpenFinding, RoleCost, StepCell } from "@/api/types"
import { harnessLabel } from "@/components/agent-tile"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { CellIcon, StateChip, cellMeta } from "@/components/status"
import { ClampText, Meter, SearchInput } from "@/components/ui-kit"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import { defaultSort, filterRows, filtersOn, firstDirection, modelName, noFilters, reasoningName, rowCost, sortRows, splitUseRows, toUseRows, type Filters, type Sort, type SortKey, type UseRow } from "@/lib/model-use"
import { ownerOf, ownerOrder, owners as team, type Owner } from "@/lib/owners"
import { cn } from "@/lib/utils"
import { SectorDot, SectorTrack } from "@/components/sector-track"
import { StepHead, StepLabel } from "@/components/step-name"
import { stepLabel } from "@/lib/steps"

const legend: StepCell[] = ["done", "running", "sent-back", "stopped", ""]

/** The key to a track of cells. `dots` draws them as sectors, as the phone layout does, instead of icons. */
export function CellLegend({ dots, className }: { dots?: boolean; className?: string }) {
  return (
    <ul className={cn("text-muted-foreground flex flex-wrap gap-x-5 gap-y-1 text-xs", className)} aria-label="Legend">
      {legend.map((c) => (
        <li key={c || "none"} className="inline-flex items-center gap-1.5">
          {dots ? (
            <span aria-hidden className="grid size-4 place-items-center">
              <SectorDot cell={c} />
            </span>
          ) : (
            <CellIcon cell={c} className="size-4" />
          )}
          {cellMeta[c].label}
        </li>
      ))}
      <li className="inline-flex items-center gap-1.5">
        <span aria-hidden className="text-foreground/70 text-[0.6875rem] font-medium tabular-nums">
          ×3
        </span>
        Attempts
      </li>
    </ul>
  )
}

const needsPerson = new Set(["Waiting for your OK", "Stuck: needs you"])
const merged = new Set(["Ready to try on the test site", "Live"])

/** The part's work is merged into the test site (or live); the deploy dry run may still follow. */
export const isMerged = (l: Pick<Lane, "state">): boolean => merged.has(l.state)

/** A part reaches its goal when it is merged into the test site (or live) and every step of its track is done: the
 * deploy dry run still follows the merge, so a merged part with a step left is on its way, not there. */
export const reachedGoal = (l: Pick<Lane, "state" | "cells">): boolean => isMerged(l) && (l.state === "Live" || l.cells.every((c) => c === "done"))

const times = (n: number) => (n === 1 ? "once" : n === 2 ? "twice" : `${n} times`)
const attemptsOf = (run: CellRun | undefined) => run?.attempts ?? 0

/** Where the part is on its track: the running step, the step it stopped on, or the step after the last one done. -1 before it starts. */
export function trackPosition(cells: StepCell[], runs: CellRun[] | undefined): number {
  const running = cells.lastIndexOf("running")
  if (running >= 0) return running
  const stopped = cells.lastIndexOf("stopped")
  if (stopped >= 0) return stopped
  const done = cells.lastIndexOf("done")
  if (done >= 0) return Math.min(done + 1, cells.length - 1)
  return cells.findIndex((c, i) => c !== "" || attemptsOf(runs?.[i]) > 0)
}

/** "Build: done after 3 attempts, sent back twice by Tests" */
export function cellSentence(step: string, cell: StepCell, run: CellRun | undefined): string {
  const n = attemptsOf(run)
  const more = n > 1
  let state: string
  switch (cell) {
    case "done":
      state = more ? `done after ${n} attempts` : "done"
      break
    case "running":
      state = more ? `running, attempt ${n}` : "running"
      break
    case "sent-back":
      state = more ? `sent the part back on attempt ${n}` : "sent the part back"
      break
    case "stopped":
      state = more ? `stopped on attempt ${n}` : "stopped"
      break
    default:
      state = n > 0 ? "waiting to run again" : "not reached"
  }
  const back = run?.sentBack ?? 0
  const by = (run?.sentBackBy ?? []).map(stepLabel)
  const sent = back > 0 ? `, sent back ${times(back)}${by.length > 0 ? ` by ${by.join(" and ")}` : ""}` : ""
  return `${stepLabel(step)}: ${state}${sent}`
}

type Edge = "kerb" | "kerb-danger" | null

/**
 * The racing line is one gradient across the whole driven path, cut into the half-cells it crosses so it reads as a single line.
 * `half` counts half-cells along the row (the right half of step 0 is 0); `position` is the cell the line ends on.
 */
function lineSlice(half: number, position: number): CSSProperties {
  const halves = 2 * position
  return { backgroundSize: `${halves * 100}% 100%`, backgroundPosition: `${halves === 1 ? 0 : (half / (halves - 1)) * 100}% 0` }
}

function cellEdge(cell: StepCell, here: boolean, waitingOnPerson: boolean): Edge {
  if (cell === "stopped") return "kerb-danger"
  if (waitingOnPerson && (here || cell === "sent-back")) return "kerb"
  return null
}

/** The track through one cell: the line in from the left and out to the right, driven or not yet reached. */
function Track({ i, count, position }: { i: number; count: number; position: number }) {
  return (
    <>
      {i > 0 && <span aria-hidden className={cn("absolute top-1/2 right-1/2 left-0 -translate-y-1/2", i <= position ? "racing-line h-0.5" : "track-dots h-1")} style={i <= position ? lineSlice(2 * i - 1, position) : undefined} />}
      {i < count - 1 && <span aria-hidden className={cn("absolute top-1/2 right-0 left-1/2 -translate-y-1/2", i + 1 <= position ? "racing-line h-0.5" : "track-dots h-1")} style={i + 1 <= position ? lineSlice(2 * i, position) : undefined} />}
    </>
  )
}

function Cell({ label, edge, children, badge }: { label: string; edge?: Edge; children: ReactNode; badge?: ReactNode }) {
  return (
    <div className="relative z-10 flex justify-center py-2.5">
      <Tooltip>
        <TooltipTrigger render={<span role="img" aria-label={label} className="relative inline-grid size-8 place-items-center" tabIndex={0} />}>
          <span className={cn("inline-grid place-items-center rounded-md p-[2px]", edge)}>
            <span className="bg-card inline-grid size-7 place-items-center rounded-[5px]">{children}</span>
          </span>
          {badge}
        </TooltipTrigger>
        <TooltipContent>{label}</TooltipContent>
      </Tooltip>
    </div>
  )
}

function StepCellView({ step, i, count, cell, run, position, lane }: { step: string; i: number; count: number; cell: StepCell; run: CellRun | undefined; position: number; lane: Lane }) {
  const attempts = attemptsOf(run)
  return (
    <td className="relative p-0 text-center">
      <Track i={i} count={count} position={position} />
      <Cell
        label={cellSentence(step, cell, run)}
        edge={cellEdge(cell, i === position, needsPerson.has(lane.state))}
        badge={
          attempts > 1 && (
            <span aria-hidden className={cn("bg-card absolute -top-1 -right-1.5 rounded px-0.5 text-[0.625rem] leading-tight font-medium tabular-nums", (run?.sentBack ?? 0) > 0 ? "text-warning" : "text-muted-foreground")}>
              ×{attempts}
            </span>
          )
        }
      >
        <CellIcon cell={cell} />
      </Cell>
    </td>
  )
}

/** The last cell of every track: the part merged into the test site. Reached, it is the chequered flag. */
function GoalCell({ i, count, position, reached }: { i: number; count: number; position: number; reached: boolean }) {
  return (
    <td className="relative p-0 text-center">
      <Track i={i} count={count} position={position} />
      <Cell label={reached ? "Goal reached: merged into the test site" : "Goal: not reached yet"}>
        <FlagCheckered aria-hidden weight={reached ? "fill" : "regular"} className={cn("size-4", reached ? "text-foreground" : "text-muted-foreground opacity-60")} />
      </Cell>
    </td>
  )
}

/** Consecutive steps that belong to the same team member, so each member is named once above their steps. */
function ownerGroups(steps: string[]): { owner: Owner; span: number }[] {
  const groups: { owner: Owner; span: number }[] = []
  for (const s of steps) {
    const owner = ownerOf(s)
    const last = groups.at(-1)
    if (last && last.owner.id === owner.id) last.span++
    else groups.push({ owner, span: 1 })
  }
  return groups
}

/** The parts matrix: every part a row, every step a column, the racing line across each row. A page too narrow for the columns lists each part with its steps as a compact track instead. */
export function LaneGrid({ steps, lanes }: { steps: string[]; lanes: Lane[] }) {
  if (lanes.length === 0) return <p className="text-muted-foreground text-sm">No parts yet.</p>
  const count = steps.length + 1
  return (
    <div className="space-y-3">
      <div role="region" aria-label="Parts by step" tabIndex={0} className="focus-visible:ring-ring/50 overflow-x-auto rounded-lg border outline-none focus-visible:ring-2 @max-2xl/main:hidden">
        <table className="w-full border-collapse text-sm">
          <thead className="bg-muted/50 text-muted-foreground text-xs">
            <tr>
              <th scope="col" rowSpan={2} className="px-3 py-2 text-left align-bottom font-medium">
                Part
              </th>
              {ownerGroups(steps).map((g, i) => (
                <th key={`${g.owner.id}-${i}`} scope="colgroup" colSpan={g.span} className="px-2 pt-2 text-center font-medium">
                  <span aria-hidden className={cn("mx-1 block h-0.5 rounded-full", g.owner.bg)} />
                  <span className={cn("mt-1 block text-[0.6875rem] whitespace-nowrap", g.owner.text)}>{g.owner.name}</span>
                </th>
              ))}
              <th aria-hidden />
            </tr>
            <tr>
              {steps.map((s) => (
                <th key={s} scope="col" className="px-2 pt-1.5 pb-2 text-center font-medium">
                  <StepHead id={s} />
                </th>
              ))}
              <th scope="col" className="px-2 pt-1.5 pb-2 text-center font-medium">
                <span className="inline-flex flex-col items-center gap-1 px-1 text-[0.6875rem] leading-none whitespace-nowrap">
                  <FlagCheckered className="size-4" aria-hidden />
                  Goal
                </span>
              </th>
            </tr>
          </thead>
          <tbody>
            {lanes.map((l) => {
              const reached = reachedGoal(l)
              const position = reached ? count - 1 : trackPosition(l.cells, l.runs)
              return (
                <tr key={l.lane} className="border-t">
                  <th scope="row" className="min-w-52 px-3 py-2.5 text-left font-normal">
                    <span className="block font-medium text-balance">{l.title}</span>
                    <span className="text-muted-foreground flex items-center gap-2 text-xs">
                      <span className="font-mono">{l.lane}</span>
                      {!reached && <StateChip state={l.state} className="px-1.5 py-0 text-[0.6875rem]" />}
                    </span>
                  </th>
                  {steps.map((s, i) => (
                    <StepCellView key={s} step={s} i={i} count={count} cell={l.cells[i] ?? ""} run={l.runs?.[i]} position={position} lane={l} />
                  ))}
                  <GoalCell i={count - 1} count={count} position={position} reached={reached} />
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      <ul aria-label="Parts by step" className="divide-y rounded-lg border @2xl/main:hidden">
        {lanes.map((l) => (
          <li key={l.lane} className="space-y-2.5 px-3 py-2.5">
            <div className="min-w-0">
              <p className="text-sm leading-snug font-medium break-words">{l.title}</p>
              <p className="text-muted-foreground mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
                <span className="font-mono">{l.lane}</span>
                {!reachedGoal(l) && <StateChip state={l.state} className="px-1.5 py-0 text-[0.6875rem]" />}
              </p>
            </div>
            <SectorTrack steps={steps} cells={l.cells} runs={l.runs} className="mt-3" />
          </li>
        ))}
      </ul>
      <CellLegend className="@max-2xl/main:hidden" />
      <CellLegend dots className="@2xl/main:hidden" />
    </div>
  )
}

type Column = { key: SortKey; label: string; align?: "right"; width: string }

/** One set of widths for both tables, so Scripted checks lines up under Models: Role, Work, Runs and Time sit in the same place. */
const columns: Column[] = [
  { key: "owner", label: "Role", width: "14%" },
  { key: "role", label: "Work", width: "12%" },
  { key: "model", label: "Model", width: "17%" },
  { key: "reasoning", label: "Reasoning", width: "11%" },
  { key: "runs", label: "Runs", align: "right", width: "7%" },
  { key: "tokens", label: "Tokens", align: "right", width: "11%" },
  { key: "time", label: "Time", align: "right", width: "8%" },
  { key: "cost", label: "Cost", width: "20%" },
]

/** Fixed layout with the shared widths; below @2xl the rows stack and the widths no longer apply. */
const useTable = "w-full text-sm tabular-nums @2xl/main:min-w-[56rem] @2xl/main:table-fixed"

function UseCols() {
  return (
    <colgroup className="@max-2xl/main:hidden">
      {columns.map((c) => (
        <col key={c.key} style={{ width: c.width }} />
      ))}
    </colgroup>
  )
}

function SortHead({ col, sort, onSort }: { col: Column; sort: Sort; onSort: (key: SortKey) => void }) {
  const on = sort.key === col.key
  const Caret = !on ? CaretUpDown : sort.dir === "asc" ? CaretUp : CaretDown
  return (
    <th scope="col" aria-sort={on ? (sort.dir === "asc" ? "ascending" : "descending") : "none"} className="px-1 py-1 font-medium">
      <button
        type="button"
        onClick={() => onSort(col.key)}
        className={cn(
          "hover:text-foreground focus-visible:ring-ring/50 inline-flex w-full items-center gap-1 rounded px-2 py-1 outline-none focus-visible:ring-2",
          col.align === "right" && "justify-end",
          on && "text-foreground",
        )}
      >
        {col.label}
        <Caret className={cn("size-3 shrink-0", !on && "opacity-50")} weight={on ? "bold" : "regular"} aria-hidden />
      </button>
    </th>
  )
}

function FilterSelect({ label, value, onChange, items }: { label: string; value: string; onChange: (v: string) => void; items: { value: string; label: string }[] }) {
  return (
    <Select value={value} onValueChange={(v) => onChange(String(v))} items={items}>
      <SelectTrigger aria-label={label} className="w-full sm:w-48">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {items.map((i) => (
          <SelectItem key={i.value} value={i.value}>
            {i.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

/** A team member's name with their colour. */
export function OwnerName({ id, className }: { id: string; className?: string }) {
  const o = ownerOf(id)
  return (
    <span className={cn("inline-flex items-center gap-2", className)}>
      <span aria-hidden className={cn("size-2 shrink-0 rounded-full", o.bg)} />
      {o.name}
    </span>
  )
}

/** Every model each role used, by team member in the order the team works. Sort by any column and narrow by role,
 * model and harness. Rows group under their team member only while sorted by role. Steps the factory ran itself
 * have no model, tokens or cost: they sit apart under "Scripted checks" with their runs and time. */
export function ModelUseTable({ roles, label = "Models" }: { roles: RoleCost[]; label?: string }) {
  const [sort, setSort] = useState<Sort>(defaultSort)
  const [filters, setFilters] = useState<Filters>(noFilters)
  const { models: all, scripts: allScripts } = useMemo(() => splitUseRows(toUseRows(roles)), [roles])
  const rows = useMemo(() => sortRows(filterRows(all, filters), sort), [all, filters, sort])
  const scripts = useMemo(() => sortRows(filterRows(allScripts, filters), scriptSort), [allScripts, filters])
  const max = Math.max(1, ...all.map(rowCost))
  const choices = useMemo(() => {
    const present = new Set([...all, ...allScripts].map((r) => ownerOf(r.role).id))
    const models = [...new Set(all.map((r) => modelName(r.use)))].sort()
    const harnesses = [...new Set(all.map((r) => r.use.harness).filter(Boolean))].sort()
    return {
      role: [{ value: "", label: "All roles" }, ...ownerOrder.filter((o) => present.has(o)).map((o) => ({ value: `owner:${o}`, label: team[o].name }))],
      model: [{ value: "", label: "All models" }, ...models.map((m) => ({ value: m, label: m }))],
      harness: [{ value: "", label: "All harnesses" }, ...harnesses.map((h) => ({ value: h, label: harnessLabel(h) }))],
    }
  }, [all, allScripts])
  if (all.length === 0 && allScripts.length === 0) return <p className="text-muted-foreground text-sm">No spend yet.</p>
  const set = (patch: Partial<Filters>) => setFilters((f) => ({ ...f, ...patch }))
  const onSort = (key: SortKey) => setSort((s) => (s.key === key ? { key, dir: s.dir === "asc" ? "desc" : "asc" } : { key, dir: firstDirection(key) }))
  const grouped = sort.key === "owner"
  return (
    <div className="space-y-3">
      <div role="search" aria-label={`Filter ${label.toLowerCase()}`} className="flex flex-wrap items-center gap-2">
        <SearchInput value={filters.q} onChange={(q) => set({ q })} label="Search roles and models" placeholder="Search" className="w-full sm:w-48" />
        <FilterSelect label="Role" value={filters.role} onChange={(role) => set({ role })} items={choices.role} />
        {all.length > 0 && <FilterSelect label="Model" value={filters.model} onChange={(model) => set({ model })} items={choices.model} />}
        {choices.harness.length > 2 && <FilterSelect label="Harness" value={filters.harness} onChange={(harness) => set({ harness })} items={choices.harness} />}
        {filtersOn(filters) && (
          <Button variant="ghost" size="sm" onClick={() => setFilters(noFilters)}>
            Clear filters
          </Button>
        )}
        {all.length > 0 && (
          <span className="text-muted-foreground ml-auto text-xs tabular-nums" aria-live="polite">
            {formatNumber(rows.length)} of {formatNumber(all.length)}
          </span>
        )}
      </div>
      {all.length > 0 && (
        <div role="region" aria-label={label} tabIndex={0} className="focus-visible:ring-ring/50 overflow-x-auto rounded-lg border outline-none focus-visible:ring-2">
          <table className={useTable}>
            <UseCols />
            <thead className="@max-2xl/main:hidden">
              <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                {columns.map((c) => (
                  <SortHead key={c.key} col={c} sort={sort} onSort={onSort} />
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.length === 0 && (
                <tr>
                  <td colSpan={columns.length} className="text-muted-foreground px-3 py-6 text-center">
                    No rows match.
                  </td>
                </tr>
              )}
              {rows.map((r, i) => {
                const first = !grouped || ownerOf(r.role).id !== ownerOf(rows[i - 1]?.role ?? "").id
                return (
                  <tr
                    key={`${r.role}|${r.use.harness}|${r.use.model}|${r.use.thinking}`}
                    className={cn(
                      grouped && first && i > 0 && "border-t",
                      "@max-2xl/main:flex @max-2xl/main:flex-wrap @max-2xl/main:items-baseline @max-2xl/main:gap-x-3 @max-2xl/main:gap-y-1 @max-2xl/main:px-3 @max-2xl/main:py-2.5",
                      i > 0 && "@max-2xl/main:border-t",
                    )}
                  >
                    <th scope="row" className={cn("truncate px-3 py-2 text-left font-medium whitespace-nowrap @max-2xl/main:w-full @max-2xl/main:p-0", !first && "@max-2xl/main:hidden")}>
                      {first ? <OwnerName id={r.role} /> : <span className="sr-only">{ownerOf(r.role).name}</span>}
                    </th>
                    <td className="px-3 py-2 whitespace-nowrap @max-2xl/main:p-0">
                      <StepLabel id={r.role} />
                    </td>
                    <td className="truncate px-3 py-2 whitespace-nowrap @max-2xl/main:p-0">{modelName(r.use)}</td>
                    <td className={cn("truncate px-3 py-2 whitespace-nowrap @max-2xl/main:p-0", !r.use.thinking && "text-muted-foreground")}>{reasoningName(r.use)}</td>
                    <td className="px-3 py-2 text-right @max-2xl/main:p-0">
                      <span className="text-muted-foreground @2xl/main:hidden">Runs </span>
                      {formatNumber(r.use.runs)}
                    </td>
                    <td className={cn("px-3 py-2 text-right @max-2xl/main:p-0", r.use.tokens === 0 && "text-muted-foreground")}>
                      <span className="text-muted-foreground @2xl/main:hidden">Tokens </span>
                      {formatNumber(r.use.tokens)}
                    </td>
                    <td className="px-3 py-2 text-right whitespace-nowrap @max-2xl/main:p-0">{formatDuration(r.use.seconds)}</td>
                    <td className="px-3 py-2 @max-2xl/main:w-full @max-2xl/main:p-0">
                      {r.use.usd <= 0 && r.use.tokens > 0 ? (
                        <span className="text-muted-foreground text-xs">Cost not reported</span>
                      ) : (
                        <div className="flex items-center gap-2">
                          <Meter value={r.use.usd} max={max} tone={ownerOf(r.role).bg} className="flex-1" />
                          <span className={cn("w-16 text-right", r.use.usd <= 0 && "text-muted-foreground")}>{formatUsd(r.use.usd)}</span>
                        </div>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
      {scripts.length > 0 && <ScriptedChecks rows={scripts} />}
      {all.length === 0 && scripts.length === 0 && <p className="text-muted-foreground text-sm">No rows match.</p>}
    </div>
  )
}

/** Scripted checks read in the order the team works, then by name. */
const scriptSort: Sort = { key: "owner", dir: "asc" }

/** Steps the factory ran itself, no model behind them: the work, how often it ran and how long it took. */
function ScriptedChecks({ rows }: { rows: UseRow[] }) {
  return (
    <section className="space-y-2">
      <h3 className="text-sm font-medium">Scripted checks</h3>
      <div role="region" aria-label="Scripted checks" tabIndex={0} className="focus-visible:ring-ring/50 overflow-x-auto rounded-lg border outline-none focus-visible:ring-2">
        <table className={useTable}>
          <UseCols />
          <thead className="@max-2xl/main:hidden">
            <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
              {columns.map((c) =>
                c.key === "owner" || c.key === "role" || c.key === "runs" || c.key === "time" ? (
                  <th key={c.key} scope="col" className={cn("px-3 py-2 font-medium", c.align === "right" && "text-right")}>
                    {c.label}
                  </th>
                ) : (
                  <td key={c.key} aria-hidden />
                ),
              )}
            </tr>
          </thead>
          <tbody>
            {rows.map((r, i) => {
              const first = ownerOf(r.role).id !== ownerOf(rows[i - 1]?.role ?? "").id
              return (
                <tr
                  key={r.role}
                  className={cn(
                    first && i > 0 && "border-t",
                    "@max-2xl/main:flex @max-2xl/main:flex-wrap @max-2xl/main:items-baseline @max-2xl/main:gap-x-3 @max-2xl/main:gap-y-1 @max-2xl/main:px-3 @max-2xl/main:py-2.5",
                    i > 0 && "@max-2xl/main:border-t",
                  )}
                >
                  <th scope="row" className={cn("truncate px-3 py-2 text-left font-medium whitespace-nowrap @max-2xl/main:w-full @max-2xl/main:p-0", !first && "@max-2xl/main:hidden")}>
                    {first ? <OwnerName id={r.role} /> : <span className="sr-only">{ownerOf(r.role).name}</span>}
                  </th>
                  <td className="px-3 py-2 whitespace-nowrap @max-2xl/main:p-0">
                    <StepLabel id={r.role} />
                  </td>
                  <td aria-hidden colSpan={2} className="@max-2xl/main:hidden" />
                  <td className="px-3 py-2 text-right @max-2xl/main:ml-auto @max-2xl/main:p-0">
                    <span className="text-muted-foreground @2xl/main:hidden">Runs </span>
                    {formatNumber(r.use.runs)}
                  </td>
                  <td aria-hidden className="@max-2xl/main:hidden" />
                  <td className={cn("px-3 py-2 text-right whitespace-nowrap @max-2xl/main:p-0", r.use.seconds < 1 && "text-muted-foreground")}>{formatDuration(r.use.seconds)}</td>
                  <td aria-hidden className="@max-2xl/main:hidden" />
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </section>
  )
}

export function FindingsList({ findings, empty = "No open findings." }: { findings: OpenFinding[]; empty?: string }) {
  if (findings.length === 0)
    return (
      <p className="text-muted-foreground flex items-center gap-2 text-sm">
        <CheckCircle className="size-4 text-success" weight="fill" aria-hidden /> {empty}
      </p>
    )
  return (
    <ul className="divide-y">
      {findings.map((f, i) => (
        <li key={`${f.lane}-${f.role}-${i}`} className="flex gap-3 py-2.5 first:pt-0 last:pb-0">
          <WarningCircle className={cn("mt-0.5 size-4 shrink-0", f.severity === "blocking" ? "text-danger" : "text-warning")} weight="fill" aria-hidden />
          <div className="min-w-0 text-sm">
            <ClampText text={f.message} title="Finding" lines={3} />
            <p className="text-muted-foreground mt-0.5 flex flex-wrap items-center gap-x-2 text-xs">
              <Badge variant="outline" className="h-4 px-1.5 text-[0.625rem]">{f.severity}</Badge>
              <span>{f.laneTitle || f.lane}</span>
              <StepLabel id={f.step || f.role} />
            </p>
          </div>
        </li>
      ))}
    </ul>
  )
}
