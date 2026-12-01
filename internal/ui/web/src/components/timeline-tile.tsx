import NumberFlow from "@number-flow/react"
import { useEffect, useMemo, useState } from "react"

import type { TimelinePage, TimelineSpan, TimelineWait } from "@/api/types"
import { GanttChart } from "@/components/gantt-chart"
import { Skeleton } from "@/components/optics/skeleton"
import { MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { pollUnlessAway } from "@/lib/away"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import { snapshotNow, spanTokens, waitLabel } from "@/lib/gantt"
import { ownerOf, ownerOrder, owners } from "@/lib/owners"
import { usePage, type Page } from "@/lib/use-page"
import { cn } from "@/lib/utils"

type Metric = "time" | "wait" | "cost" | "tokens" | "tools"

const measure: Record<Exclude<Metric, "wait">, { of: (s: TimelineSpan, now: number) => number; show: (n: number) => string }> = {
  time: { of: (s, now) => Math.max(0, ((s.endMs ?? now) - s.startMs) / 1000), show: formatDuration },
  cost: { of: (s) => s.costUsd, show: formatUsd },
  tokens: { of: spanTokens, show: formatNumber },
  tools: { of: (s) => s.toolCalls, show: formatNumber },
}

const usd = { style: "currency", currency: "USD" } as const

type SplitRow = { key: string; name: string; swatch: string; value: string; share: number; note?: string }

function splitRows(spans: TimelineSpan[], waits: TimelineWait[], metric: Metric, now: number): SplitRow[] {
  if (metric === "wait") {
    const by = new Map<string, number>()
    for (const w of waits) by.set(w.kind, (by.get(w.kind) ?? 0) + Math.max(0, ((w.endMs ?? now) - w.startMs) / 1000))
    const max = Math.max(0, ...by.values())
    return [...by.entries()].sort((a, b) => b[1] - a[1]).map(([kind, s]) => ({ key: kind, name: waitLabel(kind), swatch: "bg-muted-foreground", value: formatDuration(s), share: max > 0 ? s / max : 0 }))
  }
  const m = measure[metric]
  const by = new Map<string, { value: number; failed: number }>()
  for (const s of spans) {
    const o = ownerOf(s.role).id
    const r = by.get(o) ?? { value: 0, failed: 0 }
    r.value += m.of(s, now)
    r.failed += s.toolFailures
    by.set(o, r)
  }
  const max = Math.max(0, ...[...by.values()].map((r) => r.value))
  return ownerOrder.flatMap((o) => {
    const r = by.get(o)
    if (!r || r.value <= 0) return []
    const note = metric === "tools" && r.failed > 0 ? `${formatNumber(r.failed)} failed` : undefined
    return [{ key: o, name: owners[o].name, swatch: owners[o].bg, value: m.show(r.value), share: max > 0 ? r.value / max : 0, note }]
  })
}

/** The chosen measure split by team member (or, for waiting, by what was waited for), as rows whose background
 * shows each one's share. */
function Split({ rows }: { rows: SplitRow[] }) {
  if (rows.length === 0) return null
  return (
    <ul aria-label="Breakdown" className="grid gap-1 sm:grid-cols-2">
      {rows.map((r) => (
        <li key={r.key} className="relative flex items-center justify-between gap-3 overflow-hidden rounded-md px-2.5 py-1.5 text-sm">
          <span aria-hidden className={cn("absolute inset-y-0 left-0 opacity-15", r.swatch)} style={{ width: `${r.share * 100}%` }} />
          <span className="relative inline-flex items-center gap-2">
            <span aria-hidden className={cn("size-2 rounded-full", r.swatch)} />
            {r.name}
          </span>
          <span className="relative tabular-nums">
            {r.value}
            {r.note && <span className="text-muted-foreground"> · {r.note}</span>}
          </span>
        </li>
      ))}
    </ul>
  )
}

export type ConversationCost = { usd: number; forecast?: number; unpriced: boolean }

/** Time, waiting, cost, tokens and tool calls in one row of equal cells; pick a measure to see it by team member.
 * `cost` is the conversation's own priced total, its forecast while the build is going, and whether the tools report
 * cost at all; without it the cost is the sum of the sessions. */
export function TimelineSummary({ page, cost }: { page: TimelinePage; cost?: ConversationCost }) {
  const [metric, setMetric] = useState<Metric>("time")
  const t = page.totals
  const tokens = t.tokensIn + t.tokensOut + t.cacheRead + t.cacheWrite
  const now = snapshotNow(page.asOfMs, Date.now())
  const rows = useMemo(() => splitRows(page.spans, page.waits, metric, now), [page.spans, page.waits, metric, now])
  const pick = (m: Metric) => ({ selected: metric === m, onSelect: () => setMetric(m) })
  return (
    <div className="space-y-3">
      <MetricRow label="Measure" tabs className="@4xl/main:grid-cols-5">
        <MetricCell label="Agent time" value={formatDuration(t.seconds)} hint={`${formatNumber(t.spans)} session${t.spans === 1 ? "" : "s"}`} {...pick("time")} />
        <MetricCell label="Waiting on people" value={formatDuration(t.waitSeconds)} hint={page.waits.length === 0 ? "No waits" : `${formatNumber(page.waits.length)} wait${page.waits.length === 1 ? "" : "s"}`} {...pick("wait")} />
        <MetricCell
          label="Cost"
          value={cost?.unpriced ? "–" : <NumberFlow value={cost?.usd ?? t.costUsd} locales="en-US" format={usd} />}
          hint={cost?.unpriced ? "Not reported" : cost?.forecast !== undefined && cost.forecast > cost.usd ? `of about ${formatUsd(cost.forecast)}` : undefined}
          {...pick("cost")}
        />
        <MetricCell label="Tokens" value={<NumberFlow value={tokens} locales="en-US" />} hint={`${formatNumber(t.cacheRead)} from cache`} {...pick("tokens")} />
        <MetricCell label="Tool calls" value={<NumberFlow value={t.toolCalls} locales="en-US" />} hint={t.toolFailures > 0 ? `${formatNumber(t.toolFailures)} failed` : "None failed"} {...pick("tools")} />
      </MetricRow>
      <Split rows={rows} />
    </div>
  )
}

/** The agent timeline of a page that already holds the timeline: totals above the Gantt chart. It is refreshed every
 * ten seconds, as often as the overview itself, while a session is still running or the page says the conversation
 * is working. */
export function TimelineView({ page, working = false, cost, className }: { page: Page<TimelinePage>; working?: boolean; cost?: ConversationCost; className?: string }) {
  const live = working || page.data?.running === true
  const refetch = page.refetch
  useEffect(() => {
    if (!live) return
    return pollUnlessAway(refetch, 10_000)
  }, [live, refetch])

  return (
    <Tile id="timeline" title="Timeline" className={className}>
      {page.data === null ? (
        page.error ? (
          <p className="text-muted-foreground text-sm" role="status">
            The timeline could not be loaded: {page.error.message}
          </p>
        ) : (
          <Skeleton className="h-40 w-full" />
        )
      ) : page.data.spans.length === 0 && page.data.waits.length === 0 ? (
        <p className="text-muted-foreground text-sm">No agent has started yet.</p>
      ) : (
        <>
          <TimelineSummary page={page.data} cost={cost} />
          <GanttChart page={page.data} />
        </>
      )}
    </Tile>
  )
}

/** The conversation's agent timeline, loading its own data. */
export function TimelineTile({ id, className }: { id: string; className?: string }) {
  const page = usePage<TimelinePage>(`/api/c/${id}/timeline`, 10_000)
  return <TimelineView page={page} className={className} />
}
