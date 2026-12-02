import { ChatCircleText, CircleNotch, Clock, FlagCheckered, HandPalm, Hammer, PauseCircle, Rocket, SealCheck, WarningOctagon, type Icon } from "@phosphor-icons/react"
import type { ReactNode } from "react"

import type { Lane, StepCell } from "@/api/types"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import type { Mood, Reading, Sector, SectorKey } from "@/components/overview/stage"
import { CellIcon, stateInfo, toneClasses } from "@/components/status"
import { formatNumber } from "@/lib/format"
import { cn } from "@/lib/utils"

const sectorIcon: Record<SectorKey, Icon> = { ask: ChatCircleText, confirm: SealCheck, run: Hammer, release: Rocket }

const moodLook: Record<Mood, { marker: string; icon: Icon; iconClass: string; text: string }> = {
  working: { marker: "bg-info", icon: CircleNotch, iconClass: "animate-spin motion-reduce:animate-none", text: "text-info" },
  you: { marker: "bg-primary", icon: HandPalm, iconClass: "", text: "text-foreground" },
  blocked: { marker: "bg-danger", icon: WarningOctagon, iconClass: "", text: "text-danger" },
  waiting: { marker: "bg-foreground", icon: Clock, iconClass: "", text: "text-foreground" },
}

/** A sector's status speaks the same visual language as the step cells of Parts by step. */
const moodCell: Partial<Record<Mood, StepCell>> = { working: "running", blocked: "stopped" }

function Status({ sector }: { sector: Sector }) {
  if (sector.paused) {
    return (
      <p className="text-muted-foreground flex items-start gap-1.5 text-xs font-medium">
        <PauseCircle className="mt-px size-4 shrink-0" weight="fill" aria-hidden />
        <span>{sector.word}</span>
      </p>
    )
  }
  const cell: StepCell | undefined = sector.standing === "done" ? "done" : sector.standing === "ahead" || !sector.mood ? "" : moodCell[sector.mood]
  if (cell !== undefined) {
    return (
      <p className={cn("flex items-center gap-1.5 text-xs", cell === "" || cell === "done" ? "text-muted-foreground" : cn("font-medium", toneClasses[cell === "running" ? "info" : "danger"].text))}>
        <span aria-hidden className="inline-grid">
          <CellIcon cell={cell} className="size-4" />
        </span>
        {sector.word}
      </p>
    )
  }
  const look = moodLook[sector.mood ?? "waiting"]
  return (
    <p className={cn("flex items-start gap-1.5 text-xs font-medium", look.text)}>
      <look.icon className={cn("mt-px size-4 shrink-0", sector.mood === "you" && "text-primary")} weight="fill" aria-hidden />
      <span>{sector.word}</span>
    </p>
  )
}

/** Every part as one segment, coloured by its state, so Run shows how much of the build is through. */
function PartsBar({ lanes }: { lanes: Lane[] }) {
  const by = new Map<string, number>()
  for (const l of lanes) by.set(l.state, (by.get(l.state) ?? 0) + 1)
  const groups = [...by.entries()].sort((a, b) => stateInfo(a[0]).rank - stateInfo(b[0]).rank)
  const summary = groups.map(([s, n]) => `${formatNumber(n)} ${s.toLowerCase()}`).join(", ")
  return (
    <Tooltip>
      <TooltipTrigger render={<div tabIndex={0} role="img" aria-label={`Parts: ${summary}`} className="focus-visible:ring-ring/50 mt-2 flex h-1.5 w-full max-w-48 gap-0.5 rounded-full outline-none focus-visible:ring-2" />}>
        {lanes
          .toSorted((a, b) => stateInfo(a.state).rank - stateInfo(b.state).rank)
          .map((l) => (
            <span key={l.lane} className={cn("h-full flex-1 rounded-full", toneClasses[stateInfo(l.state).tone].bar)} />
          ))}
      </TooltipTrigger>
      <TooltipContent>
        <ul className="space-y-0.5">
          {groups.map(([s, n]) => (
            <li key={s} className="tabular-nums">
              <span className="font-medium">{formatNumber(n)}</span> {s.toLowerCase()}
            </li>
          ))}
        </ul>
      </TooltipContent>
    </Tooltip>
  )
}

const pausedLook = { marker: "bg-muted-foreground", icon: PauseCircle, iconClass: "" }

function Marker({ mood, paused }: { mood: Mood; paused: boolean }) {
  const look = paused ? pausedLook : moodLook[mood]
  return (
    <span className="absolute top-1/2 grid size-6 -translate-x-1/2 -translate-y-1/2 place-items-center">
      {mood === "working" && !paused && <span aria-hidden className="bg-info/40 absolute inset-0 animate-ping rounded-full motion-reduce:hidden" />}
      <span className={cn("text-background ring-card relative grid size-6 place-items-center rounded-full ring-4", look.marker)}>
        <look.icon className={cn("size-3.5", look.iconClass)} weight="bold" aria-hidden />
      </span>
    </span>
  )
}

/**
 * The conversation as a track of four sectors: the line already driven, the marker where the work stands, dots for
 * what is still ahead and a chequered flag at the end. Every sector also says its status in words.
 */
export function PipelineTrack({ reading, lanes, detailed, title, actions, status }: { reading: Reading; lanes: Lane[]; detailed: boolean; title: string; actions?: ReactNode; status?: ReactNode }) {
  const { sectors, here, position, finished, mood } = reading
  const driven = `${position * 100}%`
  return (
    <section aria-labelledby="track-title" className="bg-card relative overflow-hidden rounded-xl border p-4 shadow-xs md:p-5">
      {finished && <span aria-hidden className="chequered pointer-events-none absolute inset-y-0 right-0 w-40 [mask-image:linear-gradient(to_left,black,transparent)]" />}
      <div className="relative flex flex-wrap items-center justify-between gap-x-4 gap-y-2 @max-xl/main:flex-col @max-xl/main:items-start @max-xl/main:gap-y-2.5">
        <h2 id="track-title" className="text-sm font-medium">
          {title}
        </h2>
        {actions && <div className="flex flex-wrap items-center gap-x-2 gap-y-1">{actions}</div>}
      </div>

      <div className="relative mt-5">
        <div className="relative mr-7 h-6">
          <span aria-hidden className="track-dots absolute inset-x-0 top-1/2 h-1 -translate-y-1/2" />
          <span aria-hidden className="racing-line absolute top-1/2 left-0 h-[3px] -translate-y-1/2 rounded-full" style={{ width: driven }} />
          {sectors.map((s, i) => (
            <span key={s.key} aria-hidden className={cn("absolute top-1/2 h-3 w-0.5 -translate-y-1/2 rounded-full", i <= here ? "bg-primary" : "bg-border")} style={{ left: `${i * 25}%` }} />
          ))}
          {!finished && mood !== "done" && (
            <span aria-hidden className="absolute top-0 left-0 h-6" style={{ left: driven }}>
              <Marker mood={mood} paused={reading.paused} />
            </span>
          )}
          <FlagCheckered
            className={cn("absolute top-1/2 -right-7 size-5 -translate-y-1/2", finished ? "text-foreground" : "text-muted-foreground/60")}
            weight={finished ? "fill" : "regular"}
            aria-label={finished ? "Released" : "Finish"}
          />
        </div>

        <ol aria-label="Progress" className="mt-3 grid grid-cols-4 pr-7 @max-xl/main:grid-cols-1 @max-xl/main:divide-y @max-xl/main:pr-0">
          {sectors.map((s) => {
            const Glyph = sectorIcon[s.key]
            return (
              <li
                key={s.key}
                aria-current={s.standing === "here" ? "step" : undefined}
                className="min-w-0 pr-2 @max-xl/main:grid @max-xl/main:grid-cols-[6.5rem_minmax(0,1fr)] @max-xl/main:items-start @max-xl/main:gap-x-3 @max-xl/main:py-2.5 @max-xl/main:pr-0"
              >
                <p className={cn("flex items-center gap-1.5 text-sm font-medium @max-xl/main:leading-4", s.standing === "ahead" && "text-muted-foreground")}>
                  <Glyph className="hidden size-4 shrink-0 sm:block @max-xl/main:block" weight={s.standing === "here" ? "fill" : "regular"} aria-hidden />
                  {s.label}
                </p>
                <div className="mt-1 min-w-0 @max-xl/main:mt-0">
                  <Status sector={s} />
                  {s.key === "run" && lanes.length > 0 && <PartsBar lanes={lanes} />}
                  {detailed && s.fact && <p className="text-muted-foreground mt-1 font-mono text-xs tabular-nums">{s.fact}</p>}
                </div>
              </li>
            )
          })}
        </ol>
      </div>
      <div className="relative mt-4 grid gap-2 empty:hidden">{status}</div>
    </section>
  )
}
