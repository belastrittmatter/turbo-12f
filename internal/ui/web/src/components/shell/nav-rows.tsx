import { CaretLeft, CaretRight, NotePencil, type Icon } from "@phosphor-icons/react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import { SidebarMenuButton, SidebarMenuItem } from "@/components/optics/sidebar"
import { NeedsCount, RowEdge } from "@/components/shell/marks"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

/** Collapsed to icons, a row is a square tile; the active one is filled. */
export const rail =
  "group-data-[collapsible=icon]:size-10! group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:gap-0 group-data-[collapsible=icon]:p-0! group-data-[collapsible=icon]:data-active:bg-sidebar-primary group-data-[collapsible=icon]:data-active:text-sidebar-primary-foreground"
export const railIcon = "size-[18px] shrink-0 group-data-[collapsible=icon]:size-5"
export const railLabel = "truncate group-data-[collapsible=icon]:hidden"
export const focusRing = "ring-sidebar-ring outline-none focus-visible:ring-2"
export const iconButton =
  "text-muted-foreground hover:bg-sidebar-accent hover:text-foreground ring-sidebar-ring grid size-7 place-items-center rounded-md outline-hidden transition-colors focus-visible:ring-2 disabled:opacity-40"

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

/** A page of the current scope. With `unavailable` it keeps its place in the list but cannot be opened, and says why. */
export function NavLink({ to, onNavigate, unavailable, ...props }: RowProps & { to: string; onNavigate: () => void; unavailable?: string }) {
  if (unavailable) {
    return (
      <SidebarMenuItem>
        <SidebarMenuButton
          aria-disabled="true"
          tabIndex={-1}
          tooltip={`${props.label}: ${unavailable}`}
          className={cn(rail, row, "cursor-not-allowed opacity-45 hover:bg-transparent active:bg-transparent")}
          render={<span aria-label={`${props.label}. ${unavailable}`} role="link" />}
        >
          <Contents {...props} drill={false} />
        </SidebarMenuButton>
      </SidebarMenuItem>
    )
  }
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
      <SidebarMenuButton isActive={props.active} tooltip={props.label} aria-label={props.collapsed ? props.label : undefined} data-drill={props.label} data-active={props.active ? "true" : undefined} className={cn(rail, row)} onClick={onOpen}>
        <Contents {...props} drill />
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
}

/** The way out of a panel: the whole header is one button, a caret and the title. `actions` sit in the same row, outside the button. */
export function BackHeader({ title, name, onBack, actions }: { title: ReactNode; name: string; onBack: () => void; actions?: ReactNode }) {
  return (
    <div className="relative mb-1">
      <Tip label="Back">
        <button
          type="button"
          onClick={onBack}
          aria-label={`Back from ${name}`}
          className={cn(
            "group/back text-foreground hover:bg-sidebar-accent flex h-9 w-full items-center gap-2 rounded-lg pl-1.5 text-left text-sm font-semibold transition-colors",
            actions ? "pr-9" : "pr-2.5",
            focusRing,
          )}
        >
          <CaretLeft className="text-muted-foreground size-4 shrink-0 transition-transform duration-150 ease-out group-hover/back:-translate-x-0.5 group-focus-visible/back:-translate-x-0.5 motion-reduce:transition-none" aria-hidden />
          <span className="flex min-w-0 flex-1 items-center gap-2">{title}</span>
        </button>
      </Tip>
      {actions && <div className="absolute top-1 right-1">{actions}</div>}
    </div>
  )
}

/** The panel of a drill-in. `PanelStage` slides it in and out. */
export function Panel({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={label} className="px-2 pt-2">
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
