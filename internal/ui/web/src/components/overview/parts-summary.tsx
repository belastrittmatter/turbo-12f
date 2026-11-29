import { useState } from "react"

import type { OverviewPage } from "@/api/types"
import { Button } from "@/components/optics/button"
import { isReady, STUCK, YOUR_OK } from "@/components/overview/stage"
import { stateInfo, toneClasses } from "@/components/status"
import { Meter } from "@/components/ui-kit"
import { spendForecast } from "@/lib/client-view"
import { formatCost } from "@/lib/cost"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import { cn } from "@/lib/utils"

const rowLimit = 5

function Legend({ lanes }: { lanes: OverviewPage["lanes"] }) {
  const by = new Map<string, number>()
  for (const l of lanes) by.set(l.state, (by.get(l.state) ?? 0) + 1)
  const groups = [...by.entries()].sort((a, b) => stateInfo(a[0]).rank - stateInfo(b[0]).rank)
  return (
    <>
      <div role="img" aria-label={groups.map(([s, n]) => `${n} ${s}`).join(", ")} className="bg-muted flex h-2.5 w-full gap-px overflow-hidden rounded-full">
        {groups.map(([s, n]) => (
          <span key={s} className={cn("h-full", toneClasses[stateInfo(s).tone].bar)} style={{ width: `${(n / lanes.length) * 100}%` }} />
        ))}
      </div>
      <ul className="flex flex-wrap gap-x-5 gap-y-1 text-xs">
        {groups.map(([s, n]) => {
          const info = stateInfo(s)
          return (
            <li key={s} className="inline-flex items-center gap-1.5">
              <info.icon className={cn("size-4", toneClasses[info.tone].text)} weight="bold" aria-hidden />
              <span className="font-medium tabular-nums">{formatNumber(n)}</span>
              <span className="text-muted-foreground">{s.toLowerCase()}</span>
            </li>
          )
        })}
      </ul>
    </>
  )
}

/** Parts that are neither finished nor already asking the person for something above. */
function InProgress({ lanes }: { lanes: OverviewPage["lanes"] }) {
  const [all, setAll] = useState(false)
  const rows = lanes.filter((l) => !isReady(l) && l.state !== STUCK && l.state !== YOUR_OK).sort((a, b) => stateInfo(a.state).rank - stateInfo(b.state).rank)
  if (rows.length === 0) return null
  const shown = all ? rows : rows.slice(0, rowLimit)
  return (
    <div>
      <ul className="divide-y">
        {shown.map((l) => {
          const info = stateInfo(l.state)
          return (
            <li key={l.lane} className="flex items-center justify-between gap-4 py-2 text-sm first:pt-0">
              <span title={l.title} className="min-w-0 truncate">
                {l.title}
              </span>
              <span className={cn("inline-flex shrink-0 items-center gap-1.5 text-xs font-medium", toneClasses[info.tone].text)}>
                <info.icon className="size-4" weight="bold" aria-hidden />
                {l.state}
              </span>
            </li>
          )
        })}
      </ul>
      {rows.length > rowLimit && (
        <Button variant="ghost" size="sm" className="mt-1 -ml-2" onClick={() => setAll((v) => !v)}>
          {all ? "Show fewer" : `Show ${rows.length - rowLimit} more`}
        </Button>
      )}
    </div>
  )
}

/**
 * How much of the work is done: parts by state, requirements met and, in the simple view, what it has cost.
 * Parts that wait for a person are not listed here; they are above, with their buttons.
 */
export function PartsSummary({ d, detailed, spend }: { d: OverviewPage; detailed: boolean; spend: boolean }) {
  const total = d.lanes.length
  const ready = d.lanes.filter(isReady).length
  const o = d.outcomes
  if (total === 0 && o.criteriaTotal === 0) return null
  const forecast = spendForecast(d.spend, o.tasksReady, o.tasksTotal, d.costSource !== "unreported")
  return (
    <section aria-labelledby="parts-title" className="bg-card grid grid-cols-1 gap-x-8 gap-y-5 rounded-xl border p-4 shadow-xs md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] md:p-5">
      <div className="grid min-w-0 grid-cols-1 content-start gap-3">
        <div className="flex items-baseline justify-between gap-3">
          <h2 id="parts-title" className="text-sm font-medium">
            Parts
          </h2>
          <p className="text-sm tabular-nums">
            <span className="font-semibold">{formatNumber(ready)}</span> <span className="text-muted-foreground">of {formatNumber(total)} ready</span>
          </p>
        </div>
        {total > 0 ? (
          <>
            <Legend lanes={d.lanes} />
            {!detailed && <InProgress lanes={d.lanes} />}
          </>
        ) : (
          <p className="text-muted-foreground text-sm">The plan has no parts yet.</p>
        )}
      </div>
      <div className="grid min-w-0 grid-cols-1 content-start gap-5 md:border-l md:pl-8">
        {o.criteriaTotal > 0 && (
          <div className="grid gap-2">
            <p className="text-muted-foreground text-sm">Requirements met</p>
            <p className="text-2xl leading-none font-semibold tabular-nums">
              {formatNumber(o.criteriaMet)}
              <span className="text-muted-foreground ml-1.5 text-sm font-normal">of {formatNumber(o.criteriaTotal)}</span>
            </p>
            <Meter value={o.criteriaMet} max={o.criteriaTotal} tone="bg-success" />
          </div>
        )}
        {spend && (
          <div className="grid gap-1">
            <p className="text-muted-foreground text-sm">Spent so far</p>
            <p className="text-2xl leading-none font-semibold tabular-nums">
              {formatCost(d.spend.usd, d.costSource)}
              {forecast && <span className="text-muted-foreground ml-1.5 text-sm font-normal">of about {formatUsd(forecast.expected)}</span>}
            </p>
            <p className="text-muted-foreground text-xs">
              {d.costSource === "unreported" ? "The tools that did this work do not report what it cost. " : ""}
              {formatDuration(d.spend.seconds)} of work.
            </p>
          </div>
        )}
      </div>
    </section>
  )
}
