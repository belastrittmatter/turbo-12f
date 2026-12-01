import { Link } from "react-router"

import type { PinnedProject } from "@/api/types"
import { Tile } from "@/components/ui-kit"

/** Up to six projects the person chose to show. Nothing is drawn when none are pinned. */
export function PinnedProjects({ projects }: { projects: PinnedProject[] }) {
  if (projects.length === 0) return null
  return (
    <Tile id="person-pinned" title="Pinned projects" meta={projects.length}>
      <ul className="grid md:grid-cols-2 md:gap-x-4">
        {projects.map((p) => (
          <li key={p.name}>
            <Link to={`/p/${encodeURIComponent(p.name)}`} className="hover:bg-accent focus-visible:bg-accent -mx-2 flex items-baseline justify-between gap-3 rounded-md px-2 py-1.5 outline-none">
              <span className="truncate font-mono text-sm font-medium">{p.name}</span>
              <span className="text-muted-foreground truncate text-xs">{[p.team, p.repository].filter(Boolean).join(" · ")}</span>
            </Link>
          </li>
        ))}
      </ul>
    </Tile>
  )
}
