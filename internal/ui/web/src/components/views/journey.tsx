import { Check, ChatCircleText, Eye, Hammer, ListChecks, MagnifyingGlass, Rocket, type Icon } from "@phosphor-icons/react"

import { allDone, stages, type StageKey } from "@/lib/client-view"
import { formatNumber } from "@/lib/format"
import { cn } from "@/lib/utils"

const icons: Record<StageKey, Icon> = {
  discuss: ChatCircleText,
  plan: ListChecks,
  build: Hammer,
  check: MagnifyingGlass,
  preview: Eye,
  release: Rocket,
}

type Station = "passed" | "here" | "ahead"

/** A conversation stands at one stage: every earlier stage is passed, every later one is ahead. */
export function conversationStations(current: number): Station[] {
  return stages.map((_, i) => (i < current ? "passed" : i === current ? "here" : "ahead"))
}

/** A project has many pieces of work: a stage holds work when any piece is there, and stages before the furthest piece are passed. */
export function projectStations(counts: number[]): Station[] {
  const furthest = stages.findLastIndex((_, i) => (counts[i] ?? 0) > 0)
  const delivered = counts[allDone] ?? 0
  return stages.map((_, i) => ((counts[i] ?? 0) > 0 ? "here" : i < furthest || delivered > 0 ? "passed" : "ahead"))
}

const dot: Record<Station, string> = {
  passed: "bg-emerald-500 text-white",
  here: "bg-foreground text-background ring-4 ring-foreground/15",
  ahead: "bg-muted text-muted-foreground",
}

/** Where work is on the way from first conversation to going live. */
export function Journey({ stations, notes, label }: { stations: Station[]; notes?: (string | null)[]; label: string }) {
  return (
    <ol aria-label={label} className="grid grid-cols-2 gap-x-3 gap-y-5 sm:grid-cols-3 lg:grid-cols-6">
      {stages.map((s, i) => {
        const st = stations[i] ?? "ahead"
        const Glyph = icons[s.key]
        const note = notes?.[i]
        return (
          <li key={s.key} aria-current={st === "here" ? "step" : undefined} className="relative flex min-w-0 flex-col gap-2 lg:items-start">
            {i < stages.length - 1 && (
              <span
                aria-hidden
                className={cn("absolute top-5 left-12 hidden h-0.5 w-[calc(100%-2.5rem)] -translate-y-1/2 rounded-full lg:block", st === "passed" ? "bg-emerald-500" : "bg-border")}
              />
            )}
            <span className={cn("relative grid size-10 place-items-center rounded-full transition-colors", dot[st])}>
              {st === "passed" ? <Check className="size-5" weight="bold" aria-hidden /> : <Glyph className="size-5" weight={st === "here" ? "fill" : "regular"} aria-hidden />}
            </span>
            <div className="min-w-0">
              <p className={cn("text-sm font-medium", st === "ahead" && "text-muted-foreground")}>
                {s.label}
                <span className="sr-only">{st === "passed" ? " (done)" : st === "here" ? " (you are here)" : " (still ahead)"}</span>
              </p>
              <p className="text-muted-foreground text-xs text-pretty">{s.hint}</p>
              {note && <p className="mt-1 text-xs font-medium tabular-nums">{note}</p>}
            </div>
          </li>
        )
      })}
    </ol>
  )
}

export function stageNotes(counts: number[]): (string | null)[] {
  return stages.map((_, i) => {
    const n = counts[i] ?? 0
    if (i === stages.length - 1) {
      const delivered = counts[allDone] ?? 0
      return n + delivered > 0 ? `${formatNumber(delivered)} delivered${n > 0 ? `, ${formatNumber(n)} ready` : ""}` : null
    }
    return n > 0 ? `${formatNumber(n)} ${n === 1 ? "piece of work" : "pieces of work"}` : null
  })
}
