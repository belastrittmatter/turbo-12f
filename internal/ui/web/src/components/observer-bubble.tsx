import { Eye, EyeSlash, X } from "@phosphor-icons/react"
import { useReducedMotion } from "motion/react"
import { useCallback, useEffect, useRef, useState, type ComponentProps } from "react"
import { createPortal } from "react-dom"
import { useLocation } from "react-router"

import { useApprovals, useObserver } from "@/api/observer"
import type { ObserverStatus } from "@/api/types"
import { useObserverDock, useObserverDrawerOpen, setObserverDrawerOpen } from "@/components/conversation/observer-slot"
import { ObserverPanel } from "@/components/observer/panel"
import { observerStatusLook } from "@/components/observer-shared"
import { Sheet, SheetDescription, SheetPopup, SheetTitle, SheetTrigger } from "@/components/optics/sheet"
import { toneClasses } from "@/components/status"
import { useIsMobile } from "@/hooks/use-mobile"
import { cn } from "@/lib/utils"

function bubbleLabel(status: ObserverStatus, waiting: number): string {
  const commands = waiting === 1 ? "1 command waits for an OK" : `${waiting} commands wait for an OK`
  return `Observer: ${observerStatusLook[status].label}${waiting > 0 ? `. ${commands}` : ""}`
}

function decodeSegment(segment: string): string {
  try {
    return decodeURIComponent(segment)
  } catch {
    return segment
  }
}

/** Popups and menus close on their own Esc; the drawer must not also close under them. */
const OVERLAY = '[role="dialog"],[role="alertdialog"],[role="menu"],[role="listbox"],[role="combobox"][aria-expanded="true"]'

type PanelProps = Omit<ComponentProps<typeof ObserverPanel>, "heading" | "headerActions" | "onNavigate">

/** How long the drawer takes to slide in and out; the columns around it ease over the same time. */
const SLIDE_MS = 200

/** `phase`: "in" and "out" slide it; "idle" is how it looks on arrival at a page, already open, with no motion. */
function Drawer({ phase, focusOnMount, onClose, panel }: { phase: "in" | "idle" | "out"; focusOnMount: boolean; onClose: () => void; panel: PanelProps }) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (focusOnMount) ref.current?.focus()
  }, [focusOnMount])
  return (
    <div
      ref={ref}
      tabIndex={-1}
      data-slot="observer-drawer"
      data-phase={phase}
      className={cn(
        "bg-card flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border outline-none duration-200 ease-out motion-reduce:animate-none",
        phase === "in" && "animate-in fade-in slide-in-from-right-8",
        phase === "out" && "animate-out fade-out slide-out-to-right-8 fill-mode-forwards pointer-events-none",
      )}
    >
      <ObserverPanel
        {...panel}
        heading={<h2 className="text-base font-semibold">Observer</h2>}
        headerActions={
          <button
            type="button"
            onClick={onClose}
            aria-label="Close the Observer"
            className="text-muted-foreground hover:text-foreground hover:bg-accent focus-visible:ring-ring/50 grid size-7 place-items-center rounded-md outline-none focus-visible:ring-2"
          >
            <X className="size-4" aria-hidden />
          </button>
        }
      />
    </div>
  )
}

export function ObserverBubble({ operator }: { operator: boolean }) {
  const observer = useObserver()
  const approvals = useApprovals()
  const isMobile = useIsMobile()
  const { pathname } = useLocation()
  const projectMatch = /^\/p\/([^/]+)/.exec(pathname)
  const convMatch = /^\/(?:c|r)\/([^/]+)/.exec(pathname)
  const activeProject = projectMatch?.[1] ? decodeSegment(projectMatch[1]) : ""
  const activeConversation = convMatch?.[1] ? decodeSegment(convMatch[1]) : ""
  const [openOn, setOpenOn] = useState<string | null>(null)
  const sheetOpen = openOn === pathname
  const setSheetOpen = (next: boolean) => setOpenOn(next ? pathname : null)
  const status = observer.data?.status ?? "off"
  const on = observer.data?.on ?? false
  const pending = approvals.data?.pending ?? []
  const Glyph = on ? Eye : EyeSlash
  const dock = useObserverDock()
  const drawerOpen = useObserverDrawerOpen()
  const label = bubbleLabel(status, pending.length)
  const docked = dock.trigger !== null
  const beside = docked && dock.room && dock.drawer !== null
  const reduceMotion = useReducedMotion() ?? false
  const [entering, setEntering] = useState(false)
  const [leaving, setLeaving] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const returnFocus = useRef(false)
  const mounted = drawerOpen || leaving

  const panel: PanelProps = { observer: observer.data, error: observer.error, pending, operator, activeProject, activeConversation }

  const openDrawer = () => {
    setLeaving(false)
    setEntering(true)
    setObserverDrawerOpen(true)
  }
  /** The drawer stays mounted while it slides out, so the eye button waits for it to be gone. */
  const closeDrawer = useCallback(
    (focusButton: boolean) => {
      returnFocus.current = focusButton
      setEntering(false)
      setLeaving(!reduceMotion)
      setObserverDrawerOpen(false)
    },
    [reduceMotion],
  )

  useEffect(() => {
    if (!entering) return
    const t = window.setTimeout(() => setEntering(false), SLIDE_MS)
    return () => window.clearTimeout(t)
  }, [entering])

  useEffect(() => {
    if (!leaving) return
    const t = window.setTimeout(() => setLeaving(false), SLIDE_MS)
    return () => window.clearTimeout(t)
  }, [leaving])

  useEffect(() => {
    if (!beside || mounted) return
    if (returnFocus.current) trigger.current?.focus()
    returnFocus.current = false
  }, [beside, mounted])

  useEffect(() => {
    if (!beside || !drawerOpen) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented || e.isComposing) return
      const target = e.target instanceof Element ? e.target : null
      if (target?.closest(OVERLAY)) return
      closeDrawer(Boolean(target?.closest('[data-slot="observer-drawer"]')))
    }
    document.addEventListener("keydown", onKey)
    return () => document.removeEventListener("keydown", onKey)
  }, [beside, drawerOpen, closeDrawer])

  const eye = (
    <span className={cn("relative grid shrink-0 place-items-center rounded-full", docked ? "bg-muted size-9" : "size-full")}>
      <Glyph className="size-5" weight={on ? "fill" : "regular"} aria-hidden />
      <span
        aria-hidden
        data-slot="observer-dot"
        className={cn(
          "ring-background absolute right-0.5 bottom-0.5 size-3 rounded-full ring-2",
          on ? "bg-success" : "bg-muted-foreground",
          status === "deciding" && "animate-pulse motion-reduce:animate-none",
        )}
      />
      {pending.length > 0 && (
        <span
          aria-hidden
          data-slot="observer-count"
          className={cn(
            "absolute -top-1 -right-1 grid h-5 min-w-5 place-items-center rounded-full px-1 text-[0.6875rem] font-semibold text-warning tabular-nums",
            toneClasses.warn.dot,
          )}
        >
          {pending.length > 99 ? "99+" : pending.length}
        </span>
      )}
    </span>
  )

  const dockedClass =
    "text-muted-foreground hover:text-foreground hover:bg-accent focus-visible:ring-ring/50 flex items-center gap-2.5 rounded-xl border p-1.5 text-left @4xl:pr-3 outline-none transition-colors focus-visible:ring-2 @4xl:w-full"
  const dockedLabel = (
    <span className="hidden min-w-0 leading-tight @4xl:grid">
      <span className="text-foreground text-sm font-medium">Observer</span>
      <span className="truncate text-xs">{pending.length > 0 ? `${pending.length} waiting for an OK` : observerStatusLook[status].label}</span>
    </span>
  )

  if (beside) {
    return (
      <>
        {!mounted && dock.trigger
          ? createPortal(
              <button ref={trigger} type="button" aria-label={label} aria-expanded={false} data-on={on ? "true" : "false"} onClick={openDrawer} className={dockedClass}>
                {eye}
                {dockedLabel}
              </button>,
              dock.trigger,
            )
          : null}
        {mounted && dock.drawer
          ? createPortal(
              <Drawer phase={drawerOpen ? (entering ? "in" : "idle") : "out"} focusOnMount={entering} onClose={() => closeDrawer(true)} panel={panel} />,
              dock.drawer,
            )
          : null}
      </>
    )
  }

  const sheetTrigger = docked ? (
    <SheetTrigger render={<button type="button" aria-label={label} data-on={on ? "true" : "false"} className={dockedClass} />}>
      {eye}
      {dockedLabel}
    </SheetTrigger>
  ) : (
    <SheetTrigger
      render={
        <button
          type="button"
          aria-label={label}
          data-on={on ? "true" : "false"}
          className={cn(
            "focus-visible:ring-ring/50 fixed right-4 bottom-5 z-40 grid size-11 place-items-center rounded-full border shadow-lg outline-none transition-[transform,background-color] focus-visible:ring-4 active:scale-95 motion-reduce:transition-none",
            on ? "border-border bg-white text-muted-foreground hover:bg-muted-foreground" : "bg-background/95 text-muted-foreground hover:bg-accent hover:text-foreground backdrop-blur",
          )}
        />
      }
    >
      {eye}
    </SheetTrigger>
  )

  return (
    <Sheet open={sheetOpen} onOpenChange={setSheetOpen}>
      {dock.trigger ? createPortal(sheetTrigger, dock.trigger) : sheetTrigger}
      <SheetPopup side={isMobile ? "bottom" : "right"} className={isMobile ? "max-h-[85dvh] gap-0 rounded-t-2xl p-0" : "h-dvh w-full gap-0 p-0 sm:max-w-md"}>
        <SheetDescription className="sr-only">What the Observer waits for, is doing now, and decided lately.</SheetDescription>
        <ObserverPanel
          {...panel}
          heading={<SheetTitle className="text-base font-semibold">Observer</SheetTitle>}
          headerActions={<span aria-hidden className="w-7" />}
          onNavigate={() => setSheetOpen(false)}
        />
      </SheetPopup>
    </Sheet>
  )
}
