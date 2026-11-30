import { PushPin } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { PinnedProject } from "@/api/types"

/** Up to six projects the person chose to show. A hairline list, not a wall of cards. */
export function PinnedProjects({ projects, self }: { projects: PinnedProject[]; self: boolean }) {
  if (projects.length === 0) {
    return self ? (
      <section aria-label="Pinned projects">
        <h2 className="text-base font-semibold">Pinned projects</h2>
        <p className="text-muted-foreground mt-1 text-sm">Pin the projects you want others to see first, with Edit profile.</p>
      </section>
    ) : null
  }
  return (
    <section aria-label="Pinned projects">
      <h2 className="flex items-center gap-2 text-base font-semibold">
        <PushPin aria-hidden className="text-muted-foreground size-4" /> Pinned projects
      </h2>
      <ul className="divide-border mt-2 grid divide-y border-y md:grid-cols-2 md:gap-x-8 md:divide-y-0 md:border-y-0">
        {projects.map((p) => (
          <li key={p.name} className="md:border-b">
            <Link to={`/p/${encodeURIComponent(p.name)}`} className="hover:bg-accent focus-visible:bg-accent grid gap-0.5 rounded-md px-2 py-2.5 outline-none">
              <span className="truncate text-sm font-medium">{p.name}</span>
              <span className="text-muted-foreground truncate text-xs">{[p.team, p.repository].filter(Boolean).join(" · ") || "Project"}</span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}
