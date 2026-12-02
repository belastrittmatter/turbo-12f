import { Archive, ArrowCounterClockwise, CaretRight, ChatsCircle } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import { SidebarMenu } from "@/components/optics/sidebar"
import { ConversationNode } from "@/components/shell/conversation-node"
import { BackHeader, DrillRow, NavLink, Panel, focusRing } from "@/components/shell/nav-rows"
import type { Scope } from "@/components/shell/sidebar-model"
import type { ConversationActions } from "@/lib/conversation-actions"
import { useLanding } from "@/lib/landing"
import { projectLinks, projectPath, projectSettingsLink, projectSettingsLinks } from "@/lib/request-tabs"
import { useApp } from "@/lib/store"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

/** Conversations listed before "Show more"; the one you are in is always listed. */
const SHOWN = 8

type Shared = { pathname: string; collapsed: boolean; onNavigate: () => void }

/** What a client paid for: status, tickets, the work to try and sign off. The rest is the factory's own. */
const CLIENT_PAGES = new Set(["", "board", "deployments"])

/** Why a section of a draft project cannot be opened yet. */
const NOT_YET = "Available once the project is confirmed"

/**
 * Inside a project the list is the project's own sections; its conversations are one drill-in away. A draft project
 * has the same list in the same order: the sections that need the repository wait, greyed, until it is confirmed.
 */
export function ProjectRoot({ entry, pathname, collapsed, client, onNavigate, onOpenConversations, onOpenSettings }: Shared & { entry: Scope; client: boolean; onOpenConversations: () => void; onOpenSettings: () => void }) {
  const draft = entry.kind === "draft"
  const base = projectPath(entry.name)
  const inConversation = entry.convs.some((c) => pathname.startsWith(`/c/${c.id}`))
  const settings = projectPath(entry.name, "settings")
  const inSettings = !draft && (pathname === settings || pathname.startsWith(`${settings}/`))
  const [overview, ...rest] = (client ? projectLinks.filter((l) => CLIENT_PAGES.has(l.path)) : projectLinks).filter((l) => l !== projectSettingsLink)
  const row = (l: (typeof projectLinks)[number]) => {
    const to = projectPath(entry.name, l.path)
    const active = !draft && (l.path ? pathname === to || pathname.startsWith(`${to}/`) : pathname === base || pathname === `${base}/`)
    return <NavLink key={l.label} to={to} label={l.label} icon={l.icon} active={active} collapsed={collapsed} onNavigate={onNavigate} unavailable={draft ? NOT_YET : undefined} />
  }
  return (
    <SidebarMenu className="gap-0.5 px-2 pt-2 group-data-[collapsible=icon]:px-1.5">
      {overview && row(overview)}
      <DrillRow label="Conversations" icon={ChatsCircle} active={inConversation} collapsed={collapsed} needs={entry.needs} onOpen={onOpenConversations} />
      {rest.map(row)}
      {!client &&
        (draft ? (
          row(projectSettingsLink)
        ) : (
          <DrillRow label={projectSettingsLink.label} icon={projectSettingsLink.icon} active={inSettings} collapsed={collapsed} onOpen={onOpenSettings} />
        ))}
    </SidebarMenu>
  )
}

/** The project's settings, one row per page, under a back header: the same shape as a conversation's settings. */
export function ProjectSettingsPanel({ entry, pathname, onBack, onNavigate }: Omit<Shared, "collapsed"> & { entry: Scope; onBack: () => void }) {
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  return (
    <Panel label="Project settings">
      <BackHeader title="Settings" name="Settings" onBack={onBack} />
      <SidebarMenu className="gap-0.5">
        {projectSettingsLinks
          .filter((l) => operator || !l.operatorOnly)
          .map((l) => {
            const to = projectPath(entry.name, l.path)
            return <NavLink key={l.path} collapsed={false} to={to} label={l.label} icon={l.icon} active={pathname === to} onNavigate={onNavigate} />
          })}
      </SidebarMenu>
    </Panel>
  )
}

function ArchivedList({ entry, actions, onNavigate }: { entry: Scope; actions: ConversationActions; onNavigate: () => void }) {
  const [open, setOpen] = useState(false)
  const landing = useLanding()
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
              <Link to={landing(r.id)} onClick={onNavigate} className={cn("text-muted-foreground hover:text-foreground min-w-0 flex-1 truncate rounded-lg px-2.5 py-1.5 text-xs", focusRing)}>
                {plainTitle(r.title)}
              </Link>
              <Tip label="Restore">
                <button
                  type="button"
                  aria-label={`Restore ${plainTitle(r.title)}`}
                  onClick={() => void actions.archive(r.id, false)}
                  className={cn("text-muted-foreground hover:bg-sidebar-accent hover:text-foreground grid size-7 shrink-0 place-items-center rounded-md", focusRing)}
                >
                  <ArrowCounterClockwise className="size-3.5" aria-hidden />
                </button>
              </Tip>
            </li>
          ))}
        </ul>
      )}
    </li>
  )
}

/** The conversations of the project, urgent first. The one you are in opens its own pages under it. */
export function ConversationsPanel({ entry, pathname, actions, onBack, onNavigate }: Omit<Shared, "collapsed"> & { entry: Scope; actions: ConversationActions; onBack: () => void }) {
  const [showAll, setShowAll] = useState(false)
  const current = entry.convs.find((c) => pathname === `/c/${c.id}` || pathname.startsWith(`/c/${c.id}/`))
  const listed = showAll ? entry.convs : entry.convs.filter((c, i) => i < SHOWN || c.id === current?.id)
  const hidden = entry.convs.length - listed.length
  return (
    <Panel label="Conversations">
      <BackHeader title="Conversations" name="Conversations" onBack={onBack} />
      <ul className="flex flex-col gap-px">
        {entry.convs.length === 0 && <li className="text-muted-foreground px-2.5 py-1.5 text-xs">No conversations yet.</li>}
        {listed.map((c) => (
          <ConversationNode key={c.id} conv={c} project={entry.kind === "draft" ? "" : entry.name} current={c.id === current?.id} pathname={pathname} actions={actions} onNavigate={onNavigate} />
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
