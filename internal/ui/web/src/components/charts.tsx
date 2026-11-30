import { Area, AreaChart, Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts"

import type { ReactNode } from "react"

import { Tooltip as HintTooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { formatDay, formatNumber, formatUsd } from "@/lib/format"
import { cn } from "@/lib/utils"
import { stepLabel } from "@/lib/steps"

const axis = { fill: "var(--muted-foreground)", fontSize: 12 }
const tip = { background: "var(--popover)", border: "1px solid var(--border)", borderRadius: 10, color: "var(--popover-foreground)", fontSize: 12 }
export const chartColors = {
  pass: "var(--diagram-success)",
  fail: "var(--danger)",
  blocked: "var(--diagram-warning)",
  blue: "var(--chart-3)",
  violet: "var(--chart-2)",
  zinc: "var(--muted-foreground)",
}

export function Gauge({ value, label, tone = "text-success" }: { value: number | null; label: string; tone?: string }) {
  const pct = value === null ? 0 : Math.max(0, Math.min(1, value)) * 100
  return (
    <figure className="relative mx-auto w-full max-w-60">
      <svg viewBox="0 0 120 70" className="w-full" role="img" aria-label={value === null ? `${label}: no data` : `${label}: ${Math.round(pct)}%`}>
        <path d="M 10 62 A 50 50 0 0 1 110 62" pathLength={100} fill="none" strokeWidth="10" strokeLinecap="round" className="stroke-muted" />
        {value !== null && (
          <path d="M 10 62 A 50 50 0 0 1 110 62" pathLength={100} fill="none" strokeWidth="10" strokeLinecap="round" strokeDasharray={`${pct} 100`} className={cn("stroke-current", tone)} />
        )}
      </svg>
      <figcaption className="absolute inset-x-0 bottom-0 text-center">
        <span className="text-3xl font-semibold tabular-nums">{value === null ? "–" : `${Math.round(pct)}%`}</span>
        <span className="text-muted-foreground block text-xs">{label}</span>
      </figcaption>
    </figure>
  )
}

export type BarRow = { label: string; value: number; tone?: string; hint?: string; tip?: ReactNode }

/** Ranked horizontal bars: the label above (or beside) its bar, the number last. A row with a `tip` explains itself on
 * hover or focus. */
export function BarList({ rows, format = formatNumber, empty = "Nothing to show." }: { rows: BarRow[]; format?: (n: number) => string; empty?: string }) {
  const max = Math.max(1, ...rows.map((r) => r.value))
  if (rows.length === 0) return <p className="text-muted-foreground text-sm">{empty}</p>
  return (
    <ul className="space-y-3">
      {rows.map((r) => {
        const row = (
          <>
            <span className="min-w-0 break-words" title={r.tip ? undefined : r.label}>
              {r.label}
              {r.hint && <span className="text-muted-foreground block text-xs">{r.hint}</span>}
            </span>
            <span className="font-mono text-sm tabular-nums sm:order-3 sm:text-right">{format(r.value)}</span>
            <span className="bg-muted col-span-2 h-2 overflow-hidden rounded-full sm:order-2 sm:col-span-1" role="presentation">
              <span className={cn("block h-full rounded-full", r.tone ?? "bg-info")} style={{ width: `${Math.max(r.value > 0 ? 2 : 0, (r.value / max) * 100)}%` }} />
            </span>
          </>
        )
        const layout = "grid grid-cols-[minmax(0,1fr)_auto] items-baseline gap-x-3 gap-y-1.5 text-sm sm:grid-cols-[minmax(0,12rem)_minmax(0,1fr)_5rem] sm:items-center"
        if (!r.tip) return <li key={r.label} className={layout}>{row}</li>
        return (
          <HintTooltip key={r.label}>
            <TooltipTrigger render={<li tabIndex={0} className={cn(layout, "focus-visible:ring-ring/50 cursor-help rounded outline-none focus-visible:ring-2")} />}>{row}</TooltipTrigger>
            <TooltipContent className="w-80">{r.tip}</TooltipContent>
          </HintTooltip>
        )
      })}
    </ul>
  )
}

export function StackedRoles({ rows }: { rows: { role: string; passed: number; failed: number; blocked: number }[] }) {
  const data = rows.map((r) => ({ role: stepLabel(r.role), Passed: r.passed, Failed: r.failed, Blocked: r.blocked }))
  return (
    <div aria-hidden className="w-full" style={{ height: Math.max(180, data.length * 34 + 60) }}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={data} layout="vertical" margin={{ left: 8, right: 16 }}>
          <CartesianGrid horizontal={false} stroke="var(--border)" strokeDasharray="2 4" />
          <XAxis type="number" allowDecimals={false} tick={axis} stroke="var(--border)" />
          <YAxis type="category" dataKey="role" width={110} interval={0} tick={axis} stroke="var(--border)" />
          <Tooltip cursor={{ fill: "var(--muted)" }} contentStyle={tip} />
          <Legend wrapperStyle={{ fontSize: 12 }} />
          <Bar dataKey="Passed" stackId="r" fill={chartColors.pass} isAnimationActive={false} />
          <Bar dataKey="Failed" stackId="r" fill={chartColors.fail} isAnimationActive={false} />
          <Bar dataKey="Blocked" stackId="r" fill={chartColors.blocked} isAnimationActive={false} />
        </BarChart>
      </ResponsiveContainer>
    </div>
  )
}

export type DayKey = "requests" | "tokens" | "usd"
export type DayChartType = "area" | "bar"

/** 1.2k, 3.4M: axis ticks stay short whatever the size of the number. */
export function compactNumber(v: number): string {
  const abs = Math.abs(v)
  const trim = (n: number) => (n >= 100 ? String(Math.round(n)) : n.toFixed(1).replace(/\.0$/, ""))
  if (abs >= 1e9) return `${trim(v / 1e9)}B`
  if (abs >= 1e6) return `${trim(v / 1e6)}M`
  if (abs >= 1e3) return `${trim(v / 1e3)}k`
  return String(v)
}

const dayMeasure: Record<DayKey, { name: string; color: string; fmt: (n: number) => string; tick: (n: number) => string }> = {
  requests: { name: "Conversations", color: chartColors.blue, fmt: formatNumber, tick: compactNumber },
  tokens: { name: "Tokens", color: chartColors.violet, fmt: formatNumber, tick: compactNumber },
  usd: { name: "Cost", color: chartColors.pass, fmt: formatUsd, tick: (n) => formatUsd(n).replace(/\.00$/, "") },
}

export function DaysChart({
  data,
  metric,
  chartType = "area",
  label,
}: {
  data: { date: string; requests: number; tokens: number; usd: number }[]
  metric: DayKey
  chartType?: DayChartType
  label?: string
}) {
  const { color, fmt, name, tick } = dayMeasure[metric]
  const common = { data, margin: { left: 0, right: 8, top: 8 } }
  const xAxis = <XAxis dataKey="date" tickFormatter={formatDay} tick={axis} stroke="var(--border)" minTickGap={28} tickLine={false} />
  const yAxis = <YAxis tick={axis} stroke="none" width={52} tickLine={false} tickFormatter={tick} allowDecimals={metric === "usd"} />
  const tooltip = <Tooltip contentStyle={tip} cursor={{ stroke: "var(--border)" }} labelFormatter={(l) => formatDay(String(l))} formatter={(v) => [fmt(Number(v)), name]} />
  return (
    <div role={label ? "img" : undefined} aria-label={label} aria-hidden={label ? undefined : true} className="h-56 w-full">
      <ResponsiveContainer width="100%" height="100%">
        {chartType === "bar" ? (
          <BarChart {...common}>
            <CartesianGrid vertical={false} stroke="var(--border)" strokeDasharray="2 4" />
            {xAxis}
            {yAxis}
            <Tooltip contentStyle={tip} cursor={{ fill: "var(--muted)" }} labelFormatter={(l) => formatDay(String(l))} formatter={(v) => [fmt(Number(v)), name]} />
            <Bar dataKey={metric} fill={color} radius={[3, 3, 0, 0]} isAnimationActive={false} />
          </BarChart>
        ) : (
          <AreaChart {...common}>
            <CartesianGrid vertical={false} stroke="var(--border)" strokeDasharray="2 4" />
            {xAxis}
            {yAxis}
            {tooltip}
            <Area type="monotone" dataKey={metric} stroke={color} fill={color} fillOpacity={0.16} strokeWidth={2} isAnimationActive={false} />
          </AreaChart>
        )}
      </ResponsiveContainer>
    </div>
  )
}

// Status colours (green, amber, red) are never used for a model: they mean pass, blocked and failed.
const palette = ["var(--chart-3)", "var(--chart-2)", "var(--chart-1)", "var(--muted-foreground)", "var(--chart-5)"]

/** Who used the tokens: one stacked bar for the split, one row per model with its share. */
export function ModelShareChart({ rows, empty = "No model usage recorded in this window." }: { rows: { label: string; tokens: number; usd: number; runs: number }[]; empty?: string }) {
  if (rows.length === 0) {
    return <p className="text-muted-foreground text-sm">{empty}</p>
  }
  const byTokens = rows.some((r) => r.tokens > 0)
  const weight = (r: { tokens: number; runs: number }) => (byTokens ? r.tokens : r.runs)
  const total = rows.reduce((sum, r) => sum + weight(r), 0)
  const slices = rows
    .map((r) => ({ ...r, share: total > 0 ? weight(r) / total : 0 }))
    .filter((s) => s.share > 0 || total === 0)
    .sort((a, b) => b.share - a.share)
    .map((r, idx) => ({ ...r, color: palette[idx % palette.length]! }))
  return (
    <div className="space-y-4">
      <div
        className="bg-muted flex h-2.5 w-full gap-px overflow-hidden rounded-full"
        role="img"
        aria-label={`Share of ${byTokens ? "tokens" : "runs"} by model: ${slices.map((s) => `${s.label} ${Math.round(s.share * 100)}%`).join(", ")}`}
      >
        {slices
          .filter((s) => s.share > 0)
          .map((s) => (
            <span key={s.label} className="h-full" style={{ width: `${s.share * 100}%`, backgroundColor: s.color }} />
          ))}
      </div>
      <ul className="divide-y text-sm">
        {slices.map((s) => (
          <li key={s.label} className="flex items-baseline justify-between gap-3 py-2 first:pt-0 last:pb-0">
            <span className="flex min-w-0 items-center gap-2">
              <span className="size-2.5 shrink-0 rounded-full" style={{ backgroundColor: s.color }} aria-hidden />
              <span className="min-w-0 break-words" title={s.label}>
                {s.label}
              </span>
            </span>
            <span className="text-muted-foreground shrink-0 text-right text-xs tabular-nums">
              {byTokens ? `${formatNumber(s.tokens)} tokens` : `${formatNumber(s.runs)} runs`}
              {s.usd > 0 ? `, ${formatUsd(s.usd)}` : ""}
              <span className="text-foreground ml-2 font-medium">{Math.round(s.share * 100)}%</span>
            </span>
          </li>
        ))}
      </ul>
    </div>
  )
}
