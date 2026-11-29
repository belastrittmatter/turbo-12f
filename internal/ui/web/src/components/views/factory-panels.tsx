import { CheckCircle, WarningCircle, XCircle } from "@phosphor-icons/react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import type { BoardPage, MetricGroup, SloppinessMetric, TimelineSpan } from "@/api/types"
import { Meter } from "@/components/ui-kit"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import type { Page } from "@/lib/use-page"
import { stepLabel } from "@/lib/steps"

/** Shows a panel's data, or says plainly why it is not there, without taking the rest of the page down with it. */
export function PanelState<T>({ page, children }: { page: Page<T>; children: (data: T) => ReactNode }) {
  if (page.data) return <>{children(page.data)}</>
  if (page.error) return <p className="text-muted-foreground text-sm">These numbers are not available right now: {page.error.message}</p>
  return <p className="text-muted-foreground text-sm">Loading numbers…</p>
}

export function failureRate(calls: number, failures: number): number {
  return calls > 0 ? failures / calls : 0
}

function rateTone(rate: number): string {
  return rate >= 0.25 ? "bg-red-500" : rate >= 0.1 ? "bg-amber-500" : "bg-emerald-500"
}

/** One row per harness, model or role: how much it ran, how often its tool calls failed, and what it cost. */
export function HealthTable({ groups, label, empty, format, compact = false }: { groups: MetricGroup[]; label: string; empty: string; format?: (key: string) => string; compact?: boolean }) {
  if (groups.length === 0) return <p className="text-muted-foreground text-sm">{empty}</p>
  const sorted = [...groups].sort((a, b) => b.costUsd - a.costUsd || b.spans - a.spans)
  return (
    <div className="overflow-x-auto">
      <table className="w-full text-sm tabular-nums">
        <caption className="sr-only">{label}</caption>
        <thead>
          <tr className="text-muted-foreground text-left text-xs">
            <th scope="col" className="py-1.5 pr-3 font-medium">{label}</th>
            <th scope="col" className="px-3 py-1.5 text-right font-medium">Runs</th>
            <th scope="col" className="w-32 px-3 py-1.5 font-medium">Tool failures</th>
            {!compact && <th scope="col" className="px-3 py-1.5 text-right font-medium">Time</th>}
            {!compact && <th scope="col" className="py-1.5 pl-3 text-right font-medium">Cost</th>}
          </tr>
        </thead>
        <tbody className="divide-y">
          {sorted.map((g) => {
            const rate = failureRate(g.toolCalls, g.toolFailures)
            return (
              <tr key={g.key}>
                <th scope="row" className="max-w-56 truncate py-2 pr-3 text-left font-medium" title={g.key}>
                  {format ? format(g.key) : g.key || "Unknown"}
                </th>
                <td className="px-3 py-2 text-right">{formatNumber(g.spans)}</td>
                <td className="px-3 py-2">
                  <div className="space-y-1">
                    <Meter value={g.toolFailures} max={Math.max(1, g.toolCalls)} tone={rateTone(rate)} />
                    <p className="text-muted-foreground text-xs">
                      {formatNumber(g.toolFailures)} of {formatNumber(g.toolCalls)}
                    </p>
                  </div>
                </td>
                {!compact && <td className="px-3 py-2 text-right">{formatDuration(g.seconds)}</td>}
                {!compact && <td className="py-2 pl-3 text-right">{formatUsd(g.costUsd)}</td>}
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

export function roleName(key: string): string {
  return key ? stepLabel(key) : "Unknown"
}

/** One line on how many quality measures are over their limit, pointing at the monitor that owns the detail. */
export function SloppinessPointer({ metrics, to }: { metrics: SloppinessMetric[]; to: string }) {
  const hot = metrics.filter((m) => m.breaches > 0)
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      {hot.length === 0 ? (
        <p className="text-muted-foreground flex items-center gap-2 text-sm">
          <CheckCircle className="size-4 text-emerald-500" weight="fill" aria-hidden />
          No quality measure is over its limit.
        </p>
      ) : (
        <p className="text-sm text-pretty">
          <span className="font-medium tabular-nums">{formatNumber(hot.length)}</span> {hot.length === 1 ? "measure is" : "measures are"} over {hot.length === 1 ? "its" : "their"} limit: {hot.slice(0, 3).map((m) => m.title).join(", ")}
          {hot.length > 3 ? ` and ${formatNumber(hot.length - 3)} more` : ""}.
        </p>
      )}
      <Link to={to} className="text-sm underline underline-offset-2">
        Open the sloppiness monitor
      </Link>
    </div>
  )
}

export function failingSpans(spans: TimelineSpan[]): TimelineSpan[] {
  return spans.filter((s) => s.toolFailures > 0 || s.error !== "")
}

export function FailingSpans({ spans, none }: { spans: TimelineSpan[]; none: string }) {
  const bad = failingSpans(spans)
  if (bad.length === 0) {
    return (
      <p className="text-muted-foreground flex items-center gap-2 text-sm">
        <CheckCircle className="size-4 text-emerald-500" weight="fill" aria-hidden />
        {none}
      </p>
    )
  }
  return (
    <ul className="divide-y">
      {bad.slice(0, 8).map((s) => (
        <li key={s.id} className="flex items-start gap-3 py-2 first:pt-0 last:pb-0">
          <XCircle className="text-danger mt-0.5 size-4 shrink-0" weight="fill" aria-hidden />
          <div className="min-w-0 flex-1">
            <p className="text-sm font-medium">
              {roleName(s.role)} <span className="text-muted-foreground font-normal">on {s.lane || "the whole job"}</span>
            </p>
            <p className="text-muted-foreground line-clamp-2 text-xs text-pretty">{s.error || `${formatNumber(s.toolFailures)} of ${formatNumber(s.toolCalls)} tool calls failed.`}</p>
          </div>
          <span className="text-muted-foreground shrink-0 text-xs">{s.harness}/{s.model}</span>
        </li>
      ))}
      {bad.length > 8 && <li className="text-muted-foreground pt-2 text-xs">and {formatNumber(bad.length - 8)} more</li>}
    </ul>
  )
}

export function BoardSummary({ board, boardPath }: { board: BoardPage; boardPath: string }) {
  const unassigned = board.columns.flatMap((c) => (c.id === "done" ? [] : c.cards)).filter((c) => c.assignee === "").length
  const shaky = board.columns.filter((c) => c.id === "implement" || c.id === "verify").flatMap((c) => c.cards).filter((c) => c.confidence <= 2)
  const broken = board.columns.flatMap((c) => c.cards).filter((c) => c.syncError)
  return (
    <div className="space-y-3">
      <ul className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {board.columns.map((c) => (
          <li key={c.id} className="rounded-lg border px-3 py-2">
            <p className="text-muted-foreground text-xs">{c.name}</p>
            <p className="text-2xl font-semibold tabular-nums">{formatNumber(c.cards.length)}</p>
          </li>
        ))}
      </ul>
      <ul className="text-muted-foreground space-y-1 text-sm">
        <li>{unassigned === 0 ? "Every open issue has someone on it." : `${formatNumber(unassigned)} open ${unassigned === 1 ? "issue has" : "issues have"} nobody on ${unassigned === 1 ? "it" : "them"}.`}</li>
        <li>{shaky.length === 0 ? "No issue in progress is shaky." : `${formatNumber(shaky.length)} in progress ${shaky.length === 1 ? "is" : "are"} low on confidence: ${shaky.slice(0, 2).map((c) => c.title).join(", ")}.`}</li>
        {broken.length > 0 && <li className="text-danger flex items-center gap-1.5"><WarningCircle className="size-4" aria-hidden /> {formatNumber(broken.length)} could not sync with GitHub.</li>}
      </ul>
      <Link to={boardPath} className="text-sm underline underline-offset-2">Open the board</Link>
    </div>
  )
}
