import { Area, AreaChart, Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts"

import type { ReactNode } from "react"

import { Tooltip as HintTooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { formatDay, formatNumber, formatUsd } from "@/lib/format"
import { cn } from "@/lib/utils"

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

export function BarList({ rows, format = formatNumber, empty = "Nothing to show." }: { rows: BarRow[]; format?: (n: number) => string; empty?: string }) {
  const max = Math.max(1, ...rows.map((r) => r.value))
  if (rows.length === 0) return <p className="text-muted-foreground text-sm">{empty}</p>
  return (
    <ul className="space-y-3">
      {rows.map((r) => {
        const row = (
          <>
            <span className="min-w-0 break-words">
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
            <TooltipTrigger render={<li tabIndex={0} className={cn(layout, "focus-visible:ring-ring/50 rounded outline-none focus-visible:ring-2")} />}>{row}</TooltipTrigger>
            <TooltipContent className="w-80">{r.tip}</TooltipContent>
          </HintTooltip>
        )
      })}
    </ul>
  )
}

export type DayKey = "requests" | "tokens" | "usd"
export type DayChartType = "area" | "bar"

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
  compact = false,
}: {
  data: { date: string; requests: number; tokens: number; usd: number }[]
  metric: DayKey
  chartType?: DayChartType
  label?: string
  compact?: boolean
}) {
  const { color, fmt, name, tick } = dayMeasure[metric]
  const tickStyle = compact ? { ...axis, fontSize: "0.6875rem" } : axis
  const common = { data, margin: compact ? { left: 0, right: 4, top: 4, bottom: 0 } : { left: 0, right: 8, top: 8 } }
  const xAxis = <XAxis dataKey="date" tickFormatter={formatDay} tick={tickStyle} stroke="var(--border)" minTickGap={compact ? 36 : 28} tickLine={false} />
  const yAxis = <YAxis tick={tickStyle} stroke="none" width={compact ? 42 : 52} tickLine={false} tickFormatter={tick} tickCount={compact ? 3 : undefined} allowDecimals={metric === "usd"} />
  const tooltip = <Tooltip contentStyle={tip} cursor={{ stroke: "var(--border)" }} labelFormatter={(l) => formatDay(String(l))} formatter={(v) => [fmt(Number(v)), name]} />
  return (
    <div role={label ? "img" : undefined} aria-label={label} aria-hidden={label ? undefined : true} className={cn("w-full", compact ? "h-28" : "h-56")}>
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
