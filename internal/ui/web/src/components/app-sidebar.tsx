import {
  Archive,
  ArrowClockwise,
  ArrowCounterClockwise,
  ArrowsInLineVertical,
  ArrowsOutLineVertical,
  Buildings,
  CaretLeft,
  CaretRight,
  CaretUpDown,
  Check,
  DotsThree,
  Eye,
  FolderPlus,
  Gauge,
  MagnifyingGlass,
  NotePencil,
  PencilSimple,
  PlugsConnected,
  Plus,
  PushPin,
  PushPinSlash,
  SidebarSimple,
  Stop,
  Trash,
  X,
  type Icon,
} from "@phosphor-icons/react"
import { Fragment, useEffect, useMemo, useState, type FormEvent, type ReactNode } from "react"
import { Link, useLocation, useNavigate } from "react-router"

import type { Session } from "@/api/types"
import { useApprovals, useObserver } from "@/api/observer"
import { Brand } from "@/components/brand"
import { ConnectProjectDialog } from "@/components/connect-project-dialog"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { AlertDialog, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle } from "@/components/optics/alert-dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/optics/dropdown-menu"
import { Input } from "@/components/optics/input"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuAction,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  SidebarRail,
  useSidebar,
} from "@/components/optics/sidebar"
import { StatusDot } from "@/components/status"
import { CreateTeamDialog } from "@/pages/team"
import { api } from "@/api/client"
import { toast } from "@/components/optics/sonner"
import { fetchHome } from "@/lib/home"
import { useConversationActions, type ConversationActions } from "@/lib/conversation-actions"
import { useNavContext, type ConversationDrill } from "@/lib/nav-context"
import { refreshProjects } from "@/lib/projects"
import { chatLink, conversationPath, evidenceLink, evidenceLinks, overviewLink, projectLinks, projectPath, settingsLink, settingsLinks, signoffLink, type ConversationLink } from "@/lib/request-tabs"
import { useApp } from "@/lib/store"
import { useTeamScope } from "@/lib/team-scope"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"

type SignedIn = Extract<Session, { signedIn: true }>
type Conv = { id: string; title: string; now: string; updated: number; running: boolean; pinned: boolean }

const shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘K" : "Ctrl K"

const rail =
  "group-data-[collapsible=icon]:size-10! group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:gap-0 group-data-[collapsible=icon]:p-0! group-data-[collapsible=icon]:data-active:bg-sidebar-primary group-data-[collapsible=icon]:data-active:text-sidebar-primary-foreground"
const railIcon = "size-[18px] shrink-0 group-data-[collapsible=icon]:size-5"
const railLabel = "truncate group-data-[collapsible=icon]:hidden"
const groupButton =
  "text-sidebar-foreground ring-sidebar-ring hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 grid size-6 place-items-center rounded-md outline-hidden transition-colors disabled:pointer-events-none disabled:opacity-40"
const rowAction =
  "text-sidebar-foreground ring-sidebar-ring hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 absolute top-1.5 grid size-5 place-items-center rounded-[calc(var(--radius-sm)-2px)] outline-hidden transition-opacity md:opacity-0 group-focus-within/menu-item:opacity-100 group-hover/menu-item:opacity-100 data-popup-open:opacity-100 [&>svg]:size-4 group-data-[collapsible=icon]:hidden"

const EARLY_PROJECTS_MS = 1000

function useHomeIndex() {
  const hasHome = useApp((s) => s.home !== null)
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
}

function RailGroupLabel({ children }: { children: ReactNode }) {
  return <SidebarGroupLabel className="group-data-[collapsible=icon]:hidden">{children}</SidebarGroupLabel>
}

function RailDivider() {
  return <div aria-hidden className="bg-sidebar-border mx-3 my-1 hidden h-px group-data-[collapsible=icon]:block" />
}

function NavItem({
  to,
  label,
  icon: Glyph,
  active,
  collapsed,
  onNavigate,
  badge = 0,
  liveStatus,
  caret = false,
}: {
  to: string
  label: string
  icon: Icon
  active: boolean
  collapsed: boolean
  onNavigate: () => void
  badge?: number
  liveStatus?: string
  caret?: boolean
}) {
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        isActive={active}
        tooltip={label}
        className={rail}
        render={<Link to={to} aria-label={collapsed ? label : undefined} aria-current={active ? "page" : undefined} onClick={onNavigate} />}
      >
        <Glyph className={railIcon} weight={active ? "fill" : "regular"} aria-hidden />
        <span className={cn(railLabel, "flex-1")}>{label}</span>
        {!collapsed && liveStatus && liveStatus !== "off" && (
          <span aria-hidden className={cn("size-2 shrink-0 rounded-full", liveStatus === "deciding" ? "animate-pulse bg-info" : "bg-success")} />
        )}
        {!collapsed && badge > 0 && (
          <Badge variant="secondary" className="h-4 min-w-4 px-1 text-[0.625rem] tabular-nums">
            {badge}
          </Badge>
        )}
        {!collapsed && caret && <CaretRight className="text-muted-foreground size-3.5 shrink-0" aria-hidden />}
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
}

function useConversationIndex() {
  const projects = useApp((s) => s.seen)
  const home = useApp((s) => s.home)
  const heads = useApp((s) => s.heads)
  return useMemo(() => {
    const map = new Map<string, Conv[]>()
    for (const r of home?.requests ?? []) {
      const head = heads[r.id]
      const project = head?.project && projects.includes(head.project) ? head.project : r.project || ""
      const list = map.get(project) ?? []
      list.push({ id: r.id, title: head?.title || r.title, now: head?.now ?? r.now, updated: r.updated, running: Boolean(r.running), pinned: Boolean(r.pinned) })
      map.set(project, list)
    }
    for (const list of map.values()) {
      list.sort((a, b) => Number(b.pinned) - Number(a.pinned) || b.updated - a.updated)
    }
    return map
  }, [home?.requests, heads, projects])
}

function RenameDialog({ conv, open, onOpenChange, actions }: { conv: Conv; open: boolean; onOpenChange: (open: boolean) => void; actions: ConversationActions }) {
  const [title, setTitle] = useState(() => plainTitle(conv.title))
  const [working, setWorking] = useState(false)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setWorking(true)
    const ok = await actions.rename(conv.id, title)
    setWorking(false)
    if (ok) onOpenChange(false)
  }
  return (
    <Dialog open={open} onOpenChange={(next) => { if (!working) onOpenChange(next) }}>
      <DialogPopup containerClassName="max-w-md gap-5">
        <form onSubmit={(e) => void submit(e)} className="grid gap-5">
          <DialogHeader>
            <DialogTitle>Rename conversation</DialogTitle>
            <DialogDescription>Leave it empty to go back to the title the factory chose.</DialogDescription>
          </DialogHeader>
          <Input value={title} onChange={(e) => setTitle(e.target.value)} aria-label="Conversation title" maxLength={120} autoComplete="off" autoFocus />
          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" disabled={working} />}>Cancel</DialogClose>
            <Button type="submit" disabled={working}>
              Save
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}

function DeleteDialog({ conv, project, open, onOpenChange, actions }: { conv: Conv; project: string; open: boolean; onOpenChange: (open: boolean) => void; actions: ConversationActions }) {
  const [working, setWorking] = useState(false)
  const submit = async () => {
    setWorking(true)
    const ok = await actions.remove(conv.id, project)
    setWorking(false)
    if (ok) onOpenChange(false)
  }
  return (
    <AlertDialog open={open} onOpenChange={(next) => { if (!working) onOpenChange(next) }}>
      <AlertDialogContent role="alertdialog">
        <AlertDialogHeader>
          <AlertDialogTitle>Delete this conversation?</AlertDialogTitle>
          <AlertDialogDescription>
            “{plainTitle(conv.title)}” and everything the factory recorded for it are removed for good. A released conversation cannot be deleted; archive it instead.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={working}>Cancel</AlertDialogCancel>
          <Button type="button" variant="destructive" disabled={working} onClick={() => void submit()}>
            Delete
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}

function ProjectConversationRow({ conv, project, actions, onNavigate }: { conv: Conv; project: string; actions: ConversationActions; onNavigate: () => void }) {
  const [renaming, setRenaming] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [busy, setBusy] = useState(false)
  const label = plainTitle(conv.title)
  const act = async (fn: () => Promise<boolean>) => {
    setBusy(true)
    try {
      await fn()
    } finally {
      setBusy(false)
    }
  }
  return (
    <SidebarMenuItem>
      <SidebarMenuButton render={<Link to={`/c/${conv.id}`} title={label} onClick={onNavigate} />} className="h-8 gap-2 pr-12 text-[0.8125rem]">
        <StatusDot now={conv.now} />
        {conv.pinned && <PushPin className="text-muted-foreground size-3 shrink-0" weight="fill" aria-hidden />}
        <span className="truncate">{label}</span>
      </SidebarMenuButton>
      {conv.running ? (
        <button
          type="button"
          aria-label={`Stop ${label}`}
          title="Stop the factory on this conversation"
          disabled={busy}
          onClick={() => void act(() => actions.stop(conv.id))}
          className={cn(rowAction, "right-7 text-danger opacity-100 dark:text-danger")}
        >
          <Stop weight="fill" aria-hidden />
        </button>
      ) : (
        <button type="button" aria-label={`Archive ${label}`} title="Archive" disabled={busy} onClick={() => void act(() => actions.archive(conv.id, true, project))} className={cn(rowAction, "right-7")}>
          <Archive aria-hidden />
        </button>
      )}
      <DropdownMenu>
        <DropdownMenuTrigger render={<button type="button" aria-label={`More actions for ${label}`} title="More" className={cn(rowAction, "right-1")} />}>
          <DotsThree weight="bold" aria-hidden />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto min-w-40">
          <DropdownMenuItem onClick={() => setRenaming(true)}>
            <PencilSimple aria-hidden /> Rename
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => void act(() => actions.pin(conv.id, !conv.pinned))}>
            {conv.pinned ? <PushPinSlash aria-hidden /> : <PushPin aria-hidden />} {conv.pinned ? "Unpin" : "Pin"}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem variant="destructive" onClick={() => setDeleting(true)}>
            <Trash aria-hidden /> Delete
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {renaming && <RenameDialog conv={conv} open onOpenChange={setRenaming} actions={actions} />}
      {deleting && <DeleteDialog conv={conv} project={project} open onOpenChange={setDeleting} actions={actions} />}
    </SidebarMenuItem>
  )
}

function ProjectNav({ project, collapsed, onNavigate }: { project: string; collapsed: boolean; onNavigate: () => void }) {
  const { pathname } = useLocation()
  const index = useConversationIndex()
  const archived = useApp((s) => s.home?.archivedRequests)
  const actions = useConversationActions()
  const [listOpen, setListOpen] = useState(true)
  const [archivedOpen, setArchivedOpen] = useState(false)
  const [reloading, setReloading] = useState(false)
  const base = projectPath(project)
  const convs = index.get(project) ?? []
  const archivedHere = (archived ?? []).filter((r) => r.project === project)

  return (
    <>
      <SidebarGroup>
        <RailGroupLabel>
          <span className="truncate font-mono">{project}</span>
        </RailGroupLabel>
        <SidebarGroupContent>
          <SidebarMenu>
            {projectLinks.map((l) => {
              const to = projectPath(project, l.path)
              const active = l.path ? pathname === to || pathname.startsWith(`${to}/`) : pathname === base || pathname === `${base}/`
              return <NavItem key={l.label} to={to} label={l.label} icon={l.icon} active={active} collapsed={collapsed} onNavigate={onNavigate} />
            })}
          </SidebarMenu>
        </SidebarGroupContent>
      </SidebarGroup>
      {!collapsed && (
        <>
          <RailDivider />
          <SidebarGroup>
            <RailGroupLabel>Conversations</RailGroupLabel>
            <div className="absolute top-2 right-2 flex items-center gap-0.5">
              <button
                type="button"
                aria-label="Reload conversations"
                title="Reload conversations"
                disabled={reloading}
                onClick={() => {
                  setReloading(true)
                  void actions.reload().finally(() => setReloading(false))
                }}
                className={groupButton}
              >
                <ArrowClockwise className={cn("size-3.5", reloading && "animate-spin")} aria-hidden />
              </button>
              <button
                type="button"
                aria-label={listOpen ? "Collapse conversations" : "Expand conversations"}
                aria-expanded={listOpen}
                title={listOpen ? "Collapse conversations" : "Expand conversations"}
                onClick={() => setListOpen((v) => !v)}
                className={groupButton}
              >
                {listOpen ? <ArrowsInLineVertical className="size-3.5" aria-hidden /> : <ArrowsOutLineVertical className="size-3.5" aria-hidden />}
              </button>
              <Link to={`/?project=${encodeURIComponent(project)}`} aria-label="New conversation" title="New conversation" onClick={onNavigate} className={groupButton}>
                <Plus className="size-3.5" aria-hidden />
              </Link>
            </div>
            {listOpen && (
              <SidebarGroupContent>
                <SidebarMenu>
                  {convs.length === 0 && <li className="text-muted-foreground px-3 py-1.5 text-xs">No conversations yet.</li>}
                  {convs.map((c) => (
                    <ProjectConversationRow key={c.id} conv={c} project={project} actions={actions} onNavigate={onNavigate} />
                  ))}
                  {archivedHere.length > 0 && (
                    <SidebarMenuItem className="mt-1">
                      <SidebarMenuButton type="button" aria-expanded={archivedOpen} onClick={() => setArchivedOpen((v) => !v)} className="text-muted-foreground hover:text-foreground text-xs">
                        <Archive className={railIcon} aria-hidden />
                        <span className={railLabel}>Archived ({archivedHere.length})</span>
                        <CaretRight className={cn("ml-auto size-3.5 transition-transform", archivedOpen && "rotate-90")} aria-hidden />
                      </SidebarMenuButton>
                      {archivedOpen && (
                        <SidebarMenuSub>
                          {archivedHere.map((r) => (
                            <SidebarMenuSubItem key={r.id} className="flex items-center gap-1">
                              <SidebarMenuSubButton className="min-w-0 flex-1" render={<Link to={`/c/${r.id}`} onClick={onNavigate} />}>
                                <span className="truncate">{plainTitle(r.title)}</span>
                              </SidebarMenuSubButton>
                              <button
                                type="button"
                                aria-label={`Restore ${plainTitle(r.title)}`}
                                title="Restore"
                                onClick={() => void actions.archive(r.id, false)}
                                className="text-muted-foreground hover:text-foreground grid size-6 shrink-0 place-items-center rounded"
                              >
                                <ArrowCounterClockwise className="size-3" aria-hidden />
                              </button>
                            </SidebarMenuSubItem>
                          ))}
                        </SidebarMenuSub>
                      )}
                    </SidebarMenuItem>
                  )}
                </SidebarMenu>
              </SidebarGroupContent>
            )}
          </SidebarGroup>
        </>
      )}
    </>
  )
}

function ConversationNav({ id, drill, collapsed, onNavigate }: { id: string; drill: ConversationDrill | null; collapsed: boolean; onNavigate: () => void }) {
  const { pathname } = useLocation()
  const [panel, setPanel] = useState<ConversationDrill | null>(drill)
  const [seen, setSeen] = useState(pathname)
  if (seen !== pathname) {
    setSeen(pathname)
    setPanel(drill)
  }
  const head = useApp((s) => s.heads[id])
  const known = useApp((s) => s.home?.requests.find((r) => r.id === id) ?? s.home?.archivedRequests?.find((r) => r.id === id))
  const title = plainTitle(head?.title || known?.title || id)
  const at = (l: ConversationLink) => conversationPath(id, l.path)
  const isActive = (l: ConversationLink) => (l.path === "" ? pathname === at(l) || pathname === `${at(l)}/` : pathname === at(l) || pathname.startsWith(`${at(l)}/`))

  if (panel && !collapsed) {
    const links = panel === "evidence" ? evidenceLinks : settingsLinks
    const heading = panel === "evidence" ? "Evidence" : "Settings"
    return (
      <SidebarGroup>
        <SidebarGroupContent>
          <SidebarMenu>
            <SidebarMenuItem>
              <SidebarMenuButton type="button" onClick={() => setPanel(null)} aria-label={`Back from ${heading}`} className="font-medium">
                <CaretLeft className={railIcon} aria-hidden />
                <span className={railLabel}>{heading}</span>
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        </SidebarGroupContent>
        <SidebarGroupContent className="mt-1">
          <SidebarMenu>
            {links.map((l) => (
              <NavItem key={l.path} to={at(l)} label={l.label} icon={l.icon} active={isActive(l)} collapsed={collapsed} onNavigate={onNavigate} />
            ))}
          </SidebarMenu>
        </SidebarGroupContent>
      </SidebarGroup>
    )
  }

  return (
    <SidebarGroup>
      <RailGroupLabel>
        <span className="truncate">{title}</span>
      </RailGroupLabel>
      <SidebarGroupContent>
        <SidebarMenu>
          <NavItem to={at(overviewLink)} label={overviewLink.label} icon={overviewLink.icon} active={isActive(overviewLink)} collapsed={collapsed} onNavigate={onNavigate} />
          <NavItem to={at(chatLink)} label={chatLink.label} icon={chatLink.icon} active={isActive(chatLink)} collapsed={collapsed} onNavigate={onNavigate} />
          <NavItem to={at(evidenceLink)} label={evidenceLink.label} icon={evidenceLink.icon} active={drill === "evidence"} collapsed={collapsed} onNavigate={() => { setPanel("evidence"); onNavigate() }} caret />
          <NavItem to={at(signoffLink)} label={signoffLink.label} icon={signoffLink.icon} active={isActive(signoffLink)} collapsed={collapsed} onNavigate={onNavigate} />
          <NavItem to={at(settingsLink)} label={settingsLink.label} icon={settingsLink.icon} active={drill === "settings"} collapsed={collapsed} onNavigate={() => { setPanel("settings"); onNavigate() }} caret />
        </SidebarMenu>
      </SidebarGroupContent>
    </SidebarGroup>
  )
}

function HomeNav({ user, collapsed, onNavigate, query, onSearchEverything }: { user: SignedIn; collapsed: boolean; onNavigate: () => void; query: string; onSearchEverything: () => void }) {
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const projects = useApp((s) => s.seen)
  const home = useApp((s) => s.home)
  const scope = useTeamScope()
  const index = useConversationIndex()
  const observer = useObserver()
  const approvals = useApprovals()
  const [connectOpen, setConnectOpen] = useState(false)
  const [openProjects, setOpenProjects] = useState<Record<string, boolean>>({})
  const [archivedOpen, setArchivedOpen] = useState(false)
  const [restoring, setRestoring] = useState<string | null>(null)
  const [refreshing, setRefreshing] = useState(false)

  const q = query.trim().toLowerCase()
  const scoped = useMemo(() => [...scope.own.map((name) => ({ name, loose: false })), ...scope.unassigned.map((name) => ({ name, loose: scope.current !== null }))], [scope.own, scope.unassigned, scope.current])
  const projectRows = useMemo(() => {
    if (!q) return scoped.map((p) => ({ ...p, convs: index.get(p.name) ?? [] }))
    return scoped
      .map((p) => {
        const all = index.get(p.name) ?? []
        const matching = all.filter((c) => plainTitle(c.title).toLowerCase().includes(q) || c.id.toLowerCase().includes(q))
        if (!p.name.toLowerCase().includes(q) && matching.length === 0) return null
        return { ...p, convs: matching.length > 0 ? matching : all }
      })
      .filter((p): p is { name: string; loose: boolean; convs: Conv[] } => p !== null)
  }, [scoped, index, q])
  const archivedProjects = useMemo(() => (user.operator ? (home?.archivedProjects ?? []) : []), [user.operator, home?.archivedProjects])
  const filteredArchived = useMemo(() => (q ? archivedProjects.filter((a) => a.name.toLowerCase().includes(q) || (a.repository ?? "").toLowerCase().includes(q)) : archivedProjects), [archivedProjects, q])
  const showProjects = projects.length > 0 || archivedProjects.length > 0 || user.operator
  const hasOpen = Object.values(openProjects).some(Boolean)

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

  const items: { to: string; label: string; icon: Icon; active: boolean; badge?: number; liveStatus?: string }[] = [
    { to: "/", label: "New conversation", icon: NotePencil, active: pathname === "/" },
    ...(user.operator ? [{ to: "/usage", label: "Usage", icon: Gauge, active: pathname.startsWith("/usage") || pathname.startsWith("/scorecard") }] : []),
    { to: "/observer", label: "Observer", icon: Eye, active: pathname.startsWith("/observer"), badge: approvals.data?.pending?.length ?? 0, liveStatus: observer.data?.status ?? "off" },
    ...(user.operator ? [{ to: "/connections", label: "Connections", icon: PlugsConnected, active: pathname.startsWith("/connections") }] : []),
  ]

  return (
    <>
      <SidebarGroup>
        <RailGroupLabel>Workspace</RailGroupLabel>
        <SidebarGroupContent>
          <SidebarMenu>
            {items.map((item) => (
              <NavItem key={item.to} {...item} collapsed={collapsed} onNavigate={onNavigate} />
            ))}
          </SidebarMenu>
        </SidebarGroupContent>
      </SidebarGroup>
      {showProjects && (
        <>
          <RailDivider />
          <SidebarGroup>
            <RailGroupLabel>Projects</RailGroupLabel>
            <div className="absolute top-2 right-2 flex items-center gap-0.5 group-data-[collapsible=icon]:hidden">
              <button
                type="button"
                aria-label="Refresh projects"
                title="Sync projects from cloud"
                disabled={refreshing}
                onClick={() => {
                  setRefreshing(true)
                  void refreshProjects({ syncHome: true }).finally(() => setRefreshing(false))
                }}
                className={groupButton}
              >
                <ArrowClockwise className={cn("size-3.5", refreshing && "animate-spin")} aria-hidden />
              </button>
              {projects.length > 0 && (
                <button type="button" aria-label="Collapse all project conversations" title="Collapse all project conversations" disabled={!hasOpen} onClick={() => setOpenProjects({})} className={groupButton}>
                  <ArrowsInLineVertical className="size-3.5" aria-hidden />
                </button>
              )}
              {user.operator && (
                <button type="button" title="Connect or create project" aria-label="Connect or create project" onClick={() => { onNavigate(); setConnectOpen(true) }} className={groupButton}>
                  <Plus className="size-3.5" aria-hidden />
                </button>
              )}
            </div>
            <SidebarGroupContent>
              <SidebarMenu>
                {projects.length > 0 ? (
                  projectRows.length > 0 ? (
                    projectRows.map(({ name: p, convs, loose }, at) => {
                      const firstLoose = loose && !projectRows[at - 1]?.loose
                      const active = pathname === `/p/${encodeURIComponent(p)}` || pathname.startsWith(`/p/${encodeURIComponent(p)}/`)
                      const isOpen = q ? true : Boolean(openProjects[p])
                      return (
                        <Fragment key={p}>
                        {firstLoose && !collapsed && (
                          <li className="text-muted-foreground px-3 pt-2 pb-1 text-[0.6875rem] font-medium tracking-wide uppercase">Not in a team</li>
                        )}
                        <SidebarMenuItem>
                          <SidebarMenuButton
                            isActive={active}
                            tooltip={p}
                            className={cn(rail, !collapsed && "pr-7")}
                            render={
                              <Link
                                to={`/p/${encodeURIComponent(p)}`}
                                title={collapsed ? undefined : p}
                                aria-label={collapsed ? p : undefined}
                                aria-current={active ? "page" : undefined}
                                onClick={onNavigate}
                              />
                            }
                          >
                            <span
                              aria-hidden
                              className={cn(
                                "grid size-5 shrink-0 place-items-center rounded-md border font-mono text-[0.6875rem] font-semibold uppercase transition-colors group-data-[collapsible=icon]:size-6 group-data-[collapsible=icon]:text-xs",
                                active
                                  ? "border-primary/40 bg-primary/15 text-primary group-data-[collapsible=icon]:border-transparent group-data-[collapsible=icon]:bg-transparent group-data-[collapsible=icon]:text-sidebar-primary-foreground"
                                  : "border-sidebar-border bg-sidebar-accent/60 text-sidebar-foreground/80",
                              )}
                            >
                              {p.slice(0, 1)}
                            </span>
                            <span className={cn(railLabel, "min-w-0 font-mono text-[0.8125rem]")}>{p}</span>
                          </SidebarMenuButton>
                          {!collapsed && (
                            <SidebarMenuAction
                              type="button"
                              aria-label={isOpen ? `Collapse ${p} conversations` : `Expand ${p} conversations`}
                              aria-expanded={isOpen}
                              onClick={() => setOpenProjects((prev) => ({ ...prev, [p]: !prev[p] }))}
                            >
                              <CaretRight className={cn("size-3.5 transition-transform", isOpen && "rotate-90")} aria-hidden />
                            </SidebarMenuAction>
                          )}
                          {isOpen && !collapsed && (
                            <SidebarMenuSub>
                              {convs.length > 0 ? (
                                convs.map((conv) => {
                                  const label = plainTitle(conv.title)
                                  const convActive = pathname === `/c/${conv.id}` || pathname.startsWith(`/c/${conv.id}/`)
                                  return (
                                    <SidebarMenuSubItem key={conv.id}>
                                      <SidebarMenuSubButton isActive={convActive} render={<Link to={`/c/${conv.id}`} title={label} aria-current={convActive ? "page" : undefined} onClick={onNavigate} />}>
                                        <StatusDot now={conv.now} />
                                        <span className="truncate">{label}</span>
                                      </SidebarMenuSubButton>
                                    </SidebarMenuSubItem>
                                  )
                                })
                              ) : (
                                <li className="text-muted-foreground px-2 py-1 text-xs">No conversations yet</li>
                              )}
                            </SidebarMenuSub>
                          )}
                        </SidebarMenuItem>
                        </Fragment>
                      )
                    })
                  ) : (
                    !collapsed && (
                      <li className="space-y-1.5 px-3 py-2 text-xs">
                        <p className="text-muted-foreground">No matching projects or conversations.</p>
                        <button type="button" onClick={onSearchEverything} className="text-primary font-medium hover:underline">
                          Search everything ({shortcut})
                        </button>
                      </li>
                    )
                  )
                ) : (
                  user.operator && (
                    <SidebarMenuItem>
                      <SidebarMenuButton tooltip="Connect project" aria-label={collapsed ? "Connect project" : undefined} className={rail} onClick={() => { onNavigate(); setConnectOpen(true) }}>
                        <FolderPlus className={railIcon} aria-hidden />
                        <span className={railLabel}>Connect project</span>
                      </SidebarMenuButton>
                    </SidebarMenuItem>
                  )
                )}

                {!collapsed && filteredArchived.length > 0 && (
                  <SidebarMenuItem className="mt-1 pt-1">
                    <SidebarMenuButton type="button" onClick={() => setArchivedOpen((v) => !v)} aria-expanded={q ? true : archivedOpen} className="text-muted-foreground hover:text-foreground text-xs">
                      <Archive className={railIcon} aria-hidden />
                      <span className={railLabel}>Archived ({filteredArchived.length})</span>
                      <CaretRight className={cn("ml-auto size-3.5 transition-transform", (q || archivedOpen) && "rotate-90")} aria-hidden />
                    </SidebarMenuButton>
                    {(q || archivedOpen) && (
                      <SidebarMenuSub>
                        {filteredArchived.map((ap) => (
                          <SidebarMenuSubItem key={ap.name} className="flex items-center gap-1">
                            <SidebarMenuSubButton isActive={pathname.startsWith(`/p/${encodeURIComponent(ap.name)}`)} className="min-w-0 flex-1" render={<Link to={`/p/${encodeURIComponent(ap.name)}`} onClick={onNavigate} />}>
                              <span className="truncate font-mono text-xs">{ap.name}</span>
                            </SidebarMenuSubButton>
                            <button
                              type="button"
                              disabled={restoring === ap.name}
                              aria-label={`Restore ${ap.name}`}
                              title={`Restore ${ap.name}`}
                              onClick={() => void restore(ap.name)}
                              className="text-muted-foreground hover:text-foreground grid size-6 shrink-0 place-items-center rounded"
                            >
                              <ArrowCounterClockwise className="size-3" aria-hidden />
                            </button>
                          </SidebarMenuSubItem>
                        ))}
                      </SidebarMenuSub>
                    )}
                  </SidebarMenuItem>
                )}
              </SidebarMenu>
            </SidebarGroupContent>
          </SidebarGroup>
        </>
      )}
      {user.operator && (
        <ConnectProjectDialog
          open={connectOpen}
          onOpenChange={setConnectOpen}
          connectedProjects={projects}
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

function TeamSwitcher({ onNavigate }: { onNavigate: () => void }) {
  const navigate = useNavigate()
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const { teams, current } = useTeamScope()
  const [createOpen, setCreateOpen] = useState(false)
  const trigger =
    "border-sidebar-border bg-sidebar-accent/40 hover:bg-sidebar-accent focus-visible:ring-ring/50 flex h-8 w-full items-center justify-between gap-2 rounded-lg border px-2.5 text-xs font-medium outline-none focus-visible:ring-2"
  return (
    <>
      {current ? (
        <DropdownMenu>
          <DropdownMenuTrigger
            render={
              <button type="button" aria-label="Switch team workspace" className={trigger}>
                <span className="flex min-w-0 items-center gap-2">
                  <span className="bg-sidebar-accent text-sidebar-foreground grid size-4 shrink-0 place-items-center rounded text-[0.625rem] font-semibold uppercase">{current.name.slice(0, 1)}</span>
                  <span className="truncate">{current.name}</span>
                </span>
                <CaretUpDown className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
              </button>
            }
          />
          <DropdownMenuContent align="start" className="min-w-56">
            <DropdownMenuLabel className="text-xs">Team workspace</DropdownMenuLabel>
            {teams.map((t) => (
              <DropdownMenuItem
                key={t.slug}
                onClick={() => {
                  setActiveTeam(t.slug)
                  onNavigate()
                  navigate(`/t/${encodeURIComponent(t.slug)}`)
                }}
              >
                <span className="flex flex-1 items-center justify-between gap-2">
                  <span className="truncate">{t.name}</span>
                  <span className="text-muted-foreground flex items-center gap-1.5 text-xs">
                    <span>{t.projectCount}</span>
                    {current.slug === t.slug && <Check className="size-3.5" aria-hidden />}
                  </span>
                </span>
              </DropdownMenuItem>
            ))}
            <DropdownMenuSeparator />
            <DropdownMenuItem onClick={() => { onNavigate(); navigate(`/t/${encodeURIComponent(current.slug)}`) }}>
              <Buildings aria-hidden /> Manage team
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => setCreateOpen(true)}>
              <Plus aria-hidden /> Create team
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      ) : (
        <button type="button" aria-label="Create team" className={trigger} onClick={() => setCreateOpen(true)}>
          <span className="flex min-w-0 items-center gap-2">
            <Plus className="text-primary size-3.5 shrink-0" aria-hidden />
            <span className="truncate">Create team</span>
          </span>
        </button>
      )}
      <CreateTeamDialog
        open={createOpen}
        onOpenChange={setCreateOpen}
        onCreated={(slug) => {
          setActiveTeam(slug)
          onNavigate()
          navigate(`/t/${encodeURIComponent(slug)}`)
        }}
      />
    </>
  )
}

export function AppSidebar({ user, footer }: { user: SignedIn; footer: ReactNode }) {
  const { state, setOpenMobile, isMobile, toggleSidebar } = useSidebar()
  useHomeIndex()
  const setCommandOpen = useApp((s) => s.setCommandOpen)
  const nav = useNavContext()
  const [filter, setFilter] = useState("")
  const collapsed = state === "collapsed" && !isMobile
  const onNavigate = () => setOpenMobile(false)

  return (
    <Sidebar collapsible="icon" aria-label="Main">
      <SidebarHeader className="gap-1 p-2">
        <div className={cn("flex h-10 items-center", collapsed ? "justify-center" : "justify-between pr-1 pl-2")}>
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
          <SidebarMenu>
            <SidebarMenuItem>
              <SidebarMenuButton tooltip="Expand sidebar" aria-label="Expand sidebar" onClick={toggleSidebar} className={rail}>
                <SidebarSimple className={railIcon} aria-hidden />
              </SidebarMenuButton>
            </SidebarMenuItem>
            <SidebarMenuItem>
              <SidebarMenuButton tooltip={`Search (${shortcut})`} aria-label="Search sidebar" onClick={() => setCommandOpen(true)} className={rail}>
                <MagnifyingGlass className={railIcon} aria-hidden />
              </SidebarMenuButton>
            </SidebarMenuItem>
          </SidebarMenu>
        ) : (
          <div className="space-y-1.5 px-1 pt-0.5">
            <TeamSwitcher onNavigate={onNavigate} />
            {nav.kind === "home" && (
              <div className="relative">
                <MagnifyingGlass className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" aria-hidden />
                <Input
                  type="search"
                  value={filter}
                  onChange={(e) => setFilter(e.target.value)}
                  aria-label="Search sidebar"
                  placeholder="Filter projects & conversations…"
                  className="bg-sidebar-accent/40 h-8 pr-7 pl-8 text-xs"
                />
                {filter && (
                  <button type="button" aria-label="Clear sidebar filter" onClick={() => setFilter("")} className="text-muted-foreground hover:text-foreground absolute top-1/2 right-1.5 grid size-5 -translate-y-1/2 place-items-center rounded">
                    <X className="size-3" aria-hidden />
                  </button>
                )}
              </div>
            )}
          </div>
        )}
      </SidebarHeader>
      <SidebarContent className="px-0">
        <RailDivider />
        {nav.kind === "home" && <HomeNav user={user} collapsed={collapsed} onNavigate={onNavigate} query={filter} onSearchEverything={() => setCommandOpen(true)} />}
        {nav.kind === "project" && <ProjectNav project={nav.project} collapsed={collapsed} onNavigate={onNavigate} />}
        {nav.kind === "conversation" && <ConversationNav id={nav.id} drill={nav.drill} collapsed={collapsed} onNavigate={onNavigate} />}
      </SidebarContent>
      <SidebarFooter className="gap-1 border-t p-2">
        <SidebarMenu>
          <SidebarMenuItem>{footer}</SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}
