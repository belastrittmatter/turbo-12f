import type { ReactNode } from "react"

/** The faint fills behind a ranked row: history is muted, what slowed the work down is amber. */
export const barTone = { passed: "bg-foreground/[0.07]", failed: "bg-warning/30", blocked: "bg-warning/15", share: "bg-foreground/[0.07]" }

/** A ranked row: label left, value right, the share as a faint bar behind. `segments` split the bar (weights). */
export function RankRow({ label, value, extra, width, segments }: { label: ReactNode; value: ReactNode; extra?: ReactNode; width: number; segments: { weight: number; className: string }[] }) {
  const total = segments.reduce((sum, s) => sum + s.weight, 0)
  return (
    <li className="relative flex items-center justify-between gap-4 rounded-md px-2 py-2 text-sm">
      <span aria-hidden className="pointer-events-none absolute inset-y-0 left-0 flex overflow-hidden rounded-md" style={{ width: `${width}%` }}>
        {segments.map((s, i) => (
          <span key={i} className={s.className} style={{ width: `${total > 0 ? (s.weight / total) * 100 : 0}%` }} />
        ))}
      </span>
      <span className="relative flex min-w-0 items-center gap-2">{label}</span>
      <span className="relative flex shrink-0 items-baseline gap-3 tabular-nums">
        {extra}
        <span className="min-w-12 text-right">{value}</span>
      </span>
    </li>
  )
}
