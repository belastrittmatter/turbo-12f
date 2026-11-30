import { ChartBar } from "@phosphor-icons/react"
import { useEffect } from "react"

import type { TimelinePage } from "@/api/types"
import { GanttChart } from "@/components/gantt-chart"
import { Skeleton } from "@/components/optics/skeleton"
import { Tile } from "@/components/ui-kit"
import { pollUnlessAway } from "@/lib/away"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import { usePage, type Page } from "@/lib/use-page"

const info =
  "One bar per agent session, grouped by lane and role and coloured by harness. Hatched bars are time spent waiting on a person. Thin lines join each bar to the one that came next. Hover or focus a bar for its tokens, cost and tool calls; zoom and pan to look closer."

function Figure({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="min-w-24">
      <dt className="text-muted-foreground text-xs">{label}</dt>
      <dd className="text-lg font-semibold tabular-nums">{value}</dd>
      {hint && <p className="text-muted-foreground text-xs">{hint}</p>}
    </div>
  )
}

export function TimelineSummary({ page }: { page: TimelinePage }) {
  const t = page.totals
  const tokens = t.tokensIn + t.tokensOut + t.cacheRead + t.cacheWrite
  return (
    <dl className="flex flex-wrap gap-x-8 gap-y-3">
      <Figure label="Agent time" value={formatDuration(t.seconds)} hint={`${formatNumber(t.spans)} session${t.spans === 1 ? "" : "s"}`} />
      <Figure label="Waiting on people" value={formatDuration(t.waitSeconds)} hint={page.waits.length === 0 ? "No waits" : `${formatNumber(page.waits.length)} wait${page.waits.length === 1 ? "" : "s"}`} />
      <Figure label="Cost" value={formatUsd(t.costUsd)} />
      <Figure label="Tokens" value={formatNumber(tokens)} hint={`${formatNumber(t.cacheRead)} read from cache`} />
      <Figure label="Tool calls" value={formatNumber(t.toolCalls)} hint={t.toolFailures > 0 ? `${formatNumber(t.toolFailures)} failed` : "None failed"} />
    </dl>
  )
}

/** The agent timeline of a page that already holds the timeline: totals above the Gantt chart. It is refreshed every
 * ten seconds, as often as the overview itself, while a session is still running or the page says the conversation
 * is working. */
export function TimelineView({ page, working = false, className }: { page: Page<TimelinePage>; working?: boolean; className?: string }) {
  const live = working || page.data?.running === true
  const refetch = page.refetch
  useEffect(() => {
    if (!live) return
    return pollUnlessAway(refetch, 10_000)
  }, [live, refetch])

  return (
    <Tile id="timeline" title="Agent timeline" info={info} icon={<ChartBar aria-hidden />} className={className}>
      {page.data === null ? (
        page.error ? (
          <p className="text-muted-foreground text-sm" role="status">
            The timeline could not be loaded: {page.error.message}
          </p>
        ) : (
          <Skeleton className="h-40 w-full" />
        )
      ) : page.data.spans.length === 0 && page.data.waits.length === 0 ? (
        <p className="text-muted-foreground text-sm">No agent has finished a session on this conversation yet. Each session shows up here as a bar when it ends.</p>
      ) : (
        <>
          <TimelineSummary page={page.data} />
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
