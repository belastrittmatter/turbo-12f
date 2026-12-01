import { Buildings, Eye, Gauge, GearSix, PlugsConnected, SquaresFour, UserCircle, UsersThree } from "@phosphor-icons/react"
import { Link, useLocation } from "react-router"

import { useApprovals, useObserver } from "@/api/observer"
import type { Session } from "@/api/types"
import { SidebarMenu, SidebarMenuButton, SidebarMenuItem } from "@/components/optics/sidebar"
import { DraftMark, NeedsCount } from "@/components/shell/marks"
import { BackHeader, DrillRow, NavLink, Panel, rail } from "@/components/shell/nav-rows"
import type { DraftEntry, ProjectEntry, Scope } from "@/components/shell/sidebar-model"
import { cn } from "@/lib/utils"

type SignedIn = Extract<Session, { signedIn: true }>
type Shared = { collapsed: boolean; onNavigate: () => void }

/** Whether the path belongs to the Settings panel: your account, your team and its people. */
export function inSettings(pathname: string): boolean {
  return pathname === "/settings" || pathname === "/profile" || pathname.startsWith("/t/")
}

/** A project in the list: a tile and its name; a draft is dashed and marked, because it is only an outline of the project to come. */
function ProjectRow({ entry, pathname, collapsed, onNavigate }: Shared & { entry: Scope; pathname: string }) {
  const draft = entry.kind === "draft"
  const base = draft ? `/c/${entry.conv.id}` : `/p/${encodeURIComponent(entry.name)}`
  const active = pathname === base || pathname.startsWith(`${base}/`) || (!draft && entry.convs.some((c) => pathname.startsWith(`/c/${c.id}`)))
  const label = draft ? `${entry.name} (draft)` : entry.name
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        isActive={active}
        tooltip={{ children: label, hidden: false }}
        className={cn(rail, "h-9 gap-2.5 px-2.5 text-sm")}
        render={<Link to={base} aria-label={collapsed ? label : undefined} aria-current={active ? "page" : undefined} onClick={onNavigate} />}
      >
        <span
          aria-hidden
          className={cn(
            "grid size-5 shrink-0 place-items-center rounded-md border font-mono text-[0.6875rem] font-semibold uppercase group-data-[collapsible=icon]:size-6",
            draft && "border-dashed",
            active ? "border-primary/50 bg-primary/15 text-primary group-data-[collapsible=icon]:border-transparent group-data-[collapsible=icon]:text-sidebar-primary-foreground" : "border-sidebar-border bg-sidebar-accent/60 text-sidebar-foreground/80",
          )}
        >
          {entry.name.slice(0, 1)}
        </span>
        {!collapsed && (
          <>
            <span className="min-w-0 flex-1 truncate font-mono text-[0.8125rem]">{entry.name}</span>
            {draft && <DraftMark />}
            {entry.needs > 0 && <NeedsCount count={entry.needs} label="waiting on you" />}
          </>
        )}
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
}

/**
 * The team's own sections as one flat list, then its projects: drafts first, then the team's, then the ones in no team,
 * the same set and order as the project switcher in the top bar. Settings opens a panel.
 */
export function TeamRoot({ user, drafts, projects, needs, pathname, collapsed, onNavigate, onOpenSettings }: Shared & { user: SignedIn; drafts: DraftEntry[]; projects: ProjectEntry[]; needs: number; pathname: string; onOpenSettings: () => void }) {
  const observer = useObserver()
  const approvals = useApprovals()
  const link = { collapsed, onNavigate }
  const own = projects.filter((p) => !p.loose)
  const loose = projects.filter((p) => p.loose)
  const list = (label: string, entries: Scope[]) =>
    entries.length > 0 && (
      <div className="px-2 pt-4 group-data-[collapsible=icon]:px-1.5 group-data-[collapsible=icon]:pt-2">
        <h2 className="text-muted-foreground mb-1 pl-2.5 text-xs font-medium group-data-[collapsible=icon]:hidden">{label}</h2>
        <SidebarMenu className="gap-0.5">
          {entries.map((e) => (
            <ProjectRow key={e.kind === "draft" ? `draft:${e.conv.id}` : e.name} entry={e} pathname={pathname} {...link} />
          ))}
        </SidebarMenu>
      </div>
    )
  return (
    <>
      <SidebarMenu className="gap-0.5 px-2 pt-2 group-data-[collapsible=icon]:px-1.5">
        <NavLink {...link} to="/projects" label="All projects" icon={SquaresFour} active={pathname === "/projects"} needs={needs} />
        {user.operator && <NavLink {...link} to="/usage" label="Usage" icon={Gauge} active={pathname.startsWith("/usage") || pathname.startsWith("/scorecard")} />}
        <NavLink {...link} to="/observer" label="Observer" icon={Eye} active={pathname.startsWith("/observer")} needs={approvals.data?.pending?.length ?? 0} live={observer.data?.status ?? "off"} />
        <NavLink {...link} to="/connections" label="Connections" icon={PlugsConnected} active={pathname.startsWith("/connections")} />
        <DrillRow collapsed={collapsed} label="Settings" icon={GearSix} active={inSettings(pathname)} onOpen={onOpenSettings} />
      </SidebarMenu>
      {list("Projects", [...drafts, ...own])}
      {list("Not in a team", loose)}
    </>
  )
}

/** Your account, and the team you work in. */
export function SettingsPanel({ team, onBack, onNavigate }: { team: string; onBack: () => void; onNavigate: () => void }) {
  const { pathname, search } = useLocation()
  const link = { collapsed: false, onNavigate }
  const base = team ? `/t/${encodeURIComponent(team)}` : ""
  const people = pathname.endsWith("/people")
  return (
    <Panel label="Settings">
      <BackHeader title="Settings" name="Settings" onBack={onBack} />
      <SidebarMenu className="gap-0.5">
        <NavLink {...link} to="/settings" label="Account" icon={UserCircle} active={pathname === "/settings" || pathname === "/profile"} />
        {base && <NavLink {...link} to={base} label="Team" icon={Buildings} active={pathname.startsWith("/t/") && !people} />}
        {base && <NavLink {...link} to={`${base}/people`} label="People" icon={UsersThree} active={people} />}
        <NavLink {...link} to="/observer?tab=profile" label="Observer profile" icon={Eye} active={pathname.startsWith("/observer") && search.includes("tab=profile")} />
      </SidebarMenu>
    </Panel>
  )
}
