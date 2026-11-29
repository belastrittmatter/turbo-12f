import { CaretUpDown, GearSix, LinkSimple, MagnifyingGlass, Monitor, Moon, Plus, SignOut, Sun, WarningCircle, type Icon } from "@phosphor-icons/react"
import { Suspense, createContext, useContext, useState, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { Link, Outlet, useNavigate } from "react-router"

import { api } from "@/api/client"
import type { Session } from "@/api/types"
import { AppSidebar } from "@/components/app-sidebar"
import { AudienceSwitch } from "@/components/views/audience-switch"
import { CommandMenu } from "@/components/command-menu"
import { ErrorBoundary } from "@/components/error-boundary"
import { Badge } from "@/components/optics/badge"
import { buttonVariants } from "@/components/optics/button"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/optics/dropdown-menu"
import { toast, Toaster } from "@/components/optics/sonner"
import { SidebarInset, SidebarMenuButton, SidebarProvider, SidebarTrigger, useSidebar } from "@/components/optics/sidebar"
import { NotificationMenu } from "@/components/notification-menu"
import { ObserverBubble } from "@/components/observer-bubble"
import { PageSkeleton } from "@/components/page"
import { ProjectSwitcher } from "@/components/project-switcher"
import { ProjectSync } from "@/lib/projects"
import { useApp } from "@/lib/store"
import type { ThemePref } from "@/lib/theme"
import { cn } from "@/lib/utils"

type SignedIn = Extract<Session, { signedIn: true }>

const shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘K" : "Ctrl K"
const themeLabels: Record<ThemePref, string> = { system: "System", light: "Light", dark: "Dark" }
const themeIcons: Record<ThemePref, Icon> = { system: Monitor, light: Sun, dark: Moon }
const themeOrder: ThemePref[] = ["light", "dark", "system"]

const rail =
  "group-data-[collapsible=icon]:size-10! group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:gap-0 group-data-[collapsible=icon]:p-0! group-data-[collapsible=icon]:data-active:bg-sidebar-primary group-data-[collapsible=icon]:data-active:text-sidebar-primary-foreground"

const SlotContext = createContext<HTMLElement | null>(null)

export function TopBarActions({ children }: { children: ReactNode }) {
  const slot = useContext(SlotContext)
  return slot ? createPortal(children, slot) : null
}

function useSignOut() {
  const navigate = useNavigate()
  const setSession = useApp((s) => s.setSession)
  return async () => {
    try {
      await api.post("/api/signout")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Sign out did not go through.")
      return
    }
    setSession(await api.session())
    navigate("/signin")
  }
}

export function ThemeSwitch({ className }: { className?: string }) {
  const pref = useApp((s) => s.themePref)
  const setPref = useApp((s) => s.setThemePref)
  return (
    <div role="group" aria-label="Theme" className={cn("bg-muted/60 inline-flex rounded-lg border p-0.5", className)}>
      {themeOrder.map((key) => {
        const Glyph = themeIcons[key]
        return (
          <button
            key={key}
            type="button"
            aria-pressed={pref === key}
            aria-label={themeLabels[key]}
            title={themeLabels[key]}
            onClick={() => setPref(key)}
            className={cn(
              "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 grid h-7 w-8 place-items-center rounded-md outline-none transition-colors focus-visible:ring-2",
              pref === key && "bg-background text-foreground shadow-sm ring-1 ring-black/5 dark:ring-white/10",
            )}
          >
            <Glyph className="size-4" aria-hidden />
          </button>
        )
      })}
    </div>
  )
}

function UserMenu({ user }: { user: SignedIn }) {
  const navigate = useNavigate()
  const signOut = useSignOut()
  const pref = useApp((s) => s.themePref)
  const setPref = useApp((s) => s.setThemePref)
  const setSession = useApp((s) => s.setSession)
  const [linkingTS, setLinkingTS] = useState(false)
  const shownName = user.displayName?.trim() || user.email

  const linkTailscale = async () => {
    setLinkingTS(true)
    try {
      const res = await api.post<{ notice?: string }>("/api/account/tailscale")
      setSession(await api.session())
      toast.success(res.notice ?? "Tailscale account linked.")
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not link Tailscale account.")
    } finally {
      setLinkingTS(false)
    }
  }

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <SidebarMenuButton size="lg" tooltip={shownName} aria-label="Account menu" className={cn("data-open:bg-sidebar-accent", rail)}>
            <span className="bg-primary text-primary-foreground grid size-8 shrink-0 place-items-center rounded-full text-xs font-semibold uppercase">{shownName.slice(0, 1)}</span>
            <span className="grid min-w-0 flex-1 text-left leading-tight group-data-[collapsible=icon]:hidden">
              <span className="truncate text-sm font-medium">{shownName}</span>
              <span className="text-muted-foreground truncate text-xs">{user.operator ? "Operator" : "Member"}</span>
            </span>
            <CaretUpDown className="text-muted-foreground size-4 shrink-0 group-data-[collapsible=icon]:hidden" aria-hidden />
          </SidebarMenuButton>
        }
      />
      <DropdownMenuContent align="end" side="top" className="min-w-56">
        <DropdownMenuLabel>
          <span className="text-foreground block truncate text-sm">{shownName}</span>
          {shownName !== user.email && <span className="text-muted-foreground block truncate text-xs font-normal">{user.email}</span>}
          {user.operator && <Badge variant="secondary" className="mt-1">Operator</Badge>}
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <div className="px-2 py-1.5">
          <div role="group" aria-label="Theme" className="bg-muted/60 grid grid-cols-3 rounded-lg border p-0.5">
            {themeOrder.map((key) => {
              const Glyph = themeIcons[key]
              const active = pref === key
              return (
                <button
                  key={key}
                  type="button"
                  aria-pressed={active}
                  onClick={() => setPref(key)}
                  className={cn(
                    "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 inline-flex h-7 items-center justify-center gap-1 rounded-md px-2 text-xs font-medium outline-none transition-colors focus-visible:ring-2",
                    active && "bg-background text-foreground shadow-sm ring-1 ring-black/5 dark:ring-white/10",
                  )}
                >
                  <Glyph className="size-3.5 shrink-0" aria-hidden />
                  <span>{themeLabels[key]}</span>
                </button>
              )
            })}
          </div>
        </div>
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={() => navigate("/settings")}>
          <GearSix aria-hidden /> Settings
        </DropdownMenuItem>
        {user.currentTailscale && (
          <DropdownMenuItem disabled={linkingTS} onClick={() => void linkTailscale()}>
            <LinkSimple aria-hidden /> Link Tailscale ({user.currentTailscale})
          </DropdownMenuItem>
        )}
        <DropdownMenuItem onClick={() => void signOut()}>
          <SignOut aria-hidden /> Sign out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
function SearchBar() {
  const setCommandOpen = useApp((s) => s.setCommandOpen)
  return (
    <>
      <button
        type="button"
        onClick={() => setCommandOpen(true)}
        className="border-input bg-background text-muted-foreground hover:bg-accent focus-visible:ring-ring/50 hidden h-8 min-w-0 flex-1 items-center gap-2 rounded-lg border px-3 text-sm outline-none focus-visible:ring-2 md:flex md:max-w-md"
      >
        <MagnifyingGlass className="size-4 shrink-0" aria-hidden />
        <span className="min-w-0 flex-1 truncate text-left">Search projects and conversations</span>
        <kbd className="bg-muted rounded border px-1.5 font-mono text-[0.625rem]">{shortcut}</kbd>
      </button>
      <button
        type="button"
        aria-label="Search"
        onClick={() => setCommandOpen(true)}
        className="text-muted-foreground hover:bg-accent focus-visible:ring-ring/50 grid size-8 place-items-center rounded-lg outline-none focus-visible:ring-2 md:hidden"
      >
        <MagnifyingGlass className="size-4" aria-hidden />
      </button>
    </>
  )
}

function MobileSidebarTrigger() {
  const { isMobile } = useSidebar()
  if (isMobile === false) return null
  return <SidebarTrigger aria-label="Open menu" className={isMobile === null ? "lg:hidden" : undefined} />
}

export function AppShell({ user }: { user: SignedIn }) {
  const [slot, setSlot] = useState<HTMLElement | null>(null)
  return (
    <SidebarProvider defaultOpen={!document.cookie.split("; ").includes("sidebar_state=false")} className="h-dvh min-h-0 overflow-hidden">
      <a href="#main" className="bg-primary text-primary-foreground sr-only z-50 rounded-lg px-3 py-2 text-sm focus:not-sr-only focus:fixed focus:top-2 focus:left-2">
        Skip to content
      </a>
      <AppSidebar user={user} footer={<UserMenu user={user} />} />
      <SidebarInset className="flex h-dvh min-w-0 flex-1 flex-col overflow-hidden">
        {user.environment === "staging" && (
          <div
            role="status"
            className="flex flex-wrap items-center justify-between gap-2 border-b border-amber-500/30 bg-amber-500/15 px-3 py-1.5 text-xs text-amber-950 dark:text-amber-200"
          >
            <div className="flex items-center gap-2 font-medium">
              <WarningCircle className="size-4 shrink-0" aria-hidden />
              <span className="rounded bg-amber-500/25 px-1.5 py-0.5 font-mono text-[0.6875rem] font-semibold uppercase tracking-wide">
                Staging sandbox
              </span>
              <span>
                Safe test environment · state branch <code className="font-mono">{user.stateBranch || "staging"}</code> — production projects are isolated
              </span>
            </div>
          </div>
        )}
        <header className="bg-background flex h-12 shrink-0 items-center gap-2 border-b px-3">
          <MobileSidebarTrigger />
          <ProjectSwitcher />
          <div className="flex min-w-0 flex-1 items-center justify-center">
            <SearchBar />
          </div>
          <AudienceSwitch />
          <div ref={setSlot} className="flex min-w-fit items-center justify-end gap-2" />
          <Link to="/" aria-label="New Project" className={buttonVariants({ size: "sm", variant: "outline", className: "shrink-0" })}>
            <Plus aria-hidden />
            <span className="hidden sm:inline">New Project</span>
          </Link>
          <NotificationMenu />
        </header>
        <SlotContext.Provider value={slot}>
          <div id="main" tabIndex={-1} className="min-h-0 flex-1 overflow-y-auto overscroll-contain outline-none">
            <ErrorBoundary>
              <Suspense fallback={<div className="p-6"><PageSkeleton /></div>}>
                <Outlet />
              </Suspense>
            </ErrorBoundary>
          </div>
        </SlotContext.Provider>
      </SidebarInset>
      <CommandMenu user={user} />
      <ObserverBubble operator={user.operator} />
      <ProjectSync />
      <Toaster besideBubble />
    </SidebarProvider>
  )
}
