import { Plus, Tray } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { ProjectPage } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Tip } from "@/components/optics/tooltip"
import { inProgress } from "@/components/project/needs"
import { Tile } from "@/components/ui-kit"
import { requestStage, stages } from "@/lib/client-view"
import { formatAgo } from "@/lib/format"
import { useLanding } from "@/lib/landing"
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
  const landing = useLanding()
  const stage = requestStage(r)
  const label = stages[Math.min(stage, stages.length - 1)]?.label ?? ""
  return (
    <li className="hover:bg-muted/40 relative grid items-center gap-x-6 gap-y-2 px-4 py-3 transition-colors sm:grid-cols-[minmax(0,1fr)_11rem_3rem]">
      <div className="min-w-0">
        <Link to={landing(r.id)} className="focus-visible:ring-ring/50 line-clamp-1 rounded font-medium outline-none after:absolute after:inset-0 focus-visible:ring-2">
          {plainTitle(r.title)}
        </Link>
        <p className="text-muted-foreground line-clamp-1 text-sm">{r.now || formatAgo(r.updated)}</p>
      </div>
      <div className="min-w-0">
        <StageTrack stage={stage} />
        <p className="mt-1.5 text-xs font-medium">{label}</p>
      </div>
      <Tip label={r.lanes > 0 ? "Parts finished" : "Not planned yet"}>
        <span className="text-muted-foreground relative text-right text-sm tabular-nums">{r.lanes > 0 ? `${r.lanesDone}/${r.lanes}` : "–"}</span>
      </Tip>
    </li>
  )
}

/** Open conversations that do not need a decision right now, most recently touched first. */
export function InProgress({ d, canStart, onStart }: { d: Pick<ProjectPage, "inbox" | "requests">; canStart: boolean; onStart: () => void }) {
  const rows = inProgress(d)

  if (d.requests.length === 0) {
    return (
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <p className="text-muted-foreground flex items-center gap-2 text-sm">
          <Tray className="size-4" aria-hidden /> No conversations yet
        </p>
        {canStart && (
          <Button type="button" size="sm" onClick={onStart}>
            <Plus aria-hidden /> Start first conversation
          </Button>
        )}
      </div>
    )
  }

  if (rows.length === 0) return null

  return (
    <Tile id="in-progress" title="In progress" meta={rows.length} className="overflow-hidden">
      <ul className="-mx-4 -mb-4 divide-y border-t">
        {rows.map((r) => (
          <WorkRow key={r.id} r={r} />
        ))}
      </ul>
    </Tile>
  )
}
