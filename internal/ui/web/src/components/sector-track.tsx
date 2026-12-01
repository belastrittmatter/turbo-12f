import type { CellRun, StepCell } from "@/api/types"
import { Tip } from "@/components/optics/tooltip"
import { cellMeta, toneClasses, type Tone } from "@/components/status"
import { stepLabel } from "@/lib/steps"
import { cn } from "@/lib/utils"

const ring: Record<Tone, string> = {
  neutral: "ring-muted-foreground/30",
  info: "ring-info/30",
  success: "ring-success/30",
  warn: "ring-warning/30",
  danger: "ring-danger/30",
}

/** One sector of a track: a filled dot in the step's tone, a hollow one when not reached, a chequered flag at the end of a finished part. */
export function SectorDot({ cell, here, flag }: { cell: StepCell; here?: boolean; flag?: boolean }) {
  const tone = cellMeta[cell].tone
  return (
    <span
      aria-hidden
      className={cn(
        "block rounded-full",
        flag ? "chequered bg-card border-foreground/50 size-3.5 rounded-[3px] border" : cell === "" ? "bg-card border-muted-foreground/40 size-2 border" : cn("size-2.5", toneClasses[tone].dot),
        here && cn("ring-4", ring[tone]),
      )}
    />
  )
}

/**
 * A part's journey as a racing track: one sector per step. The orchid line is the path already driven, ending on the sector the part
 * is at now; dots are sectors not reached yet; a finished part ends in a chequered flag. `runs` puts a ×N above a step that took more than one try,
 * so leave room above the track when you pass it.
 */
export function SectorTrack({ steps, cells, runs, className }: { steps: string[]; cells: StepCell[]; runs?: CellRun[]; className?: string }) {
  const n = steps.length
  if (n === 0) return null
  const reached = cells.reduce<number>((last, c, i) => (c ? i : last), -1)
  const finished = cells.length === n && cells.every((c) => c === "done")
  const inset = `${50 / n}%`
  return (
    <ol className={cn("relative grid h-5 items-center", className)} style={{ gridTemplateColumns: `repeat(${n}, minmax(0, 1fr))` }} aria-label="Progress, step by step">
      <span aria-hidden className="track-dots absolute top-1/2 h-1 -translate-y-1/2" style={{ left: inset, right: inset }} />
      {reached > 0 && <span aria-hidden className="racing-line absolute top-1/2 h-0.5 -translate-y-1/2 rounded-full" style={{ left: inset, width: `${(reached * 100) / n}%` }} />}
      {steps.map((s, i) => {
        const cell = cells[i] ?? ""
        const run = runs?.[i]
        const attempts = run?.attempts ?? 0
        return (
          <Tip key={s} label={`${stepLabel(s)}: ${cellMeta[cell].label}`}>
            <li className="relative z-10 grid place-items-center">
              <SectorDot cell={cell} here={i === reached && !finished} flag={finished && i === n - 1} />
              {attempts > 1 && (
                <span aria-hidden className={cn("absolute bottom-full left-1/2 -translate-x-1/2 text-[0.625rem] leading-none font-medium tabular-nums", (run?.sentBack ?? 0) > 0 ? "text-warning" : "text-muted-foreground")}>
                  ×{attempts}
                </span>
              )}
              <span className="sr-only">
                {stepLabel(s)}: {cellMeta[cell].label}
              </span>
            </li>
          </Tip>
        )
      })}
    </ol>
  )
}
