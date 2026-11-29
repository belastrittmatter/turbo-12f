import { Area, AreaChart, Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts"

import type { ProjectPage } from "@/api/types"
import { chartColors } from "@/components/charts"
import type { DeliveryPoint, StepPoint } from "@/lib/client-view"
import { formatDay, formatNumber } from "@/lib/format"
import { plainTitle } from "@/lib/text"

const axis = { fill: "var(--muted-foreground)", fontSize: 12 }
const tip = { background: "var(--popover)", border: "1px solid var(--border)", borderRadius: 10, color: "var(--popover-foreground)", fontSize: 12 }

/** Work started against work delivered, as running totals. The gap between the lines is work in progress. */
export function DeliveryChart({ points }: { points: DeliveryPoint[] }) {
  if (points.length === 0) return <p className="text-muted-foreground text-sm">Nothing has been started yet, so there is no history to draw.</p>
  const last = points[points.length - 1]!
  return (
    <figure className="space-y-2">
      <div aria-hidden className="h-56 w-full">
        <ResponsiveContainer width="100%" height="100%">
          <AreaChart data={points} margin={{ left: 0, right: 12, top: 8 }}>
            <CartesianGrid vertical={false} stroke="var(--border)" />
            <XAxis dataKey="date" tickFormatter={formatDay} tick={axis} stroke="var(--border)" minTickGap={28} />
            <YAxis allowDecimals={false} tick={axis} stroke="var(--border)" width={32} />
            <Tooltip contentStyle={tip} labelFormatter={(l) => formatDay(String(l))} />
            <Area type="stepAfter" name="Started" dataKey="started" stroke={chartColors.zinc} fill={chartColors.zinc} fillOpacity={0.12} strokeWidth={2} isAnimationActive={false} />
            <Area type="stepAfter" name="Delivered" dataKey="delivered" stroke={chartColors.pass} fill={chartColors.pass} fillOpacity={0.25} strokeWidth={2} isAnimationActive={false} />
          </AreaChart>
        </ResponsiveContainer>
      </div>
      <figcaption className="text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-xs">
        <span className="flex items-center gap-1.5">
          <span className="size-2.5 rounded-full" style={{ backgroundColor: chartColors.zinc }} aria-hidden /> Started: {formatNumber(last.started)}
        </span>
        <span className="flex items-center gap-1.5">
          <span className="size-2.5 rounded-full" style={{ backgroundColor: chartColors.pass }} aria-hidden /> Delivered: {formatNumber(last.delivered)}
        </span>
      </figcaption>
    </figure>
  )
}

/** For each piece of work, how many of the agreed requirements are already met. */
export function RequirementsChart({ requests }: { requests: ProjectPage["requests"] }) {
  const rows = requests
    .filter((r) => r.criteriaTotal > 0)
    .slice(0, 8)
    .map((r) => ({ name: plainTitle(r.title).slice(0, 24), met: r.criteriaMet, open: Math.max(0, r.criteriaTotal - r.criteriaMet) }))
  if (rows.length === 0) return <p className="text-muted-foreground text-sm">Requirements appear here once a plan is confirmed.</p>
  return (
    <div aria-hidden className="w-full" style={{ height: Math.max(160, rows.length * 34 + 40) }}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={rows} layout="vertical" margin={{ left: 4, right: 12 }}>
          <CartesianGrid horizontal={false} stroke="var(--border)" />
          <XAxis type="number" allowDecimals={false} tick={axis} stroke="var(--border)" />
          <YAxis type="category" dataKey="name" width={130} interval={0} tick={axis} stroke="var(--border)" />
          <Tooltip cursor={{ fill: "var(--muted)" }} contentStyle={tip} />
          <Bar dataKey="met" name="Met" stackId="r" fill={chartColors.pass} isAnimationActive={false} />
          <Bar dataKey="open" name="Still open" stackId="r" fill={chartColors.zinc} fillOpacity={0.35} isAnimationActive={false} />
        </BarChart>
      </ResponsiveContainer>
    </div>
  )
}

/** Work steps finished so far, as a running total. */
export function StepsChart({ points }: { points: StepPoint[] }) {
  if (points.length === 0) return <p className="text-muted-foreground text-sm">No work has finished yet.</p>
  return (
    <div aria-hidden className="h-48 w-full">
      <ResponsiveContainer width="100%" height="100%">
        <AreaChart data={points} margin={{ left: 0, right: 12, top: 8 }}>
          <CartesianGrid vertical={false} stroke="var(--border)" />
          <XAxis dataKey="date" tickFormatter={formatDay} tick={axis} stroke="var(--border)" minTickGap={28} />
          <YAxis allowDecimals={false} tick={axis} stroke="var(--border)" width={32} />
          <Tooltip contentStyle={tip} labelFormatter={(l) => formatDay(String(l))} />
          <Area type="stepAfter" name="Steps finished" dataKey="steps" stroke={chartColors.pass} fill={chartColors.pass} fillOpacity={0.25} strokeWidth={2} isAnimationActive={false} />
        </AreaChart>
      </ResponsiveContainer>
    </div>
  )
}
