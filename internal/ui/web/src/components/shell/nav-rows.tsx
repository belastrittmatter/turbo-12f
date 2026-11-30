import { CaretLeft, CaretRight, NotePencil, type Icon } from "@phosphor-icons/react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import { SidebarMenuButton, SidebarMenuItem } from "@/components/optics/sidebar"
import { NeedsCount, RowEdge } from "@/components/shell/marks"
import { cn } from "@/lib/utils"

/** Collapsed to icons, a row is a square tile; the active one is filled. */
export const rail =
  "group-data-[collapsible=icon]:size-10! group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:gap-0 group-data-[collapsible=icon]:p-0! group-data-[collapsible=icon]:data-active:bg-sidebar-primary group-data-[collapsible=icon]:data-active:text-sidebar-primary-foreground"
export const railIcon = "size-[18px] shrink-0 group-data-[collapsible=icon]:size-5"
export const railLabel = "truncate group-data-[collapsible=icon]:hidden"
export const focusRing = "ring-sidebar-ring outline-none focus-visible:ring-2"
export const iconButton =
  "text-muted-foreground hover:bg-sidebar-accent hover:text-foreground ring-sidebar-ring grid size-7 place-items-center rounded-md outline-hidden transition-colors focus-visible:ring-2 disabled:pointer-events-none disabled:opacity-40"

const row = "relative h-9 gap-2.5 px-2.5 text-sm"

type RowProps = {
  label: string
  icon: Icon
  active?: boolean
  collapsed: boolean
  /** How many things under this row wait on a person. */
  needs?: number
  /** The observer's state, as a small dot. */
  live?: string
}

function Contents({ label, icon: Glyph, active, collapsed, needs = 0, live, drill }: RowProps & { drill: boolean }) {
  return (
    <>
      {!collapsed && <RowEdge active={Boolean(active)} needs={false} />}
      <Glyph className={cn(railIcon, !active && "text-muted-foreground")} weight={active ? "fill" : "regular"} aria-hidden />
      <span className={cn(railLabel, "flex-1")}>{label}</span>
      {!collapsed && live && live !== "off" && <span aria-hidden className={cn("size-2 shrink-0 rounded-full", live === "deciding" ? "animate-pulse bg-info" : "bg-success")} />}
      {!collapsed && needs > 0 && <NeedsCount count={needs} label="waiting on you" />}
      {!collapsed && drill && <CaretRight className="text-muted-foreground size-3.5 shrink-0" aria-hidden />}
    </>
  )
}

/** A page of the current scope. */
export function NavLink({ to, onNavigate, ...props }: RowProps & { to: string; onNavigate: () => void }) {
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        isActive={props.active}
        tooltip={props.label}
        className={cn(rail, row)}
        render={<Link to={to} aria-label={props.collapsed ? props.label : undefined} aria-current={props.active ? "page" : undefined} onClick={onNavigate} />}
      >
        <Contents {...props} drill={false} />
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
}

/** A row that opens a panel of its own in place of the list; the caret says so. Collapsed, it opens the sidebar first. */
export function DrillRow({ onOpen, ...props }: RowProps & { onOpen: () => void }) {
  return (
    <SidebarMenuItem>
      <SidebarMenuButton isActive={props.active} tooltip={props.label} aria-label={props.collapsed ? props.label : undefined} className={cn(rail, row)} onClick={onOpen}>
        <Contents {...props} drill />
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
}

/** The way out of a panel: its title, and a caret that leads back to the list it replaced. */
export function BackHeader({ title, onBack, children }: { title: ReactNode; onBack: () => void; children?: ReactNode }) {
  return (
    <div className="mb-1 flex h-9 items-center gap-1">
      <button
        type="button"
        onClick={onBack}
        aria-label="Back"
        title="Back"
        className="text-muted-foreground hover:bg-sidebar-accent hover:text-foreground grid size-8 shrink-0 place-items-center rounded-md outline-hidden transition-colors focus-visible:ring-2 ring-sidebar-ring"
      >
        <CaretLeft className="size-4" aria-hidden />
      </button>
      <h2 className="flex min-w-0 flex-1 items-center gap-2 text-sm font-semibold">{title}</h2>
      {children}
    </div>
  )
}

/** The panel of a drill-in: it arrives from the side so the swap reads as going deeper. */
export function Panel({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={label} className="animate-in fade-in-0 slide-in-from-right-2 px-2 pt-2 duration-150 motion-reduce:animate-none">
      {children}
    </div>
  )
}

/** The one action of the sidebar: start a conversation, in the project you are in when there is one. */
export function NewConversationRow({ to, active, collapsed, onNavigate }: { to: string; active: boolean; collapsed: boolean; onNavigate: () => void }) {
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        tooltip="New conversation"
        className={cn(
          rail,
          row,
          "border-primary/30 bg-primary/12 text-primary hover:bg-primary/20 hover:text-primary active:bg-primary/20 active:text-primary data-active:bg-primary/20 data-active:text-primary border font-medium",
        )}
        render={<Link to={to} aria-label={collapsed ? "New conversation" : undefined} aria-current={active ? "page" : undefined} onClick={onNavigate} />}
      >
        <NotePencil className={railIcon} weight="bold" aria-hidden />
        <span className={railLabel}>New conversation</span>
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
}
