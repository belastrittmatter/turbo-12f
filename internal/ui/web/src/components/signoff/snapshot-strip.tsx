import { useState } from "react"

import { Tip } from "@/components/optics/tooltip"
import { CompareViewer } from "./compare-viewer"
import { evidenceUrl, findingOf, pairAlt, pairKey, pairTitle, type Pair } from "./pairs"
import { usePins } from "./pins"
import { ShotImage } from "./shot"

const SHOWN = 3

/** The first few screens that changed, one thumbnail each in a row. A thumbnail opens the before and after viewer, which pages through all of them. */
export function SnapshotStrip({ id, project, pairs }: { id: string; project: string; pairs: Pair[] }) {
  const pins = usePins()
  const [open, setOpen] = useState<number | null>(null)
  return (
    <>
      <ul className="grid grid-cols-3 gap-3">
        {pairs.slice(0, SHOWN).map((p, i) => {
          const side = p.after ? "after" : "before"
          const title = pairTitle(p)
          return (
            <li key={pairKey(p)} className="min-w-0">
              <Tip label={findingOf(p) ? `${title}: ${findingOf(p)}` : title}>
                <button
                  type="button"
                  onClick={() => setOpen(i)}
                  className="bg-muted focus-visible:ring-ring/50 block aspect-[4/3] w-full cursor-zoom-in overflow-hidden rounded-lg border outline-none focus-visible:ring-2"
                  aria-label={`Compare before and after: ${title}`}
                >
                  <ShotImage src={evidenceUrl(id, p[side])} alt={pairAlt(p, side)} compact />
                </button>
              </Tip>
            </li>
          )
        })}
      </ul>
      {open !== null && pairs[open] && <CompareViewer id={id} project={project} pairs={pairs} index={open} pins={pins} onIndex={setOpen} onClose={() => setOpen(null)} />}
    </>
  )
}
