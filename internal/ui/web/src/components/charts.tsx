import { Area, AreaChart, Bar, BarChart, CartesianGrid, Cell, Legend, Pie, PieChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts"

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
        {value !== null && <path d="M 10 62 A 50 50 0 0 1 110 62" pathLength={100} fill="none" strokeWidth="10" strokeLinecap="round" strokeDasharray={`${pct} 100`} className={cn("stroke-current", tone)} />}
      </svg>
      <figcaption className="absolute inset-x-0 bottom-0 text-center">
        <span className="text-3xl font-semibold tabular-nums">{value === null ? "–" : `${Math.round(pct)}%`}</span>
        <span className="text-muted-foreground block text-xs">{label}</span>
      </figcaption>
    </figure>
  )
}

export type BarRow = { label: string; value: number; tone?: string; hint?: string }

export function BarList({ rows, format = formatNumber, empty = "Nothing to show." }: { rows: BarRow[]; format?: (n: number) => string; empty?: string }) {
  const max = Math.max(1, ...rows.map((r) => r.value))
  if (rows.length === 0) return <p className="text-muted-foreground text-sm">{empty}</p>
  return (
    <ul className="space-y-2.5">
      {rows.map((r) => (
        <li key={r.label} className="grid grid-cols-[minmax(0,11rem)_1fr_auto] items-center gap-3 text-sm">
          <span className="line-clamp-2 break-words" title={r.label}>
            {r.label}
          </span>
          <span className="bg-muted h-2.5 overflow-hidden rounded-full">
            <span className={cn("block h-full rounded-full", r.tone ?? "bg-info")} style={{ width: `${(r.value / max) * 100}%` }} />
          </span>
          <span className="w-14 text-right tabular-nums">{format(r.value)}</span>
        </li>
      ))}
    </ul>
  )
}

export function StackedRoles({ rows }: { rows: { role: string; passed: number; failed: number; blocked: number }[] }) {
  const data = rows.map((r) => ({ role: stepLabel(r.role), Passed: r.passed, Failed: r.failed, Blocked: r.blocked }))
  return (
    <div aria-hidden className="w-full" style={{ height: Math.max(180, data.length * 34 + 60) }}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={data} layout="vertical" margin={{ left: 8, right: 16 }}>
          <CartesianGrid horizontal={false} stroke="var(--border)" />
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

export function DaysChart({
  data,
  metric,
  chartType = "area",
}: {
  data: { date: string; requests: number; tokens: number; usd: number }[]
  metric: DayKey
  chartType?: DayChartType
}) {
  const color = metric === "requests" ? chartColors.blue : metric === "tokens" ? chartColors.violet : chartColors.pass
  const fmt = metric === "usd" ? formatUsd : formatNumber
  const name = metric === "requests" ? "Conversations" : metric === "tokens" ? "Tokens" : "Cost"
  return (
    <div aria-hidden className="h-64 w-full">
      <ResponsiveContainer width="100%" height="100%">
        {chartType === "bar" ? (
          <BarChart data={data} margin={{ left: 4, right: 12, top: 8 }}>
            <CartesianGrid vertical={false} stroke="var(--border)" />
            <XAxis dataKey="date" tickFormatter={formatDay} tick={axis} stroke="var(--border)" minTickGap={24} />
            <YAxis tick={axis} stroke="var(--border)" width={64} tickFormatter={(v: number) => (metric === "usd" ? formatUsd(v) : v >= 1000 ? `${Math.round(v / 1000)}k` : String(v))} allowDecimals={metric === "usd"} />
            <Tooltip contentStyle={tip} labelFormatter={(l) => formatDay(String(l))} formatter={(v) => [fmt(Number(v)), name]} />
            <Bar dataKey={metric} fill={color} radius={[4, 4, 0, 0]} isAnimationActive={false} />
          </BarChart>
        ) : (
          <AreaChart data={data} margin={{ left: 4, right: 12, top: 8 }}>
            <CartesianGrid vertical={false} stroke="var(--border)" />
            <XAxis dataKey="date" tickFormatter={formatDay} tick={axis} stroke="var(--border)" minTickGap={24} />
            <YAxis tick={axis} stroke="var(--border)" width={64} tickFormatter={(v: number) => (metric === "usd" ? formatUsd(v) : v >= 1000 ? `${Math.round(v / 1000)}k` : String(v))} allowDecimals={metric === "usd"} />
            <Tooltip contentStyle={tip} labelFormatter={(l) => formatDay(String(l))} formatter={(v) => [fmt(Number(v)), name]} />
            <Area type="monotone" dataKey={metric} stroke={color} fill={color} fillOpacity={0.18} strokeWidth={2} isAnimationActive={false} />
          </AreaChart>
        )}
      </ResponsiveContainer>
    </div>
  )
}

const palette = [chartColors.blue, chartColors.violet, chartColors.pass, chartColors.blocked, chartColors.fail, chartColors.zinc]

export function ModelShareChart({
  rows,
  empty = "No model usage recorded in this window.",
}: {
  rows: { label: string; tokens: number; usd: number; runs: number }[]
  empty?: string
}) {
  if (rows.length === 0) {
    return <p className="text-muted-foreground py-8 text-center text-sm">{empty}</p>
  }
  const totalTokens = rows.reduce((sum, r) => sum + r.tokens, 0)
  const sliceData = rows.map((r, idx) => ({
    ...r,
    value: totalTokens > 0 ? r.tokens : Math.max(1, r.runs),
    color: palette[idx % palette.length]!,
  }))
  return (
    <div className="space-y-4">
      <div aria-hidden className="h-44 w-full">
        <ResponsiveContainer width="100%" height="100%">
          <PieChart>
            <Pie
              data={sliceData}
              dataKey="value"
              nameKey="label"
              innerRadius={42}
              outerRadius={68}
              paddingAngle={2}
              isAnimationActive={false}
            >
              {sliceData.map((entry) => (
                <Cell key={entry.label} fill={entry.color} stroke="none" />
              ))}
            </Pie>
            <Tooltip
              contentStyle={tip}
              formatter={(value, _name, item) => {
                const payload = item?.payload as { runs?: number; usd?: number } | undefined
                return [
                  totalTokens > 0
                    ? `${formatNumber(Number(value))} tokens (${formatUsd(payload?.usd ?? 0)})`
                    : `${formatNumber(payload?.runs ?? Number(value))} runs`,
                  "Usage",
                ]
              }}
            />
          </PieChart>
        </ResponsiveContainer>
      </div>
      <ul className="space-y-2 text-xs">
        {sliceData.map((item) => {
          const share = totalTokens > 0 ? (item.tokens / totalTokens) * 100 : 0
          return (
            <li key={item.label} className="flex items-center justify-between gap-2">
              <span className="flex min-w-0 items-center gap-2">
                <span className="size-2.5 shrink-0 rounded-full" style={{ backgroundColor: item.color }} aria-hidden />
                <span className="truncate font-medium" title={item.label}>
                  {item.label}
                </span>
              </span>
              <span className="text-muted-foreground shrink-0 tabular-nums">
                {formatNumber(item.tokens)} tok · {item.usd > 0 ? formatUsd(item.usd) : `${formatNumber(item.runs)} runs`}
                {totalTokens > 0 ? ` (${Math.round(share)}%)` : ""}
              </span>
            </li>
          )
        })}
      </ul>
    </div>
  )
}
