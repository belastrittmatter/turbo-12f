import { MapPin } from "@phosphor-icons/react"
import { useState } from "react"

import { Badge } from "@/components/optics/badge"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { CompareViewer } from "./compare-viewer"
import { evidenceUrl, findingOf, pairAlt, pairKey, pairTitle, type Pair } from "./pairs"
import { usePins } from "./pins"
import { ShotImage } from "./shot"

/** The conversation's screens that changed, one card each. A card opens the before and after viewer. */
export function SnapshotGrid({ id, project, pairs }: { id: string; project: string; pairs: Pair[] }) {
  const pins = usePins()
  const [open, setOpen] = useState<number | null>(null)
  return (
    <>
      <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {pairs.map((p, i) => {
          const side = p.after ? "after" : "before"
          const title = pairTitle(p)
          const finding = findingOf(p)
          const name = <span className="font-medium">{title}</span>
          return (
            <li key={pairKey(p)} className="bg-muted/30 flex flex-col gap-2 rounded-lg border p-2.5">
              <button
                type="button"
                onClick={() => setOpen(i)}
                className="bg-muted focus-visible:ring-ring/50 block aspect-[4/3] w-full cursor-zoom-in overflow-hidden rounded border outline-none focus-visible:ring-2"
                aria-label={`Compare before and after: ${title}`}
              >
                <ShotImage src={evidenceUrl(id, p[side])} alt={pairAlt(p, side)} />
              </button>
              <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1 text-xs">
                {finding ? (
                  <Tooltip>
                    <TooltipTrigger render={<span tabIndex={0} className="min-w-0" />}>{name}</TooltipTrigger>
                    <TooltipContent className="max-w-80">{finding}</TooltipContent>
                  </Tooltip>
                ) : (
                  name
                )}
                <span className="flex shrink-0 items-center gap-1.5">
                  {pins.count(p) > 0 && (
                    <span className="text-muted-foreground inline-flex items-center gap-1 tabular-nums">
                      <MapPin className="size-3.5" aria-hidden />
                      {pins.count(p)}
                      <span className="sr-only">{pins.count(p) === 1 ? "comment" : "comments"}</span>
                    </span>
                  )}
                  {p.before && p.after && (
                    <Badge variant="outline" className="text-[0.625rem]">
                      Before/After
                    </Badge>
                  )}
                </span>
              </div>
            </li>
          )
        })}
      </ul>
      {open !== null && pairs[open] && <CompareViewer id={id} project={project} pairs={pairs} index={open} pins={pins} onIndex={setOpen} onClose={() => setOpen(null)} />}
    </>
  )
}
