import { MagnifyingGlass, WarningCircle } from "@phosphor-icons/react"
import { Suspense, createContext, useContext, useState, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { Outlet } from "react-router"

import type { Session } from "@/api/types"
import { AppSidebar } from "@/components/app-sidebar"
import { AudienceSwitch } from "@/components/views/audience-switch"
import { CommandMenu } from "@/components/command-menu"
import { ErrorBoundary } from "@/components/error-boundary"
import { Toaster } from "@/components/optics/sonner"
import { SidebarInset, SidebarProvider, SidebarTrigger, useSidebar } from "@/components/optics/sidebar"
import { NotificationMenu } from "@/components/notification-menu"
import { ObserverBubble } from "@/components/observer-bubble"
import { PageSkeleton } from "@/components/page"
import { ProjectSwitcher } from "@/components/project-switcher"
import { themeIcons, themeLabels, themeOrder } from "@/components/shell/theme-options"
import { UserMenu } from "@/components/shell/user-menu"
import { ProjectSync } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

type SignedIn = Extract<Session, { signedIn: true }>

const shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘K" : "Ctrl K"

const SlotContext = createContext<HTMLElement | null>(null)

export function TopBarActions({ children }: { children: ReactNode }) {
  const slot = useContext(SlotContext)
  return slot ? createPortal(children, slot) : null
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
    <SidebarProvider
      defaultOpen={!document.cookie.split("; ").includes("sidebar_state=false")}
      className="h-dvh min-h-0 overflow-hidden"
      style={{ "--sidebar-width": "18rem" } as React.CSSProperties}
    >
      <a href="#main" className="bg-primary text-primary-foreground sr-only z-50 rounded-lg px-3 py-2 text-sm focus:not-sr-only focus:fixed focus:top-2 focus:left-2">
        Skip to content
      </a>
      <AppSidebar user={user} />
      <SidebarInset className="flex h-dvh min-w-0 flex-1 flex-col overflow-hidden">
        {user.environment === "staging" && (
          <div
            role="status"
            className="flex flex-wrap items-center justify-between gap-2 border-b border-warning/40 bg-warning/15 px-3 py-1.5 text-xs text-foreground"
          >
            <div className="flex items-center gap-2 font-medium">
              <WarningCircle className="size-4 shrink-0" aria-hidden />
              <span className="rounded bg-warning/25 px-1.5 py-0.5 font-mono text-[0.6875rem] font-semibold uppercase tracking-wide">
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
          <NotificationMenu />
          <UserMenu user={user} />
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
