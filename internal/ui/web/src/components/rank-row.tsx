import type { ReactNode } from "react"

import { cn } from "@/lib/utils"

export const barTone = { passed: "bg-foreground/[0.07]", failed: "bg-warning/30", blocked: "bg-warning/15", share: "bg-foreground/[0.07]" }

export function RankRow({
  label,
  value,
  extra,
  width,
  segments,
  compact = false,
}: {
  label: ReactNode
  value: ReactNode
  extra?: ReactNode
  width: number
  segments: { weight: number; className: string }[]
  compact?: boolean
}) {
  const total = segments.reduce((sum, s) => sum + s.weight, 0)
  return (
    <li className={cn("relative flex items-center justify-between", compact ? "gap-2 rounded px-1.5 py-0.5 text-xs" : "gap-4 rounded-md px-2 py-2 text-sm")}>
      <span
        aria-hidden
        className={cn("pointer-events-none absolute inset-y-0 left-0 flex overflow-hidden", compact ? "rounded" : "rounded-md")}
        style={{ width: `${width}%` }}
      >
        {segments.map((s, i) => (
          <span key={i} className={s.className} style={{ width: `${total > 0 ? (s.weight / total) * 100 : 0}%` }} />
        ))}
      </span>
      <span className={cn("relative flex min-w-0 items-center", compact ? "gap-1.5" : "gap-2")}>{label}</span>
      <span className={cn("relative flex shrink-0 items-baseline tabular-nums", compact ? "gap-2" : "gap-3")}>
        {extra}
        <span className={cn("text-right", compact ? "font-medium" : "min-w-12")}>{value}</span>
      </span>
    </li>
  )
}
