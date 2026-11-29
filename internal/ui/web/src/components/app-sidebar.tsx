import { Archive, ArrowClockwise, ArrowCounterClockwise, CaretRight, Eye, FolderPlus, Gauge, NotePencil, PlugsConnected, Plus, SidebarSimple, type Icon } from "@phosphor-icons/react"
import { Fragment, useEffect, useState } from "react"
import { Link, useLocation, useNavigate } from "react-router"

import { api } from "@/api/client"
import { useApprovals, useObserver } from "@/api/observer"
import type { Session } from "@/api/types"
import { Brand } from "@/components/brand"
import { ConnectProjectDialog } from "@/components/connect-project-dialog"
import { toast } from "@/components/optics/sonner"
import { Sidebar, SidebarContent, SidebarHeader, SidebarMenu, SidebarMenuButton, SidebarMenuItem, SidebarRail, useSidebar } from "@/components/optics/sidebar"
import { NeedsCount, RowEdge } from "@/components/shell/marks"
import { DraftNode, ProjectNode } from "@/components/shell/project-node"
import { useSidebarModel, type DraftEntry, type ProjectEntry } from "@/components/shell/sidebar-model"
import { TeamSwitcher } from "@/components/shell/team-switcher"
import { usePlace } from "@/components/shell/use-place"
import { fetchHome } from "@/lib/home"
import { useConversationActions } from "@/lib/conversation-actions"
import { refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { useTeamScope } from "@/lib/team-scope"
import { cn } from "@/lib/utils"

type SignedIn = Extract<Session, { signedIn: true }>

const EARLY_PROJECTS_MS = 1000
/** While you are in a draft, its temporary name can change under you (you confirm the repository name). */
const DRAFT_REFRESH_MS = 20_000

const rail =
  "group-data-[collapsible=icon]:size-10! group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:gap-0 group-data-[collapsible=icon]:p-0! group-data-[collapsible=icon]:data-active:bg-sidebar-primary group-data-[collapsible=icon]:data-active:text-sidebar-primary-foreground"
const railIcon = "size-[18px] shrink-0 group-data-[collapsible=icon]:size-5"
const railLabel = "truncate group-data-[collapsible=icon]:hidden"
const iconButton =
  "text-muted-foreground hover:bg-sidebar-accent hover:text-foreground ring-sidebar-ring grid size-7 place-items-center rounded-md outline-hidden transition-colors focus-visible:ring-2 disabled:pointer-events-none disabled:opacity-40"

function useHomeSync() {
  const hasHome = useApp((s) => s.home !== null)
  const place = usePlace()
  useEffect(() => {
    if (hasHome) return
    const ctl = new AbortController()
    void fetchHome(ctl.signal).catch(() => undefined)
    // The home page can take seconds on a large workspace; the light project list fills the sidebar meanwhile.
    const early = setTimeout(() => void refreshProjects(), EARLY_PROJECTS_MS)
    return () => {
      clearTimeout(early)
      ctl.abort()
    }
  }, [hasHome])
  const inDraft = place.kind === "draft"
  useEffect(() => {
    if (!inDraft) return
    const timer = setInterval(() => {
      if (document.visibilityState !== "hidden") void fetchHome().catch(() => undefined)
    }, DRAFT_REFRESH_MS)
    return () => clearInterval(timer)
  }, [inDraft])
}

function WorkspaceLink({
  to,
  label,
  icon: Glyph,
  active,
  collapsed,
  onNavigate,
  needs = 0,
  live,
}: {
  to: string
  label: string
  icon: Icon
  active: boolean
  collapsed: boolean
  onNavigate: () => void
  needs?: number
  live?: string
}) {
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        isActive={active}
        tooltip={label}
        className={cn(rail, "relative h-9 gap-2.5 px-2.5 text-sm")}
        render={<Link to={to} aria-label={collapsed ? label : undefined} aria-current={active ? "page" : undefined} onClick={onNavigate} />}
      >
        {!collapsed && <RowEdge active={active} needs={false} />}
        <Glyph className={cn(railIcon, !active && "text-muted-foreground")} weight={active ? "fill" : "regular"} aria-hidden />
        <span className={cn(railLabel, "flex-1")}>{label}</span>
        {!collapsed && live && live !== "off" && <span aria-hidden className={cn("size-2 shrink-0 rounded-full", live === "deciding" ? "animate-pulse bg-info" : "bg-success")} />}
        {!collapsed && needs > 0 && <NeedsCount count={needs} label="waiting on you" />}
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
}

function NewConversation({ collapsed, active, onNavigate }: { collapsed: boolean; active: boolean; onNavigate: () => void }) {
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        tooltip="New conversation"
        className={cn(rail, "border-primary/30 bg-primary/12 text-primary hover:bg-primary/20 hover:text-primary active:bg-primary/20 active:text-primary data-active:bg-primary/20 data-active:text-primary h-9 gap-2.5 border px-2.5 text-sm font-medium")}
        render={<Link to="/" aria-label={collapsed ? "New conversation" : undefined} aria-current={active ? "page" : undefined} onClick={onNavigate} />}
      >
        <NotePencil className={railIcon} weight="bold" aria-hidden />
        <span className={railLabel}>New conversation</span>
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
}

function ArchivedProjects({ onNavigate }: { onNavigate: () => void }) {
  const archived = useApp((s) => s.home?.archivedProjects)
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const { pathname } = useLocation()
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
    <li className="mt-1">
      <button
        type="button"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className="text-muted-foreground hover:bg-sidebar-accent hover:text-foreground ring-sidebar-ring flex min-h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-left text-xs outline-hidden transition-colors focus-visible:ring-2"
      >
        <Archive className="size-4 shrink-0" aria-hidden />
        <span className="flex-1">Archived ({list.length})</span>
        <CaretRight className={cn("size-3.5 transition-transform", open && "rotate-90")} aria-hidden />
      </button>
      {open && (
        <ul className="mt-px flex flex-col gap-px pl-2">
          {list.map((ap) => (
            <li key={ap.name} className="flex items-center gap-1">
              <Link
                to={`/p/${encodeURIComponent(ap.name)}`}
                onClick={onNavigate}
                aria-current={pathname.startsWith(`/p/${encodeURIComponent(ap.name)}`) ? "page" : undefined}
                className="text-muted-foreground hover:text-foreground ring-sidebar-ring min-w-0 flex-1 truncate rounded-lg px-2.5 py-1.5 font-mono text-xs outline-hidden focus-visible:ring-2"
              >
                {ap.name}
              </Link>
              <button type="button" disabled={restoring === ap.name} aria-label={`Restore ${ap.name}`} title={`Restore ${ap.name}`} onClick={() => void restore(ap.name)} className={iconButton}>
                <ArrowCounterClockwise className="size-3.5" aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
    </li>
  )
}

/** Collapsed to icons: one tile per project; a draft's tile is dashed. */
function ProjectTiles({ drafts, projects, pathname }: { drafts: DraftEntry[]; projects: ProjectEntry[]; pathname: string }) {
  const tile = (key: string, to: string, name: string, active: boolean, draft: boolean) => (
    <SidebarMenuItem key={key}>
      <SidebarMenuButton isActive={active} tooltip={draft ? `${name} (draft)` : name} className={rail} render={<Link to={to} aria-label={draft ? `${name} (draft)` : name} aria-current={active ? "page" : undefined} />}>
        <span
          aria-hidden
          className={cn(
            "grid size-6 place-items-center rounded-md border font-mono text-xs font-semibold uppercase",
            draft && "border-dashed",
            active ? "border-transparent text-sidebar-primary-foreground" : "border-sidebar-border bg-sidebar-accent/60 text-sidebar-foreground/80",
          )}
        >
          {name.slice(0, 1)}
        </span>
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
  return (
    <>
      {drafts.map((d) => tile(`draft:${d.conv.id}`, `/c/${d.conv.id}`, d.name, pathname.startsWith(`/c/${d.conv.id}`), true))}
      {projects.map((p) => tile(p.name, `/p/${encodeURIComponent(p.name)}`, p.name, pathname === `/p/${encodeURIComponent(p.name)}` || pathname.startsWith(`/p/${encodeURIComponent(p.name)}/`) || p.convs.some((c) => pathname.startsWith(`/c/${c.id}`)), false))}
    </>
  )
}

function ProjectTree({ user, collapsed, onNavigate }: { user: SignedIn; collapsed: boolean; onNavigate: () => void }) {
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const scope = useTeamScope()
  const seen = useApp((s) => s.seen)
  const archivedCount = useApp((s) => s.home?.archivedProjects?.length ?? 0)
  const { drafts, projects } = useSidebarModel()
  const actions = useConversationActions()
  const [connectOpen, setConnectOpen] = useState(false)
  const [syncing, setSyncing] = useState(false)
  const show = seen.length > 0 || drafts.length > 0 || archivedCount > 0 || user.operator
  if (!show) return null

  const empty = projects.length === 0 && drafts.length === 0
  const connect = () => {
    onNavigate()
    setConnectOpen(true)
  }

  return (
    <>
      <div className="px-2 pt-2 group-data-[collapsible=icon]:px-1.5">
        {!collapsed && (
          <div className="group/projects mb-1 flex h-7 items-center justify-between pl-2.5">
            <span className="text-muted-foreground text-xs font-medium">Projects</span>
            <div className="flex items-center gap-0.5">
              <button
                type="button"
                aria-label="Refresh projects"
                title="Sync projects from cloud"
                disabled={syncing}
                onClick={() => {
                  setSyncing(true)
                  void refreshProjects({ syncHome: true }).finally(() => setSyncing(false))
                }}
                className={cn(iconButton, "opacity-0 group-focus-within/projects:opacity-100 group-hover/projects:opacity-100")}
              >
                <ArrowClockwise className={cn("size-3.5", syncing && "animate-spin")} aria-hidden />
              </button>
              {user.operator && (
                <button type="button" title="Connect or create project" aria-label="Connect or create project" onClick={connect} className={iconButton}>
                  <Plus className="size-3.5" aria-hidden />
                </button>
              )}
            </div>
          </div>
        )}
        {collapsed ? (
          <SidebarMenu>
            <ProjectTiles drafts={drafts} projects={projects} pathname={pathname} />
          </SidebarMenu>
        ) : (
          <ul className="flex flex-col gap-0.5">
            {empty && user.operator && (
              <li>
                <button
                  type="button"
                  aria-label="Connect project"
                  onClick={connect}
                  className="text-muted-foreground hover:bg-sidebar-accent hover:text-foreground ring-sidebar-ring flex min-h-9 w-full items-center gap-2.5 rounded-lg px-2.5 text-left text-sm outline-hidden transition-colors focus-visible:ring-2"
                >
                  <FolderPlus className="size-[18px] shrink-0" aria-hidden />
                  Connect project
                </button>
              </li>
            )}
            {drafts.map((d) => (
              <DraftNode key={d.conv.id} entry={d} pathname={pathname} actions={actions} onNavigate={onNavigate} />
            ))}
            {projects.map((p, i) => (
              <Fragment key={p.name}>
                {p.loose && !projects[i - 1]?.loose && <li className="text-muted-foreground px-2.5 pt-2 pb-1 text-xs">Not in a team</li>}
                <ProjectNode entry={p} pathname={pathname} actions={actions} onNavigate={onNavigate} />
              </Fragment>
            ))}
            <ArchivedProjects onNavigate={onNavigate} />
          </ul>
        )}
      </div>
      {user.operator && (
        <ConnectProjectDialog
          open={connectOpen}
          onOpenChange={setConnectOpen}
          connectedProjects={seen}
          defaultTeam={scope.current?.slug}
          onCreated={(name) => {
            void fetchHome().catch(() => undefined)
            onNavigate()
            navigate(`/p/${encodeURIComponent(name)}`)
          }}
        />
      )}
    </>
  )
}

function WorkspaceNav({ user, collapsed, onNavigate }: { user: SignedIn; collapsed: boolean; onNavigate: () => void }) {
  const { pathname } = useLocation()
  const observer = useObserver()
  const approvals = useApprovals()
  const link = { collapsed, onNavigate }
  return (
    <SidebarMenu className="gap-0.5 px-2 pt-2 group-data-[collapsible=icon]:px-1.5">
      <NewConversation collapsed={collapsed} active={pathname === "/"} onNavigate={onNavigate} />
      <li aria-hidden className="h-1" />
      {user.operator && <WorkspaceLink {...link} to="/usage" label="Usage" icon={Gauge} active={pathname.startsWith("/usage") || pathname.startsWith("/scorecard")} />}
      <WorkspaceLink {...link} to="/observer" label="Observer" icon={Eye} active={pathname.startsWith("/observer")} needs={approvals.data?.pending?.length ?? 0} live={observer.data?.status ?? "off"} />
      {user.operator && <WorkspaceLink {...link} to="/connections" label="Connections" icon={PlugsConnected} active={pathname.startsWith("/connections")} />}
    </SidebarMenu>
  )
}

export function AppSidebar({ user }: { user: SignedIn }) {
  const { state, setOpenMobile, isMobile, toggleSidebar } = useSidebar()
  useHomeSync()
  const collapsed = state === "collapsed" && !isMobile
  const onNavigate = () => setOpenMobile(false)


  return (
    <Sidebar collapsible="icon" aria-label="Main">
      <SidebarHeader className="gap-0 p-0">
        <div className={cn("flex h-12 items-center border-b", collapsed ? "justify-center" : "justify-between pr-2 pl-4")}>
          <Brand compact={collapsed} />
          {!collapsed && !isMobile && (
            <button
              type="button"
              aria-label="Collapse sidebar"
              title="Collapse sidebar (Ctrl+B)"
              onClick={toggleSidebar}
              className="text-muted-foreground hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-ring/50 grid size-8 place-items-center rounded-lg outline-none focus-visible:ring-2"
            >
              <SidebarSimple className="size-[18px]" aria-hidden />
            </button>
          )}
        </div>
        {collapsed ? (
          <SidebarMenu className="items-center px-1.5 pt-2">
            <SidebarMenuItem>
              <SidebarMenuButton tooltip="Expand sidebar" aria-label="Expand sidebar" onClick={toggleSidebar} className={rail}>
                <SidebarSimple className={railIcon} aria-hidden />
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        ) : (
          <div className="px-2 pt-2">
            <TeamSwitcher onNavigate={onNavigate} />
          </div>
        )}
      </SidebarHeader>
      <SidebarContent className="gap-0 px-0 pb-4">
        <WorkspaceNav user={user} collapsed={collapsed} onNavigate={onNavigate} />
        <div aria-hidden className="bg-sidebar-border mx-3 mt-3 h-px" />
        <ProjectTree user={user} collapsed={collapsed} onNavigate={onNavigate} />
      </SidebarContent>
      <SidebarRail />
    </Sidebar>
  )
}
