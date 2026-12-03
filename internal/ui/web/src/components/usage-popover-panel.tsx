import { ArrowsOutSimple } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import type { ScorecardPage } from "@/api/types"
import { formatTransfer, transferTone } from "@/components/account/usage-sections"
import { compactNumber, DaysChart, type DayKey } from "@/components/charts"
import { buttonVariants } from "@/components/optics/button"
import { PopoverTitle } from "@/components/optics/popover"
import { Loaded, PageSkeleton } from "@/components/page"
import { toneClasses } from "@/components/status"
import { modelLabel } from "@/components/telemetry/model-label"
import { plural } from "@/components/telemetry/section"
import { windowLabel, windows } from "@/components/telemetry/window-switch"
import { Meter } from "@/components/ui-kit"
import { formatDay, formatNumber, formatPercent, formatUsd } from "@/lib/format"
import { ownerOf } from "@/lib/owners"
import { stepLabel } from "@/lib/steps"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"

const MAX_ROWS = 3

const measures: { key: DayKey; label: string; ariaLabel?: string }[] = [
  { key: "tokens", label: "Tokens" },
  { key: "usd", label: "Cost" },
  { key: "requests", label: "Conv.", ariaLabel: "Conversations" },
]

const shortDay = (seconds: number) => formatDay(new Date(seconds * 1000).toISOString().slice(0, 10))

function PopoverSummary({
  d,
  days,
  metric,
  setMetric,
}: {
  d: ScorecardPage
  days: number
  metric: DayKey
  setMetric: (m: DayKey) => void
}) {
  const runs = d.totalRuns ?? d.roles.reduce((sum, r) => sum + r.runs, 0)
  const passed = d.roles.reduce((sum, r) => sum + r.passed, 0)
  const failed = d.roles.reduce((sum, r) => sum + r.failed, 0)

  const db = d.database
  const meterTone = db?.level === "critical" ? "bg-danger" : db?.level === "warn" ? "bg-warning" : "bg-info"
  const dbPct = db && db.monthLimitBytes > 0 ? Math.min(100, Math.round((db.monthBytes / db.monthLimitBytes) * 100)) : null

  const modelRows = (d.models ?? [])
    .filter((m) => m.tokens > 0 || m.usd > 0)
    .map((m) => ({
      key: `${m.harness}/${m.model}/${m.thinking}`,
      label: modelLabel(m),
      tokens: m.tokens,
      usd: m.usd,
      runs: m.runs,
    }))
  const byTokens = modelRows.some((r) => r.tokens > 0)
  const modelWeight = (r: (typeof modelRows)[number]) => (byTokens ? r.tokens : r.runs)
  const rankedModels = modelRows.toSorted((a, b) => modelWeight(b) - modelWeight(a))
  const shownModels = rankedModels.slice(0, MAX_ROWS)
  const topModelWeight = Math.max(1, ...shownModels.map(modelWeight))

  const rankedRoles = d.roles.toSorted((a, b) => b.runs - a.runs)
  const shownRoles = rankedRoles.slice(0, MAX_ROWS)
  const topRoleRuns = Math.max(1, ...shownRoles.map((r) => r.runs))
  const measureMeta = measures.find((m) => m.key === metric)

  return (
    <div className="divide-y divide-border">
      {/* Window KPIs */}
      <section aria-labelledby="usage-pop-window" className="px-4 py-3">
        <div className="mb-2 flex items-baseline justify-between gap-2">
          <h3 id="usage-pop-window" className="text-xs font-medium text-foreground">
            {windowLabel(days)}
          </h3>
          <span className="text-muted-foreground text-[0.6875rem] tabular-nums">
            {shortDay(d.from)} – {shortDay(d.to)}
          </span>
        </div>
        <div role="list" aria-label="Totals" className="grid grid-cols-3 gap-3">
          <div role="listitem" className="min-w-0">
            <span className="text-muted-foreground block text-[0.6875rem]">Runs</span>
            <span className="mt-0.5 block text-base leading-tight font-semibold tabular-nums">{formatNumber(runs)}</span>
            <span className="text-muted-foreground mt-0.5 block truncate text-[0.6875rem] tabular-nums">
              {plural(d.requests, "conversation")}
            </span>
          </div>
          <div role="listitem" className="min-w-0">
            <span className="text-muted-foreground block text-[0.6875rem]">Spend</span>
            <span className="mt-0.5 block text-base leading-tight font-semibold tabular-nums">{formatUsd(d.usd)}</span>
            <span className="text-muted-foreground mt-0.5 block truncate text-[0.6875rem] tabular-nums">
              {compactNumber(d.tokens)} tokens
            </span>
          </div>
          <div role="listitem" className="min-w-0">
            <span className="text-muted-foreground block text-[0.6875rem]">Failed</span>
            <span className={cn("mt-0.5 block text-base leading-tight font-semibold tabular-nums", failed > 0 && toneClasses.warn.text)}>
              {formatNumber(failed)}
            </span>
            <span className="text-muted-foreground mt-0.5 block truncate text-[0.6875rem] tabular-nums">
              {runs > 0 ? `${Math.round((passed / runs) * 100)}% passed` : "—"}
            </span>
          </div>
        </div>
      </section>

      {/* Database */}
      <section aria-labelledby="usage-pop-database" className="px-4 py-3">
        <div className="flex items-baseline justify-between gap-2">
          <h3 id="usage-pop-database" className="text-xs font-medium text-foreground">
            Database
          </h3>
          {db ? (
            <span className="text-xs tabular-nums">
              <span className={cn("font-semibold", transferTone(db.level) ?? "text-foreground")}>{formatTransfer(db.monthBytes)}</span>
              <span className="text-muted-foreground">
                {" "}
                / {formatTransfer(db.monthLimitBytes)} · {formatPercent(db.monthBytes / db.monthLimitBytes)}
              </span>
            </span>
          ) : (
            <span className="text-muted-foreground text-xs">—</span>
          )}
        </div>
        {db && dbPct !== null && (
          <div
            role="progressbar"
            aria-label="Monthly database transfer"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={dbPct}
            className="mt-2"
          >
            <Meter value={db.monthBytes} max={db.monthLimitBytes} tone={meterTone} className="h-1.5" />
          </div>
        )}
        <div className="text-muted-foreground mt-2 flex items-center justify-between gap-2 text-xs tabular-nums">
          <span>
            Today: <span className="text-foreground font-medium">{db ? formatTransfer(db.todayBytes) : "—"}</span>
          </span>
          <span>
            Calls today: <span className="text-foreground font-medium">{db ? formatNumber(db.todayCalls) : "—"}</span>
          </span>
        </div>
      </section>

      {/* Daily */}
      <section aria-labelledby="usage-pop-daily" className="px-4 py-3">
        <div className="mb-1.5 flex items-center justify-between gap-2">
          <h3 id="usage-pop-daily" className="text-xs font-medium text-foreground">
            Daily
          </h3>
          <div role="group" aria-label="Measure" className="bg-muted/60 inline-flex rounded-md border p-0.5">
            {measures.map((m) => (
              <button
                key={m.key}
                type="button"
                aria-label={m.ariaLabel}
                aria-pressed={metric === m.key}
                onClick={() => setMetric(m.key)}
                className={cn(
                  "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 rounded px-2 py-0.5 text-[0.6875rem] font-medium whitespace-nowrap outline-none transition-colors focus-visible:ring-2",
                  metric === m.key && "bg-background text-foreground shadow-xs ring-1 ring-black/5 dark:ring-white/10",
                )}
              >
                {m.label}
              </button>
            ))}
          </div>
        </div>
        <DaysChart
          data={d.byDay}
          metric={metric}
          chartType="bar"
          label={`${measureMeta?.ariaLabel ?? measureMeta?.label ?? metric} per day, ${d.days} days`}
          compact
        />
      </section>

      {/* Models & Runs */}
      <section aria-labelledby="usage-pop-breakdown" className="px-4 py-3">
        {shownModels.length === 0 && shownRoles.length === 0 ? (
          <div className="flex items-baseline justify-between gap-2">
            <h3 id="usage-pop-breakdown" className="text-xs font-medium text-foreground">
              Models & Runs
            </h3>
            <p className="text-muted-foreground text-xs">No models or runs in this window</p>
          </div>
        ) : (
          <div className="space-y-2.5">
            <h3 id="usage-pop-breakdown" className="sr-only">
              Models & Runs
            </h3>
            {shownModels.length > 0 && (
              <div>
                <div className="mb-1 flex items-baseline justify-between gap-2">
                  <h4 className="text-xs font-medium text-foreground">Models</h4>
                  <span className="text-muted-foreground text-[0.6875rem]">{byTokens ? "tokens" : "runs"}</span>
                </div>
                <ul className="space-y-1">
                  {shownModels.map((r) => (
                    <li key={r.key} className="relative flex items-center justify-between gap-2 rounded px-1.5 py-0.5 text-xs tabular-nums">
                      <span
                        aria-hidden
                        className="bg-foreground/[0.06] pointer-events-none absolute inset-y-0 left-0 rounded"
                        style={{ width: `${(modelWeight(r) / topModelWeight) * 100}%` }}
                      />
                      <span className="relative min-w-0 truncate">{r.label}</span>
                      <span className="relative flex shrink-0 items-baseline gap-2">
                        {r.usd > 0 && <span className="text-muted-foreground text-[0.6875rem]">{formatUsd(r.usd)}</span>}
                        <span className="font-medium">{byTokens ? compactNumber(r.tokens) : formatNumber(r.runs)}</span>
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
            {shownRoles.length > 0 && (
              <div>
                <div className="mb-1 flex items-baseline justify-between gap-2">
                  <h4 className="text-xs font-medium text-foreground">Runs</h4>
                  <span className="text-muted-foreground text-[0.6875rem] tabular-nums">
                    {formatNumber(passed)}/{formatNumber(runs)} passed
                  </span>
                </div>
                <ul className="space-y-1">
                  {shownRoles.map((r) => (
                    <li key={r.role} className="relative flex items-center justify-between gap-2 rounded px-1.5 py-0.5 text-xs tabular-nums">
                      <span
                        aria-hidden
                        className="bg-foreground/[0.06] pointer-events-none absolute inset-y-0 left-0 rounded"
                        style={{ width: `${(r.runs / topRoleRuns) * 100}%` }}
                      />
                      <span className="relative flex min-w-0 items-center gap-1.5">
                        <span aria-hidden className={cn("size-1.5 shrink-0 rounded-full", ownerOf(r.role).bg)} />
                        <span className="truncate">{stepLabel(r.role)}</span>
                      </span>
                      <span className="relative flex shrink-0 items-baseline gap-2">
                        {r.failed > 0 && <span className="text-warning text-[0.6875rem]">{formatNumber(r.failed)} failed</span>}
                        <span className="font-medium">{formatNumber(r.runs)}</span>
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            )}
          </div>
        )}
      </section>
    </div>
  )
}

export function UsagePopoverPanel({
  days,
  pollMs,
  onDaysChange,
  onClose,
}: {
  days: number
  pollMs: number
  onDaysChange: (days: number) => void
  onClose: () => void
}) {
  const [metric, setMetric] = useState<DayKey>("tokens")
  const page = usePage<ScorecardPage>(
    `/api/scorecard?${new URLSearchParams({ days: String(days) }).toString()}`,
    pollMs,
    { poll: "visible" },
  )
  const fullUrl = `/usage?${new URLSearchParams({ days: String(days) }).toString()}`

  return (
    <div data-slot="usage-popover-body" className="divide-y divide-border">
      <div className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5">
        <PopoverTitle className="text-sm font-semibold">Usage</PopoverTitle>
        <div className="flex items-center gap-1.5">
          <div role="group" aria-label="Time window" className="bg-muted/60 inline-flex rounded-lg border p-0.5">
            {windows.map((w) => (
              <button
                key={w}
                type="button"
                aria-label={`${w} days`}
                aria-pressed={w === days}
                onClick={() => onDaysChange(w)}
                className={cn(
                  "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 inline-flex min-h-6 min-w-7 items-center justify-center rounded-md px-2 py-0.5 text-xs font-medium whitespace-nowrap outline-none transition-colors focus-visible:ring-2",
                  w === days && "bg-background text-foreground shadow-sm ring-1 ring-black/5 dark:ring-white/10",
                )}
              >
                {w}d
              </button>
            ))}
          </div>
          <Link
            to={fullUrl}
            onClick={onClose}
            className={buttonVariants({ variant: "ghost", size: "xs", className: "min-h-6 px-2 text-xs" })}
          >
            <ArrowsOutSimple className="size-3.5" aria-hidden />
            Full view
          </Link>
        </div>
      </div>
      <Loaded
        page={page}
        skeleton={
          <div className="p-4">
            <PageSkeleton rows={2} />
          </div>
        }
      >
        {(d) => <PopoverSummary d={d} days={days} metric={metric} setMetric={setMetric} />}
      </Loaded>
    </div>
  )
}
