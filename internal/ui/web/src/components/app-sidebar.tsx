import { MagnifyingGlass, SidebarSimple } from "@phosphor-icons/react"
import { useEffect, useState, type ReactNode } from "react"
import { NavigationType, useLocation, useNavigationType } from "react-router"

import type { Session } from "@/api/types"
import { Brand } from "@/components/brand"
import { Sidebar, SidebarContent, SidebarFooter, SidebarHeader, SidebarMenu, SidebarMenuButton, SidebarMenuItem, SidebarRail, useSidebar } from "@/components/optics/sidebar"
import { NewConversationRow, rail, railIcon } from "@/components/shell/nav-rows"
import { ConversationPanel, ConversationSettingsPanel, EvidencePanel } from "@/components/shell/conversation-panel"
import { PanelStage } from "@/components/shell/panel-stage"
import { ConversationsPanel, ProjectRoot, ProjectSettingsPanel } from "@/components/shell/project-panel"
import { useProjectRole } from "@/components/shell/project-role"
import { useSidebarModel, type Scope } from "@/components/shell/sidebar-model"
import { SettingsPanel, TeamRoot, inSettings } from "@/components/shell/team-panel"
import { TeamSwitcher } from "@/components/shell/team-switcher"
import { usePlace } from "@/components/shell/use-place"
import { UserMenu } from "@/components/shell/user-menu"
import { pollUnlessAway } from "@/lib/away"
import { fetchHome } from "@/lib/home"
import { parseNavPath } from "@/lib/nav-context"
import { useConversationActions } from "@/lib/conversation-actions"
import { refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { useTeamScope } from "@/lib/team-scope"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

type SignedIn = Extract<Session, { signedIn: true }>

const EARLY_PROJECTS_MS = 1000
/** While you are in a draft, its temporary name can change under you (you confirm the repository name). */
const DRAFT_REFRESH_MS = 20_000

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
    return pollUnlessAway(() => void fetchHome().catch(() => undefined), DRAFT_REFRESH_MS)
  }, [inDraft])
}

/**
 * The panel a drill-in row opens in place of the list. Each one is a step deeper than the last and "Back" is the step
 * before it: conversations (of a project) > conversation > evidence or the conversation's settings.
 */
type Drill = "conversations" | "conversation" | "evidence" | "convsettings" | "projsettings" | "settings" | null

/** How deep each panel is in the whole sidebar: the stage slides toward the right when this grows, and back when it shrinks. */
const drillDepth: Record<Exclude<Drill, null> | "root", number> = { root: 0, settings: 1, conversations: 1, projsettings: 1, conversation: 2, evidence: 3, convsettings: 3 }

const parent: Record<Exclude<Drill, null>, Drill> = { conversations: null, conversation: "conversations", evidence: "conversation", convsettings: "conversation", projsettings: null, settings: null }

/** The page you are on decides which panel shows; a row you open yourself overrides it until you navigate. */
function drillFor(pathname: string): Drill {
  const here = parseNavPath(pathname)
  if (here.kind === "conversation") return here.drill === "evidence" ? "evidence" : here.drill === "settings" ? "convsettings" : "conversation"
  if (here.kind === "project" && /^\/p\/[^/]+\/settings(\/|$)/.test(pathname)) return "projsettings"
  return inSettings(pathname) ? "settings" : null
}

/**
 * A drill chosen by hand belongs to the visit it was chosen on, not to the path: coming back to the same page later,
 * e.g. from a link to "Inside the factory", must show that page's own panel again. A visit starts with every
 * navigation except a replace on the same path (a filter, a section, Simple/Detailed), which stays the same visit.
 */
function useDrill(pathname: string, key: string, type: NavigationType) {
  const [visit, setVisit] = useState({ key, pathname })
  if (visit.key !== key && (type !== NavigationType.Replace || visit.pathname !== pathname)) setVisit({ key, pathname })
  const [chosen, setChosen] = useState<{ visit: string; drill: Drill } | null>(null)
  const drill = chosen?.visit === visit.key && visit.pathname === pathname ? chosen.drill : drillFor(pathname)
  return [drill, (next: Drill) => setChosen({ visit: visit.key, drill: next })] as const
}

/** The search field of the sidebar. It only opens the command menu; F opens it from anywhere. */
function Find({ collapsed }: { collapsed: boolean }) {
  const setCommandOpen = useApp((s) => s.setCommandOpen)
  if (collapsed) {
    return (
      <SidebarMenu className="items-center px-1.5">
        <SidebarMenuItem>
          <SidebarMenuButton tooltip="Find" aria-label="Find" aria-keyshortcuts="F" onClick={() => setCommandOpen(true)} className={rail}>
            <MagnifyingGlass className={railIcon} aria-hidden />
          </SidebarMenuButton>
        </SidebarMenuItem>
      </SidebarMenu>
    )
  }
  return (
    <div className="px-2">
      <button
        type="button"
        aria-keyshortcuts="F"
        onClick={() => setCommandOpen(true)}
        className="border-sidebar-border bg-sidebar-accent/40 text-muted-foreground hover:bg-sidebar-accent focus-visible:ring-ring/50 flex h-9 w-full items-center gap-2 rounded-lg border px-2.5 text-sm outline-none focus-visible:ring-2"
      >
        <MagnifyingGlass className="size-4 shrink-0" aria-hidden />
        <span className="flex-1 text-left">Find…</span>
        <kbd aria-hidden className="bg-muted rounded border px-1.5 font-mono text-[0.625rem]">F</kbd>
      </button>
    </div>
  )
}

export function AppSidebar({ user }: { user: SignedIn }) {
  const { state, setOpenMobile, isMobile, toggleSidebar } = useSidebar()
  useHomeSync()
  const { pathname, key } = useLocation()
  const navigation = useNavigationType()
  const place = usePlace()
  const scope = useTeamScope()
  const actions = useConversationActions()
  const [drill, setDrill] = useDrill(pathname, key, navigation)
  const model = useSidebarModel(place.kind === "project" ? place.name : "")
  const role = useProjectRole(place.kind === "project" ? place.name : "")
  const client = role === "client"
  const collapsed = state === "collapsed" && !isMobile
  const onNavigate = () => setOpenMobile(false)
  const open = (next: Drill) => {
    setDrill(next)
    if (collapsed) toggleSidebar()
  }

  const needs = model.drafts.reduce((n, d) => n + d.needs, 0) + model.projects.reduce((n, p) => n + p.needs, 0)
  // A project and the draft of one are the same level: one panel, the same rows.
  const entry: Scope | undefined = place.kind === "project" ? model.projects.find((p) => p.name === place.name) : place.kind === "draft" ? model.drafts.find((d) => d.conv.id === place.conversation) : undefined
  const projectName = entry?.kind === "project" ? entry.name : ""
  const here = parseNavPath(pathname)
  const conv = here.kind === "conversation" ? entry?.convs.find((c) => c.id === here.id) : undefined
  const back = (from: Exclude<Drill, null>) => () => setDrill(parent[from])
  // A row of the list opens its conversation's own panel, also when it is the page you are on: the path does not change, so the page cannot do it.
  const openConversation = () => {
    setDrill("conversation")
    onNavigate()
  }

  // The panel that really shows decides the depth, not the drill asked for: a drill with nothing to show falls back to the list.
  const shown = ((): { level: Exclude<Drill, null> | "root"; panel: ReactNode } => {
    if (entry && collapsed) return { level: "root", panel: <ProjectRoot entry={entry} pathname={pathname} onNavigate={onNavigate} collapsed client={client} onOpenConversations={() => open("conversations")} onOpenSettings={() => open("projsettings")} /> }
    if (entry && drill === "conversations") return { level: "conversations", panel: <ConversationsPanel entry={entry} pathname={pathname} onNavigate={openConversation} actions={actions} onBack={back("conversations")} /> }
    if (entry && conv && drill === "conversation") return { level: "conversation", panel: <ConversationPanel conv={conv} project={projectName} pathname={pathname} actions={actions} onBack={back("conversation")} onOpen={(next) => open(next === "evidence" ? "evidence" : "convsettings")} onNavigate={onNavigate} /> }
    if (entry && conv && drill === "evidence") return { level: "evidence", panel: <EvidencePanel conv={conv} pathname={pathname} onBack={back("evidence")} onNavigate={onNavigate} /> }
    if (entry && conv && drill === "convsettings") return { level: "convsettings", panel: <ConversationSettingsPanel conv={conv} pathname={pathname} onBack={back("convsettings")} onNavigate={onNavigate} /> }
    if (entry?.kind === "project" && !client && drill === "projsettings") return { level: "projsettings", panel: <ProjectSettingsPanel entry={entry} pathname={pathname} onBack={back("projsettings")} onNavigate={onNavigate} /> }
    if (entry) return { level: "root", panel: <ProjectRoot entry={entry} pathname={pathname} onNavigate={onNavigate} collapsed={false} client={client} onOpenConversations={() => open("conversations")} onOpenSettings={() => open("projsettings")} /> }
    if (place.kind === "workspace" && drill === "settings" && !collapsed) return { level: "settings", panel: <SettingsPanel team={scope.current?.slug ?? ""} onBack={() => setDrill(null)} onNavigate={onNavigate} /> }
    return { level: "root", panel: <TeamRoot user={user} drafts={model.drafts} projects={model.projects} needs={needs} pathname={pathname} collapsed={collapsed} onNavigate={onNavigate} onOpenSettings={() => open("settings")} /> }
  })()
  const { level, panel } = shown

  return (
    <Sidebar collapsible="icon" aria-label="Main">
      <SidebarHeader className="gap-0 p-0">
        <div className={cn("flex h-12 items-center border-b", collapsed ? "justify-center" : "justify-between pr-2 pl-4")}>
          <Brand compact={collapsed} />
          {!collapsed && !isMobile && (
            <Tip label="Collapse sidebar (Ctrl+B)">
              <button
                type="button"
                aria-label="Collapse sidebar"
                onClick={toggleSidebar}
                className="text-muted-foreground hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-ring/50 grid size-8 place-items-center rounded-lg outline-none focus-visible:ring-2"
              >
                <SidebarSimple className="size-[18px]" aria-hidden />
              </button>
            </Tip>
          )}
        </div>
        <div className="flex flex-col gap-2 pt-2">
          {collapsed ? (
            <SidebarMenu className="items-center px-1.5">
              <SidebarMenuItem>
                <SidebarMenuButton tooltip="Expand sidebar" aria-label="Expand sidebar" onClick={toggleSidebar} className={rail}>
                  <SidebarSimple className={railIcon} aria-hidden />
                </SidebarMenuButton>
              </SidebarMenuItem>
            </SidebarMenu>
          ) : (
            <div className="px-2">
              <TeamSwitcher onNavigate={onNavigate} />
            </div>
          )}
          <Find collapsed={collapsed} />
          <SidebarMenu className="px-2 group-data-[collapsible=icon]:items-center group-data-[collapsible=icon]:px-1.5">
            <NewConversationRow to={projectName ? `/?project=${encodeURIComponent(projectName)}` : "/"} active={pathname === "/"} collapsed={collapsed} onNavigate={onNavigate} />
          </SidebarMenu>
        </div>
      </SidebarHeader>
      <SidebarContent className="gap-0 pb-4">
        <PanelStage
          group={String(collapsed)}
          id={`${entry ? (entry.kind === "draft" ? `draft:${entry.conv.id}` : entry.name) : place.kind}:${level}`}
          depth={(entry ? 1 : 0) + drillDepth[level]}
        >
          {panel}
        </PanelStage>
      </SidebarContent>
      <SidebarFooter className="border-sidebar-border border-t p-2 group-data-[collapsible=icon]:items-center group-data-[collapsible=icon]:px-1.5">
        <UserMenu user={user} collapsed={collapsed} />
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}
