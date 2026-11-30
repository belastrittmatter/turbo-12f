import { Archive, ArrowCounterClockwise, CaretRight, ChatsCircle, Plus } from "@phosphor-icons/react"
import { useState } from "react"
import { Link, useNavigate } from "react-router"

import { SidebarMenu } from "@/components/optics/sidebar"
import { ConversationMenu, ConversationNode } from "@/components/shell/conversation-node"
import { DraftPill } from "@/components/shell/marks"
import { BackHeader, DrillRow, NavLink, NewConversationRow, Panel, focusRing } from "@/components/shell/nav-rows"
import type { DraftEntry, ProjectEntry } from "@/components/shell/sidebar-model"
import type { ConversationActions } from "@/lib/conversation-actions"
import { projectLinks, projectPath } from "@/lib/request-tabs"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"

/** Conversations listed before "Show more"; the one you are in is always listed. */
const SHOWN = 8

type Shared = { pathname: string; collapsed: boolean; onNavigate: () => void }

/** What a client paid for: status, tickets, the work to try and sign off. The rest is the factory's own. */
const CLIENT_PAGES = new Set(["", "board", "deployments"])

/** Inside a project the list is the project's own sections; its conversations are one drill-in away. */
export function ProjectRoot({ entry, pathname, collapsed, client, onNavigate, onOpenConversations }: Shared & { entry: ProjectEntry; client: boolean; onOpenConversations: () => void }) {
  const base = projectPath(entry.name)
  const inConversation = entry.convs.some((c) => pathname.startsWith(`/c/${c.id}`))
  const [overview, ...rest] = client ? projectLinks.filter((l) => CLIENT_PAGES.has(l.path)) : projectLinks
  const row = (l: (typeof projectLinks)[number]) => {
    const to = projectPath(entry.name, l.path)
    const active = l.path ? pathname === to || pathname.startsWith(`${to}/`) : pathname === base || pathname === `${base}/`
    return <NavLink key={l.label} to={to} label={l.label} icon={l.icon} active={active} collapsed={collapsed} onNavigate={onNavigate} />
  }
  return (
    <SidebarMenu className="gap-0.5 px-2 pt-2 group-data-[collapsible=icon]:px-1.5">
      <NewConversationRow to={`/?project=${encodeURIComponent(entry.name)}`} active={false} collapsed={collapsed} onNavigate={onNavigate} />
      <li aria-hidden className="h-1" />
      {overview && row(overview)}
      <DrillRow label="Conversations" icon={ChatsCircle} active={inConversation} collapsed={collapsed} needs={entry.needs} onOpen={onOpenConversations} />
      {rest.map(row)}
    </SidebarMenu>
  )
}

function ArchivedList({ entry, actions, onNavigate }: { entry: ProjectEntry; actions: ConversationActions; onNavigate: () => void }) {
  const [open, setOpen] = useState(false)
  if (entry.archived.length === 0) return null
  return (
    <li className="mt-1">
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

/** The conversations of the project, urgent first. The one you are in opens its own pages under it. */
export function ConversationsPanel({ entry, pathname, actions, onBack, onNavigate }: Omit<Shared, "collapsed"> & { entry: ProjectEntry; actions: ConversationActions; onBack: () => void }) {
  const [showAll, setShowAll] = useState(false)
  const current = entry.convs.find((c) => pathname === `/c/${c.id}` || pathname.startsWith(`/c/${c.id}/`))
  const listed = showAll ? entry.convs : entry.convs.filter((c, i) => i < SHOWN || c.id === current?.id)
  const hidden = entry.convs.length - listed.length
  return (
    <Panel label="Conversations">
      <BackHeader title="Conversations" name="Conversations" onBack={onBack} />
      <ul className="flex flex-col gap-px">
        <li>
          <Link
            to={`/?project=${encodeURIComponent(entry.name)}`}
            onClick={onNavigate}
            className={cn("text-muted-foreground hover:bg-sidebar-accent hover:text-foreground flex min-h-9 items-center gap-2.5 rounded-lg px-2.5 text-sm transition-colors", focusRing)}
          >
            <Plus className="size-4 shrink-0" aria-hidden />
            New conversation
          </Link>
        </li>
        {entry.convs.length === 0 && <li className="text-muted-foreground px-2.5 py-1.5 text-xs">No conversations yet.</li>}
        {listed.map((c) => (
          <ConversationNode key={c.id} conv={c} project={entry.name} current={c.id === current?.id} pathname={pathname} actions={actions} onNavigate={onNavigate} />
        ))}
        {hidden > 0 && (
          <li>
            <button type="button" onClick={() => setShowAll(true)} className={cn("text-muted-foreground hover:bg-sidebar-accent hover:text-foreground min-h-8 w-full rounded-lg px-2.5 text-left text-xs transition-colors", focusRing)}>
              Show {hidden} more
            </button>
          </li>
        )}
        <ArchivedList entry={entry} actions={actions} onNavigate={onNavigate} />
      </ul>
    </Panel>
  )
}

/** The project a new conversation will create, under its temporary name until the project is confirmed. */
export function DraftPanel({ entry, pathname, actions, onNavigate }: Omit<Shared, "collapsed"> & { entry: DraftEntry; actions: ConversationActions }) {
  const navigate = useNavigate()
  const current = pathname === `/c/${entry.conv.id}` || pathname.startsWith(`/c/${entry.conv.id}/`)
  return (
    <Panel label="Draft project">
      <BackHeader
        name={entry.name}
        title={
          <>
            <span className="truncate font-mono text-[0.8125rem]">{entry.name}</span>
            <DraftPill />
          </>
        }
        actions={<ConversationMenu conv={entry.conv} project="" actions={actions} />}
        onBack={() => {
          onNavigate()
          navigate("/projects")
        }}
      />
      <ul className="flex flex-col gap-px">
        <ConversationNode conv={entry.conv} project="" current={current} pathname={pathname} actions={actions} onNavigate={onNavigate} menu={false} />
      </ul>
    </Panel>
  )
}
