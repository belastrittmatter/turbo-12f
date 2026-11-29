import { Archive, ArrowCounterClockwise, CaretRight, Plus, Rows } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"
import { Link } from "react-router"

import { ConversationNode, PageRow, Rail } from "@/components/shell/conversation-node"
import { DraftPill, NeedsCount } from "@/components/shell/marks"
import type { DraftEntry, ProjectEntry } from "@/components/shell/sidebar-model"
import type { ConversationActions } from "@/lib/conversation-actions"
import { projectLinks, projectPath } from "@/lib/request-tabs"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"

const focusRing = "ring-sidebar-ring outline-none focus-visible:ring-2"
/** Conversations listed before "Show more"; the one you are in is always listed. */
const SHOWN = 6

type Shared = { pathname: string; actions: ConversationActions; onNavigate: () => void }

/** A project, or the draft of one, as a row: a tile, its name, and a caret that opens what is under it. */
function TreeRow({
  to,
  name,
  draft,
  here,
  open,
  needs,
  onToggle,
  onNavigate,
}: {
  to: string
  name: string
  draft: boolean
  here: boolean
  open: boolean
  needs: number
  onToggle: () => void
  onNavigate: () => void
}) {
  return (
    <div className="group/tree relative">
      <Link
        to={to}
        title={name}
        onClick={onNavigate}
        className={cn("hover:bg-sidebar-accent relative flex min-h-9 items-center gap-2.5 rounded-lg py-1.5 pr-9 pl-2.5 text-sm transition-colors", focusRing, here ? "text-foreground font-medium" : "text-sidebar-foreground/85")}
      >
        <span
          aria-hidden
          className={cn(
            "grid size-5 shrink-0 place-items-center rounded-md border font-mono text-[0.6875rem] font-semibold uppercase",
            draft && "border-dashed",
            here ? "border-primary/50 bg-primary/15 text-primary" : "border-sidebar-border bg-sidebar-accent/60 text-sidebar-foreground/80",
          )}
        >
          {name.slice(0, 1)}
        </span>
        <span className="min-w-0 flex-1 truncate font-mono text-[0.8125rem]">{name}</span>
        {draft && <DraftPill />}
        {!open && needs > 0 && <NeedsCount count={needs} label="waiting on you" />}
      </Link>
      <button
        type="button"
        aria-label={open ? `Collapse ${name} conversations` : `Expand ${name} conversations`}
        aria-expanded={open}
        onClick={onToggle}
        className={cn("text-muted-foreground hover:bg-sidebar-border hover:text-foreground absolute top-1 right-1 grid size-7 place-items-center rounded-md transition-colors", focusRing)}
      >
        <CaretRight className={cn("size-3.5 transition-transform", open && "rotate-90")} aria-hidden />
      </button>
    </div>
  )
}

function Branch({ onPath, children }: { onPath: boolean; children: ReactNode }) {
  return (
    <div className="relative mt-0.5 mb-1.5 ml-[1.125rem] pl-2">
      <Rail onPath={onPath} />
      <ul className="flex flex-col gap-px">{children}</ul>
    </div>
  )
}

function LinkRow({ to, icon: Glyph, children, onNavigate }: { to: string; icon: typeof Plus; children: ReactNode; onNavigate: () => void }) {
  return (
    <li>
      <Link to={to} onClick={onNavigate} className={cn("text-muted-foreground hover:bg-sidebar-accent hover:text-foreground flex min-h-8 items-center gap-2.5 rounded-lg px-2.5 text-[0.8125rem] transition-colors", focusRing)}>
        <Glyph className="size-4 shrink-0" aria-hidden />
        {children}
      </Link>
    </li>
  )
}

function ProjectPages({ project, pathname, open, onToggle, onNavigate }: { project: string; pathname: string; open: boolean; onToggle: () => void; onNavigate: () => void }) {
  const base = projectPath(project)
  return (
      <li>
        <button
          type="button"
          aria-expanded={open}
          onClick={onToggle}
          className={cn("text-muted-foreground hover:bg-sidebar-accent hover:text-foreground flex min-h-8 w-full items-center gap-2.5 rounded-lg px-2.5 text-left text-[0.8125rem] transition-colors", focusRing)}
        >
          <Rows className="size-4 shrink-0" aria-hidden />
          <span className="flex-1">Project pages</span>
          <CaretRight className={cn("size-3.5 transition-transform", open && "rotate-90")} aria-hidden />
        </button>
        {open && (
          <ul className="relative mt-px mb-1 ml-4 flex flex-col gap-px pl-2">
            <Rail onPath={pathname === base || pathname.startsWith(`${base}/`)} strong />
            {projectLinks.map((l) => {
              const to = projectPath(project, l.path)
              const active = l.path ? pathname === to || pathname.startsWith(`${to}/`) : pathname === base || pathname === `${base}/`
              return <PageRow key={l.label} to={to} link={l} active={active} onNavigate={onNavigate} />
            })}
          </ul>
        )}
      </li>
  )
}

function ArchivedList({ entry, actions, onNavigate }: { entry: ProjectEntry; actions: ConversationActions; onNavigate: () => void }) {
  const [open, setOpen] = useState(false)
  if (entry.archived.length === 0) return null
  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className={cn("text-muted-foreground hover:bg-sidebar-accent hover:text-foreground flex min-h-8 w-full items-center gap-2.5 rounded-lg px-2.5 text-left text-xs transition-colors", focusRing)}
      >
        <Archive className="size-4 shrink-0" aria-hidden />
        <span className="flex-1">Archived ({entry.archived.length})</span>
        <CaretRight className={cn("size-3.5 transition-transform", open && "rotate-90")} aria-hidden />
      </button>
      {open && (
        <ul className="mt-px flex flex-col gap-px pl-2">
          {entry.archived.map((r) => (
            <li key={r.id} className="flex items-center gap-1">
              <Link to={`/c/${r.id}`} onClick={onNavigate} className={cn("text-muted-foreground hover:text-foreground min-w-0 flex-1 truncate rounded-lg px-2.5 py-1.5 text-xs", focusRing)}>
                {plainTitle(r.title)}
              </Link>
              <button
                type="button"
                aria-label={`Restore ${plainTitle(r.title)}`}
                title="Restore"
                onClick={() => void actions.archive(r.id, false)}
                className={cn("text-muted-foreground hover:bg-sidebar-accent hover:text-foreground grid size-7 shrink-0 place-items-center rounded-md", focusRing)}
              >
                <ArrowCounterClockwise className="size-3.5" aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
    </li>
  )
}

export function ProjectNode({ entry, pathname, actions, onNavigate }: Shared & { entry: ProjectEntry }) {
  const [openOverride, setOpenOverride] = useState<boolean | null>(null)
  const [pagesOverride, setPagesOverride] = useState<boolean | null>(null)
  const [showAll, setShowAll] = useState(false)
  const base = projectPath(entry.name)
  const onRoute = pathname === base || pathname.startsWith(`${base}/`)
  const currentConv = entry.convs.find((c) => pathname === `/c/${c.id}` || pathname.startsWith(`/c/${c.id}/`))
  const here = onRoute || currentConv !== undefined
  const open = openOverride ?? here
  const pagesOpen = pagesOverride ?? onRoute
  const listed = showAll ? entry.convs : entry.convs.filter((c, i) => i < SHOWN || c.id === currentConv?.id)
  const hidden = entry.convs.length - listed.length

  return (
    <li>
      <TreeRow to={base} name={entry.name} draft={false} here={here} open={open} needs={entry.needs} onToggle={() => setOpenOverride(!open)} onNavigate={onNavigate} />
      {open && (
        <Branch onPath={here}>
          {entry.convs.length === 0 && <li className="text-muted-foreground px-2.5 py-1.5 text-xs">No conversations yet.</li>}
          {listed.map((c) => (
            <ConversationNode key={c.id} conv={c} project={entry.name} current={c.id === currentConv?.id} pathname={pathname} actions={actions} onNavigate={onNavigate} />
          ))}
          {hidden > 0 && (
            <li>
              <button type="button" onClick={() => setShowAll(true)} className={cn("text-muted-foreground hover:bg-sidebar-accent hover:text-foreground min-h-8 w-full rounded-lg px-2.5 text-left text-xs transition-colors", focusRing)}>
                Show {hidden} more
              </button>
            </li>
          )}
          <LinkRow to={`/?project=${encodeURIComponent(entry.name)}`} icon={Plus} onNavigate={onNavigate}>
            New conversation
          </LinkRow>
          <ProjectPages project={entry.name} pathname={pathname} open={pagesOpen} onToggle={() => setPagesOverride(!pagesOpen)} onNavigate={onNavigate} />
          <ArchivedList entry={entry} actions={actions} onNavigate={onNavigate} />
        </Branch>
      )}
    </li>
  )
}

/** The project a new conversation will create, listed under its temporary name until the project is confirmed. */
export function DraftNode({ entry, pathname, actions, onNavigate }: Shared & { entry: DraftEntry }) {
  const [openOverride, setOpenOverride] = useState<boolean | null>(null)
  const { conv } = entry
  const current = pathname === `/c/${conv.id}` || pathname.startsWith(`/c/${conv.id}/`)
  const open = openOverride ?? current
  return (
    <li>
      <TreeRow to={`/c/${conv.id}`} name={entry.name} draft here={current} open={open} needs={entry.needs} onToggle={() => setOpenOverride(!open)} onNavigate={onNavigate} />
      {open && (
        <Branch onPath={current}>
          <ConversationNode conv={conv} project="" current={current} pathname={pathname} actions={actions} onNavigate={onNavigate} />
        </Branch>
      )}
    </li>
  )
}
