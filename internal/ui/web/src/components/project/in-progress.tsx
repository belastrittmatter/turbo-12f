import { ArrowRight, Plus, Tray } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { ProjectPage } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { inProgress } from "@/components/project/needs"
import { requestStage, stages } from "@/lib/client-view"
import { formatAgo } from "@/lib/format"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"

type Row = ProjectPage["requests"][number]

/** The way from first conversation to going live: the line already driven, the marker where the work stands, dots for what is ahead. */
export function StageTrack({ stage, className }: { stage: number; className?: string }) {
  const last = stages.length - 1
  const at = `${(Math.min(stage, last) / last) * 100}%`
  return (
    <div className={cn("relative h-3", className)} aria-hidden>
      <span className="track-dots absolute inset-x-0 top-1/2 h-1 -translate-y-1/2" />
      <span className="racing-line absolute top-1/2 left-0 h-[3px] -translate-y-1/2 rounded-full" style={{ width: at }} />
      <span className="bg-primary ring-background absolute top-1/2 size-3 -translate-x-1/2 -translate-y-1/2 rounded-full ring-2" style={{ left: at }} />
    </div>
  )
}

function WorkRow({ r }: { r: Row }) {
  const stage = requestStage(r)
  const label = stages[Math.min(stage, stages.length - 1)]?.label ?? ""
  const tryIt = stage === 4
  const parts = r.lanes > 0 ? `${r.lanesDone} of ${r.lanes} ${r.lanes === 1 ? "part" : "parts"} finished` : "not planned yet"
  return (
    <li className="hover:bg-muted/40 relative grid items-center gap-x-6 gap-y-2 px-1 py-3.5 transition-colors sm:grid-cols-[minmax(0,1fr)_13rem_6rem]">
      <div className="min-w-0">
        <Link to={`/c/${r.id}`} className="focus-visible:ring-ring/50 line-clamp-1 rounded font-medium outline-none after:absolute after:inset-0 focus-visible:ring-2">
          {plainTitle(r.title)}
        </Link>
        <p className="text-muted-foreground line-clamp-1 text-sm">{r.now || `Updated ${formatAgo(r.updated)}`}</p>
      </div>
      <div className="min-w-0">
        <StageTrack stage={stage} />
        <p className="text-muted-foreground mt-1.5 text-xs">
          <span className="text-foreground font-medium">{label}</span>, {parts}
        </p>
      </div>
      <span className="text-primary inline-flex items-center gap-1 text-sm font-medium sm:justify-end">
        {tryIt ? "Try it" : "Open"}
        <ArrowRight className="size-4" aria-hidden />
      </span>
    </li>
  )
}

/** Open conversations that do not need a decision right now, most recently touched first. */
export function InProgress({ d, canStart, onStart }: { d: Pick<ProjectPage, "inbox" | "requests">; canStart: boolean; onStart: () => void }) {
  const rows = inProgress(d)

  if (d.requests.length === 0) {
    return (
      <Empty>
        <EmptyHeader>
          <EmptyMedia variant="icon">
            <Tray />
          </EmptyMedia>
          <EmptyTitle>No conversations yet</EmptyTitle>
          <EmptyDescription>{canStart ? "Start your first conversation on this project to plan and build the next change." : "No conversations on this project that you can see yet."}</EmptyDescription>
        </EmptyHeader>
        {canStart && (
          <EmptyContent>
            <Button type="button" onClick={onStart}>
              <Plus aria-hidden /> Start first conversation
            </Button>
          </EmptyContent>
        )}
      </Empty>
    )
  }

  if (rows.length === 0) return null

  return (
    <section aria-labelledby="in-progress">
      <h2 id="in-progress" className="flex items-baseline gap-2 text-lg font-semibold">
        In progress
        <span className="text-muted-foreground text-sm font-normal tabular-nums">{rows.length}</span>
      </h2>
      <ul className="divide-y">
        {rows.map((r) => (
          <WorkRow key={r.id} r={r} />
        ))}
      </ul>
    </section>
  )
}
