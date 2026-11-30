import { Archive, ArrowCounterClockwise, CaretRight } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import { api } from "@/api/client"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { fetchHome } from "@/lib/home"
import { refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

/** Projects an Operator archived; they stay out of the lists until restored. */
export function ArchivedProjects() {
  const archived = useApp((s) => s.home?.archivedProjects)
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [open, setOpen] = useState(false)
  const [restoring, setRestoring] = useState<string | null>(null)
  const list = operator ? (archived ?? []) : []
  if (list.length === 0) return null

  const restore = async (name: string) => {
    setRestoring(name)
    try {
      const res = await api.post<{ notice?: string }>(`/api/p/${encodeURIComponent(name)}/archive`, { archived: "0" })
      await Promise.all([fetchHome().catch(() => undefined), refreshProjects()])
      toast.success(res.notice ?? `Restored ${name}.`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : `Could not restore ${name}.`)
    } finally {
      setRestoring(null)
    }
  }

  return (
    <section aria-labelledby="all-projects-archived">
      <h2 id="all-projects-archived" className="text-base font-semibold">
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen((v) => !v)}
          className="focus-visible:ring-ring/50 -ml-1 flex items-center gap-2 rounded-md px-1 py-0.5 outline-none focus-visible:ring-2"
        >
          <Archive className="text-muted-foreground size-4" aria-hidden />
          Archived
          <span className="text-muted-foreground text-sm font-normal tabular-nums">{list.length}</span>
          <CaretRight className={cn("text-muted-foreground size-3.5 transition-transform", open && "rotate-90")} aria-hidden />
        </button>
      </h2>
      {open && (
        <ul className="mt-1 divide-y">
          {list.map((p) => (
            <li key={p.name} className="flex items-center gap-3 py-2">
              <Link to={`/p/${encodeURIComponent(p.name)}`} className="focus-visible:ring-ring/50 min-w-0 flex-1 truncate rounded-sm font-mono text-[0.8125rem] outline-none hover:underline focus-visible:ring-2">
                {p.name}
              </Link>
              <Button type="button" variant="outline" size="sm" disabled={restoring === p.name} aria-label={`Restore ${p.name}`} onClick={() => void restore(p.name)}>
                <ArrowCounterClockwise aria-hidden /> Restore
              </Button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
