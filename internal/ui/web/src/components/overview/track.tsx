import { ChatCircleText, CheckCircle, CircleDashed, CircleNotch, Clock, FlagCheckered, HandPalm, Hammer, Rocket, SealCheck, WarningOctagon, type Icon } from "@phosphor-icons/react"
import type { ReactNode } from "react"

import type { Mood, Reading, Sector, SectorKey } from "@/components/overview/stage"
import { cn } from "@/lib/utils"

const sectorIcon: Record<SectorKey, Icon> = { ask: ChatCircleText, confirm: SealCheck, run: Hammer, release: Rocket }

const moodLook: Record<Mood, { marker: string; icon: Icon; iconClass: string; text: string }> = {
  working: { marker: "bg-info", icon: CircleNotch, iconClass: "animate-spin motion-reduce:animate-none", text: "text-info" },
  you: { marker: "bg-primary", icon: HandPalm, iconClass: "", text: "text-foreground" },
  blocked: { marker: "bg-danger", icon: WarningOctagon, iconClass: "", text: "text-danger" },
  waiting: { marker: "bg-foreground", icon: Clock, iconClass: "", text: "text-foreground" },
}

const youIcon = "text-primary"

function Status({ sector }: { sector: Sector }) {
  if (sector.standing === "done") {
    return (
      <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
        <CheckCircle className="text-success size-4 shrink-0" weight="fill" aria-hidden />
        {sector.word}
      </p>
    )
  }
  if (sector.standing === "ahead" || !sector.mood) {
    return (
      <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
        <CircleDashed className="size-4 shrink-0" aria-hidden />
        {sector.word}
      </p>
    )
  }
  const look = moodLook[sector.mood]
  return (
    <p className={cn("flex items-start gap-1.5 text-xs font-medium", look.text)}>
      <look.icon className={cn("mt-px size-4 shrink-0", sector.mood === "you" && youIcon, look.iconClass)} weight={sector.mood === "working" ? "bold" : "fill"} aria-hidden />
      <span>{sector.word}</span>
    </p>
  )
}

function Marker({ mood }: { mood: Mood }) {
  const look = moodLook[mood]
  return (
    <span className="absolute top-1/2 grid size-6 -translate-x-1/2 -translate-y-1/2 place-items-center">
      {mood === "working" && <span aria-hidden className="bg-info/40 absolute inset-0 animate-ping rounded-full motion-reduce:hidden" />}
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
export function PipelineTrack({ reading, detailed, title, actions, status }: { reading: Reading; detailed: boolean; title: string; actions?: ReactNode; status?: ReactNode }) {
  const { sectors, here, position, finished, mood } = reading
  const driven = `${position * 100}%`
  return (
    <section aria-labelledby="track-title" className="bg-card relative overflow-hidden rounded-xl border p-4 shadow-xs md:p-5">
      {finished && <span aria-hidden className="chequered pointer-events-none absolute inset-y-0 right-0 w-40 [mask-image:linear-gradient(to_left,black,transparent)]" />}
      <div className="relative flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <h2 id="track-title" className="text-sm font-medium">
          {title}
        </h2>
        {actions && <div className="flex flex-wrap items-center gap-1">{actions}</div>}
      </div>

      <div className="relative mt-5 pr-7">
        <div className="relative h-6">
          <span aria-hidden className="track-dots absolute inset-x-0 top-1/2 h-1 -translate-y-1/2" />
          <span aria-hidden className="racing-line absolute top-1/2 left-0 h-[3px] -translate-y-1/2 rounded-full" style={{ width: driven }} />
          {sectors.map((s, i) => (
            <span key={s.key} aria-hidden className={cn("absolute top-1/2 h-3 w-0.5 -translate-y-1/2 rounded-full", i <= here ? "bg-primary" : "bg-border")} style={{ left: `${i * 25}%` }} />
          ))}
          {!finished && mood !== "done" && (
            <span aria-hidden className="absolute top-0 left-0 h-6" style={{ left: driven }}>
              <Marker mood={mood} />
            </span>
          )}
          <FlagCheckered
            className={cn("absolute top-1/2 -right-7 size-5 -translate-y-1/2", finished ? "text-foreground" : "text-muted-foreground/60")}
            weight={finished ? "fill" : "regular"}
            aria-label={finished ? "Released" : "Finish"}
          />
        </div>

        <ol aria-label="Progress" className="mt-3 grid grid-cols-4">
          {sectors.map((s) => {
            const Glyph = sectorIcon[s.key]
            return (
              <li key={s.key} aria-current={s.standing === "here" ? "step" : undefined} className="min-w-0 pr-2">
                <p className={cn("flex items-center gap-1.5 text-sm font-medium", s.standing === "ahead" && "text-muted-foreground")}>
                  <Glyph className="hidden size-4 shrink-0 sm:block" weight={s.standing === "here" ? "fill" : "regular"} aria-hidden />
                  {s.label}
                </p>
                <div className="mt-1">
                  <Status sector={s} />
                </div>
                {detailed && s.fact && <p className="text-muted-foreground mt-1 font-mono text-xs tabular-nums">{s.fact}</p>}
              </li>
            )
          })}
        </ol>
      </div>
      <div className="relative mt-4 grid gap-2 empty:hidden">{status}</div>
    </section>
  )
}
