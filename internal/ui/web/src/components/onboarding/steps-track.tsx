import { Check } from "@phosphor-icons/react"

import { cn } from "@/lib/utils"

export type TrackStep = { id: string; title: string; /** The step holds something that needs fixing. */ problem?: boolean }

/**
 * The steps of a setup as a short track: the racing line covers the steps already driven, the step you are on is solid
 * orchid, and the dots are the steps still ahead. Every step stays reachable by keyboard and pointer.
 */
export function StepsTrack({ label, steps, current, onSelect }: { label: string; steps: TrackStep[]; current: number; onSelect: (index: number) => void }) {
  // Five labels do not fit a phone: the others shrink to their number.
  const crowded = steps.length > 3
  return (
    <nav aria-label={label}>
      <ol className="flex gap-2">
        {steps.map((s, i) => {
          const here = i === current
          return (
            <li key={s.id} className="min-w-0 flex-1">
              <button
                type="button"
                aria-current={here ? "step" : undefined}
                onClick={() => onSelect(i)}
                className="focus-visible:ring-ring/50 group block w-full rounded-md pb-1 text-left outline-none focus-visible:ring-2"
              >
                <span aria-hidden className={cn("block h-1 rounded-full", i < current ? "racing-line" : here ? "bg-primary" : "track-dots")} />
                <span
                  className={cn(
                    "mt-2 flex items-center gap-1.5 text-xs transition-colors",
                    here ? "text-foreground font-semibold" : s.problem ? "text-danger font-medium" : "text-muted-foreground group-hover:text-foreground",
                  )}
                >
                  {i < current && !s.problem ? <Check className="text-primary size-3 shrink-0" weight="bold" aria-hidden /> : <span className="tabular-nums">{i + 1}</span>}
                  <span className={cn("truncate", crowded && !here && "max-sm:sr-only")}>{s.title}</span>
                  {s.problem && !here && <span className="sr-only"> needs fixing</span>}
                </span>
              </button>
            </li>
          )
        })}
      </ol>
    </nav>
  )
}
