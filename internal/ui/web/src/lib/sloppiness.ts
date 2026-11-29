import type { SloppinessMetric, SloppinessPoint } from "@/api/types"
import { formatDuration, formatNumber, formatPercent } from "@/lib/format"

export type Scope = "ui" | "code" | "questions"

export const scopes: { value: Scope; label: string; blurb: string }[] = [
  { value: "ui", label: "Screens", blurb: "How accessible, consistent and predictable the screens the factory built are." },
  { value: "code", label: "Code", blurb: "How well the code is tested, how much rework it needed, and what escaped to people." },
  { value: "questions", label: "Questions", blurb: "How many questions the factory asks, and how often they land." },
]

export const ranges = ["7d", "30d", "90d"] as const
export type Range = (typeof ranges)[number]

/** A value in the unit its metric is measured in: counts as numbers, ratios as percentages, seconds as a duration. */
export function formatValue(unit: string, v: number): string {
  if (unit === "ratio") return v > 0 && v < 0.1 ? `${(v * 100).toFixed(1)}%` : formatPercent(v)
  if (unit === "seconds") return formatDuration(v)
  return Number.isInteger(v) ? formatNumber(v) : v.toFixed(1)
}

export type Verdict = "better" | "worse" | "same"

/** How the latest period compares with the one before, judged by which direction is good for the metric. */
export function compare(m: Pick<SloppinessMetric, "latest" | "previous" | "direction" | "unit">): { verdict: Verdict; delta: number } | null {
  if (m.latest === null || m.previous === null) return null
  const delta = m.latest - m.previous
  const tiny = m.unit === "ratio" ? 0.005 : m.unit === "seconds" ? 1 : 0.05
  if (Math.abs(delta) < tiny) return { verdict: "same", delta: 0 }
  const improved = m.direction === "higher" ? delta > 0 : delta < 0
  return { verdict: improved ? "better" : "worse", delta }
}

export function breachedNow(m: Pick<SloppinessMetric, "latest" | "direction" | "limit">): boolean {
  if (m.latest === null) return false
  return m.direction === "higher" ? m.latest < m.limit : m.latest > m.limit
}

export type TrendGeometry = {
  path: string
  dots: { x: number; y: number; point: SloppinessPoint }[]
  limitY: number
  badFrom: number
  badTo: number
}

/** Chart coordinates for a metric's trend: days along x across [fromMs, toMs], values along y from 0 up to the larger
 * of the data and the limit. The limit gets a line and the side of it that is bad gets a tint. */
export function trendGeometry(m: Pick<SloppinessMetric, "points" | "limit" | "direction">, fromMs: number, toMs: number, w: number, h: number, pad = 6): TrendGeometry {
  const top = Math.max(m.limit, ...m.points.map((p) => p.value), 0) * 1.15 || 1
  const y = (v: number) => h - pad - (v / top) * (h - pad * 2)
  const span = Math.max(toMs - fromMs, 1)
  const dots = m.points.map((point) => {
    const t = Date.parse(`${point.day}T12:00:00Z`)
    const x = pad + Math.min(Math.max((t - fromMs) / span, 0), 1) * (w - pad * 2)
    return { x, y: y(point.value), point }
  })
  const limitY = y(m.limit)
  const path = dots.map((d, i) => `${i === 0 ? "M" : "L"}${d.x.toFixed(1)} ${d.y.toFixed(1)}`).join(" ")
  return m.direction === "higher"
    ? { path, dots, limitY, badFrom: limitY, badTo: h - pad }
    : { path, dots, limitY, badFrom: pad, badTo: limitY }
}
