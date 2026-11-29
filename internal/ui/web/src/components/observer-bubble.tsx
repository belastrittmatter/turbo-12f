import { ArrowRight, Eye, EyeSlash, PencilSimple, Sparkle, X } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { Link, useLocation } from "react-router"

import type { ApiError } from "@/api/client"
import { setObserver, useApprovals, useObserver, type ObserverScope } from "@/api/observer"
import type { Approval, ObserverPage, ObserverStatus } from "@/api/types"
import { CommandApprovals, RequestLink } from "@/components/command-approvals"
import { useObserverSlot } from "@/components/conversation/observer-slot"
import { ObserverEntryCard, ObserverProjectBadge, ObserverStatusDot, observerKinds, observerStatusLook } from "@/components/observer-shared"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Sheet, SheetDescription, SheetPopup, SheetTitle, SheetTrigger } from "@/components/optics/sheet"
import { toast } from "@/components/optics/sonner"
import { Switch } from "@/components/optics/switch"
import { toneClasses } from "@/components/status"
import { useIsMobile } from "@/hooks/use-mobile"
import { formatAgoAt } from "@/lib/format"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"

const intro = "Acts in your place when the factory needs a confirmation, answer, or approval, recording each choice and reason."

function bubbleLabel(status: ObserverStatus, waiting: number): string {
  const commands = waiting === 1 ? "1 command waits for an OK" : `${waiting} commands wait for an OK`
  return `Observer: ${observerStatusLook[status].label}${waiting > 0 ? `. ${commands}` : ""}`
}

function toggleTarget(list: string[], id: string): string[] {
  return list.includes(id) ? list.filter((item) => item !== id) : [...list, id]
}

function decodeSegment(segment: string): string {
  try {
    return decodeURIComponent(segment)
  } catch {
    return segment
  }
}

function Now({
  observer,
  error,
  operator,
  activeProject,
  activeConversation,
  onCloseDrawer,
}: {
  observer: ObserverPage | null
  error: ApiError | null
  operator: boolean
  activeProject: string
  activeConversation: string
  onCloseDrawer: () => void
}) {
  const [saving, setSaving] = useState(false)
  const [picking, setPicking] = useState(false)
  const [draftProjects, setDraftProjects] = useState<string[]>([])
  const [draftConvs, setDraftConvs] = useState<string[]>([])
  const [query, setQuery] = useState("")
  const [showCompleted, setShowCompleted] = useState(false)

  if (!observer) {
    return <p className="text-muted-foreground text-sm">{error ? `The Observer did not load: ${error.message}` : "Loading the Observer."}</p>
  }
  const look = observerStatusLook[observer.status]
  const current = observer.current
  const profileReady = observer.profileReady
  const availableProjects = observer.availableProjects ?? []
  const availableConvs = observer.availableConversations ?? []
  const activeProjects = observer.projects ?? []
  const activeConvs = observer.conversations ?? []
  const convByID = new Map(availableConvs.map((c) => [c.id, c]))

  const applyScope = async (on: boolean, scope?: ObserverScope, okMsg?: string) => {
    setSaving(true)
    try {
      await setObserver(on, scope)
      setPicking(false)
      toast.success(okMsg ?? (on ? "The Observer is watching your selected targets." : "The Observer is off. The factory waits for people."))
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "The Observer was not switched.")
    } finally {
      setSaving(false)
    }
  }

  const openPicker = (forEdit: boolean) => {
    let initProjects: string[] = []
    let initConvs: string[] = []
    if (forEdit) {
      initProjects = activeProjects.filter((p) => availableProjects.includes(p))
      initConvs = activeConvs.filter((id) => convByID.has(id))
    } else if (activeConversation && convByID.has(activeConversation)) {
      initConvs = [activeConversation]
    } else if (activeProject && availableProjects.includes(activeProject)) {
      initProjects = [activeProject]
    }
    setDraftProjects(initProjects)
    setDraftConvs(initConvs)
    setQuery("")
    setShowCompleted(initConvs.some((id) => convByID.get(id)?.done))
    setPicking(true)
  }

  const toggleSwitch = (checked: boolean) => {
    if (checked) {
      openPicker(observer.on)
      return
    }
    if (!observer.on) {
      setPicking(false)
      return
    }
    void applyScope(false)
  }

  const removeProjectTarget = (p: string) => {
    const nextProjects = activeProjects.filter((item) => item !== p)
    if (nextProjects.length === 0 && activeConvs.length === 0) {
      void applyScope(false)
      return
    }
    void applyScope(true, { projects: nextProjects, conversations: activeConvs }, `Stopped observing ${p}.`)
  }

  const removeConvTarget = (id: string) => {
    const nextConvs = activeConvs.filter((item) => item !== id)
    if (activeProjects.length === 0 && nextConvs.length === 0) {
      void applyScope(false)
      return
    }
    void applyScope(true, { projects: activeProjects, conversations: nextConvs }, `Stopped observing ${id}.`)
  }

  const contextIsConv = Boolean(activeConversation && convByID.has(activeConversation))
  const contextIsProd = Boolean(!contextIsConv && activeProject && availableProjects.includes(activeProject))
  const watchingContextConv = contextIsConv && observer.on && activeConvs.includes(activeConversation)
  const watchingContextProd = contextIsProd && observer.on && activeProjects.includes(activeProject)

  const quickToggleContext = () => {
    if (contextIsConv) {
      if (watchingContextConv) {
        removeConvTarget(activeConversation)
      } else {
        const nextConvs = [...new Set([...activeConvs, activeConversation])]
        void applyScope(true, { projects: activeProjects, conversations: nextConvs }, `Watching ${activeConversation}.`)
      }
    } else if (contextIsProd) {
      if (watchingContextProd) {
        removeProjectTarget(activeProject)
      } else {
        const nextProjects = [...new Set([...activeProjects, activeProject])]
        void applyScope(true, { projects: nextProjects, conversations: activeConvs }, `Watching project ${activeProject}.`)
      }
    }
  }

  const normalizedQuery = query.trim().toLowerCase()
  const filteredConvs = availableConvs.filter((c) => {
    if (!showCompleted && c.done && !draftConvs.includes(c.id)) return false
    if (!normalizedQuery) return true
    return (
      c.id.toLowerCase().includes(normalizedQuery) ||
      plainTitle(c.title).toLowerCase().includes(normalizedQuery) ||
      (c.project ?? "").toLowerCase().includes(normalizedQuery)
    )
  })
  const completedCount = availableConvs.filter((c) => c.done).length
  const totalSelected = draftProjects.length + draftConvs.length
  const hasAnyOptions = availableProjects.length > 0 || availableConvs.length > 0

  return (
    <div className="grid gap-3">
      <div className="bg-muted/35 grid gap-2 rounded-xl border p-3">
        <div className="flex items-center gap-2">
          <ObserverStatusDot status={observer.status} />
          <span className="text-sm font-medium">{look.label}</span>
          {operator && (
            <label className="text-muted-foreground ml-auto flex items-center gap-2 text-xs">
              {observer.on ? "On" : picking ? "Choose scope" : "Off"}
              <Switch checked={observer.on || picking} disabled={saving} onCheckedChange={toggleSwitch} aria-label="Observer on" />
            </label>
          )}
        </div>
        {current ? (
          <p className="flex flex-wrap items-center gap-1.5 text-sm text-pretty">
            <span>
              {observerKinds[current.kind].label} in <RequestLink id={current.request} tab={observerKinds[current.kind].tab} />
            </span>
            <ObserverProjectBadge project={current.project} />
            {current.item && <span className="text-muted-foreground font-mono text-xs">{current.item}</span>}
          </p>
        ) : (
          <p className="text-muted-foreground text-xs text-pretty">{look.idle}</p>
        )}
        {observer.on && observer.by && (
          <p className="text-muted-foreground text-[0.6875rem]">
            Acts for {observer.by} · since {formatAgoAt(observer.since)}
          </p>
        )}
        {!operator && <p className="text-muted-foreground text-xs">Only an Operator can switch it on or off.</p>}
      </div>

      {operator && (contextIsConv || contextIsProd) && !picking && (
        <div className="flex items-center justify-between gap-2 rounded-xl border px-3 py-2.5">
          <div className="min-w-0">
            <p className="text-muted-foreground text-[0.6875rem] font-medium uppercase tracking-wider">
              {contextIsConv ? "This conversation" : "This project"}
            </p>
            <p className="truncate font-mono text-xs font-medium">
              {contextIsConv ? plainTitle(convByID.get(activeConversation)?.title ?? activeConversation) : activeProject}
            </p>
          </div>
          <Button
            type="button"
            size="xs"
            variant={watchingContextConv || watchingContextProd ? "outline" : "default"}
            disabled={saving}
            onClick={quickToggleContext}
          >
            {watchingContextConv || watchingContextProd ? "Stop watching" : "Watch now"}
          </Button>
        </div>
      )}

      {observer.on && (activeProjects.length > 0 || activeConvs.length > 0) && !picking && (
        <div className="grid gap-1.5">
          <div className="flex flex-wrap items-center gap-1.5">
            {activeProjects.map((p) => (
              <Badge key={`prod-${p}`} variant="secondary" className="gap-1 pr-1 font-mono text-[0.6875rem]">
                <span>Project: {p}</span>
                {operator && (
                  <button
                    type="button"
                    disabled={saving}
                    onClick={() => removeProjectTarget(p)}
                    aria-label={`Remove project ${p}`}
                    className="text-muted-foreground hover:text-foreground rounded-full p-0.5"
                  >
                    <X className="size-3" aria-hidden />
                  </button>
                )}
              </Badge>
            ))}
            {activeConvs.map((id) => {
              const info = convByID.get(id)
              return (
                <Badge key={`conv-${id}`} variant="outline" className="gap-1 pr-1 text-[0.6875rem]">
                  <span className="max-w-36 truncate">{info ? plainTitle(info.title) : id}</span>
                  <span className="text-muted-foreground font-mono">{id}</span>
                  {operator && (
                    <button
                      type="button"
                      disabled={saving}
                      onClick={() => removeConvTarget(id)}
                      aria-label={`Remove conversation ${id}`}
                      className="text-muted-foreground hover:text-foreground rounded-full p-0.5"
                    >
                      <X className="size-3" aria-hidden />
                    </button>
                  )}
                </Badge>
              )
            })}
            {operator && (
              <Button type="button" variant="ghost" size="xs" disabled={saving} onClick={() => openPicker(true)} className="h-6 px-2 text-xs">
                <PencilSimple className="size-3" aria-hidden /> Edit scope
              </Button>
            )}
          </div>
        </div>
      )}

      {picking && operator && (
        <div className="bg-muted/35 grid gap-3 rounded-xl border p-3 text-xs">
          <div className="space-y-1">
            <p className="font-medium">Choose what to observe</p>
            <p className="text-muted-foreground text-pretty">
              Observer only acts on the projects or conversations you pick here, so older conversations are not retriggered.
            </p>
          </div>
          {!hasAnyOptions ? (
            <p className="text-muted-foreground text-pretty">No projects or conversations available to observe yet.</p>
          ) : (
            <div className="grid gap-3">
              {availableProjects.length > 0 && (
                <div className="grid gap-1.5">
                  <p className="text-muted-foreground font-medium">Projects</p>
                  <div className="grid max-h-28 gap-1 overflow-y-auto">
                    {availableProjects.map((p) => {
                      const checked = draftProjects.includes(p)
                      return (
                        <label key={p} className="hover:bg-accent/60 flex cursor-pointer items-center gap-2 rounded-md px-1.5 py-1">
                          <input
                            type="checkbox"
                            checked={checked}
                            disabled={saving}
                            onChange={() => setDraftProjects((cur) => toggleTarget(cur, p))}
                            className="accent-primary size-3.5 shrink-0 rounded"
                          />
                          <span className="truncate font-mono">{p}</span>
                        </label>
                      )
                    })}
                  </div>
                </div>
              )}
              {availableConvs.length > 0 && (
                <div className="grid gap-1.5">
                  <div className="flex items-center justify-between gap-2">
                    <p className="text-muted-foreground font-medium">Conversations</p>
                    {completedCount > 0 && (
                      <button
                        type="button"
                        onClick={() => setShowCompleted((v) => !v)}
                        className="text-muted-foreground hover:text-foreground underline-offset-4 hover:underline"
                      >
                        {showCompleted ? "Hide completed" : `Show completed (${completedCount})`}
                      </button>
                    )}
                  </div>
                  {availableConvs.length > 5 && (
                    <Input
                      value={query}
                      onChange={(e) => setQuery(e.target.value)}
                      placeholder="Filter conversations"
                      aria-label="Filter conversations"
                      className="h-7 text-xs"
                    />
                  )}
                  <div className="grid max-h-36 gap-1 overflow-y-auto">
                    {filteredConvs.length === 0 ? (
                      <p className="text-muted-foreground px-1.5 py-1">No matching conversations.</p>
                    ) : (
                      filteredConvs.map((c) => {
                        const checked = draftConvs.includes(c.id)
                        const label = plainTitle(c.title)
                        return (
                          <label key={c.id} className="hover:bg-accent/60 flex cursor-pointer items-start gap-2 rounded-md px-1.5 py-1">
                            <input
                              type="checkbox"
                              checked={checked}
                              disabled={saving}
                              onChange={() => setDraftConvs((cur) => toggleTarget(cur, c.id))}
                              className="accent-primary mt-0.5 size-3.5 shrink-0 rounded"
                            />
                            <span className="grid min-w-0 flex-1 gap-0.5">
                              <span className="truncate font-medium">{label}</span>
                              <span className="text-muted-foreground flex flex-wrap items-center gap-1.5 text-[0.6875rem]">
                                <span className="font-mono">{c.id}</span>
                                {c.project && <span>· {c.project}</span>}
                                {c.done && <span>· {c.state}</span>}
                              </span>
                            </span>
                          </label>
                        )
                      })
                    )}
                  </div>
                </div>
              )}
            </div>
          )}
          <div className="flex flex-wrap items-center justify-end gap-2 border-t pt-2">
            <Button type="button" variant="outline" size="sm" disabled={saving} onClick={() => setPicking(false)}>
              Cancel
            </Button>
            <Button
              type="button"
              size="sm"
              disabled={saving || totalSelected === 0}
              onClick={() =>
                void applyScope(
                  true,
                  { projects: draftProjects, conversations: draftConvs },
                  observer.on ? "Observer scope updated." : "The Observer is watching your selected targets.",
                )
              }
            >
              {observer.on ? "Update scope" : "Start observing"}
            </Button>
          </div>
        </div>
      )}

      {profileReady === true && (
        <p className="text-muted-foreground flex items-center justify-between gap-2 text-xs">
          <span className="inline-flex items-center gap-1.5">
            <Sparkle className="size-3.5" aria-hidden />
            Your Observer profile is active.
          </span>
          <Link to="/profile" onClick={onCloseDrawer} className="text-foreground font-medium underline-offset-4 hover:underline">
            Edit profile
          </Link>
        </p>
      )}
      {profileReady === false && (
        <div className="bg-muted/40 flex flex-wrap items-center justify-between gap-2 rounded-lg border px-2.5 py-2 text-xs">
          <span className="text-muted-foreground text-pretty">Add your style and preferences so Observer answers like you instead of guessing.</span>
          <Link to="/profile" onClick={onCloseDrawer} className="text-foreground shrink-0 font-medium underline underline-offset-4">
            Set up profile
          </Link>
        </div>
      )}
    </div>
  )
}

function Section({ title, count, action, children }: { title: string; count?: number; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="grid gap-3 border-t p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="flex items-center gap-2 text-sm font-medium">
          {title}
          {count !== undefined && count > 0 && <span className={cn("rounded-full px-1.5 text-xs tabular-nums", toneClasses.warn.chip)}>{count}</span>}
        </h3>
        {action}
      </div>
      {children}
    </section>
  )
}

function Panel({
  observer,
  error,
  pending,
  operator,
  activeProject,
  activeConversation,
  onCloseDrawer,
}: {
  observer: ObserverPage | null
  error: ApiError | null
  pending: Approval[]
  operator: boolean
  activeProject: string
  activeConversation: string
  onCloseDrawer: () => void
}) {
  const [showAllOnProject, setShowAllOnProject] = useState<string | null>(null)
  const scopedProject = activeProject && showAllOnProject !== activeProject ? activeProject : ""
  const allLog = observer?.log ?? []
  const log = scopedProject ? allLog.filter((e) => e.project === scopedProject) : allLog
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="border-b p-4 pr-11">
        <div className="flex items-center justify-between gap-2">
          <SheetTitle className="text-base font-semibold">Observer</SheetTitle>
          <Link to="/observer" onClick={onCloseDrawer} className="text-primary inline-flex items-center gap-1 text-xs font-medium hover:underline">
            Full view <ArrowRight className="size-3" aria-hidden />
          </Link>
        </div>
        <SheetDescription className="mt-1 text-xs text-pretty">{intro}</SheetDescription>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain">
        <div className="p-4">
          <Now
            observer={observer}
            error={error}
            operator={operator}
            activeProject={activeProject}
            activeConversation={activeConversation}
            onCloseDrawer={onCloseDrawer}
          />
        </div>
        {pending.length > 0 && (
          <Section title="Commands waiting for an OK" count={pending.length}>
            <CommandApprovals items={pending} showRequest />
          </Section>
        )}
        <Section
          title="Decisions"
          action={
            <div className="flex items-center gap-2">
              {activeProject && allLog.length > 0 && (
                <div role="group" aria-label="Filter decisions" className="bg-muted/60 inline-flex rounded-md border p-0.5 text-[0.6875rem]">
                  <button
                    type="button"
                    aria-pressed={Boolean(scopedProject)}
                    onClick={() => setShowAllOnProject(null)}
                    className={cn(
                      "rounded px-2 py-0.5 font-mono transition-colors",
                      scopedProject ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground",
                    )}
                  >
                    {activeProject}
                  </button>
                  <button
                    type="button"
                    aria-pressed={!scopedProject}
                    onClick={() => setShowAllOnProject(activeProject)}
                    className={cn(
                      "rounded px-2 py-0.5 transition-colors",
                      !scopedProject ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground",
                    )}
                  >
                    All
                  </button>
                </div>
              )}
              {log.length > 8 && (
                <Link to="/observer" onClick={onCloseDrawer} className="text-muted-foreground hover:text-foreground text-xs hover:underline">
                  View all ({log.length})
                </Link>
              )}
            </div>
          }
        >
          {log.length === 0 ? (
            <p className="text-muted-foreground text-sm text-pretty">
              {scopedProject
                ? `No Observer decisions for ${scopedProject} yet.`
                : "No decisions yet. Each one shows here with its reasons once the Observer acts."}
            </p>
          ) : (
            <ul className="grid gap-4 divide-y [&>li]:pt-4 [&>li:first-child]:pt-0">
              {log.slice(0, 12).map((e, i) => (
                <ObserverEntryCard key={`${e.at}-${e.kind}-${e.item}-${i}`} entry={e} />
              ))}
            </ul>
          )}
        </Section>
      </div>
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
  const open = openOn === pathname
  const setOpen = (next: boolean) => setOpenOn(next ? pathname : null)
  const status = observer.data?.status ?? "off"
  const on = observer.data?.on ?? false
  const pending = approvals.data?.pending ?? []
  const Glyph = on ? Eye : EyeSlash
  const slot = useObserverSlot()
  const label = bubbleLabel(status, pending.length)
  const docked = slot !== null

  const dot = (
    <span
      aria-hidden
      data-slot="observer-dot"
      className={cn(
        "ring-background absolute right-0.5 bottom-0.5 size-3 rounded-full ring-2",
        on ? "bg-success" : "bg-muted-foreground",
        status === "deciding" && "animate-pulse motion-reduce:animate-none",
      )}
    />
  )
  const count = pending.length > 0 && (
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
  )
  const eye = (
    <span className={cn("relative grid shrink-0 place-items-center rounded-full", docked ? "bg-muted size-9" : "size-full")}>
      <Glyph className="size-5" weight={on ? "fill" : "regular"} aria-hidden />
      {dot}
      {count}
    </span>
  )

  const trigger = docked ? (
    <SheetTrigger
      render={
        <button
          type="button"
          aria-label={label}
          data-on={on ? "true" : "false"}
          className="text-muted-foreground hover:text-foreground hover:bg-accent focus-visible:ring-ring/50 flex items-center gap-2.5 rounded-xl border p-1.5 text-left @4xl:pr-3 outline-none transition-colors focus-visible:ring-2 @4xl:w-full"
        />
      }
    >
      {eye}
      <span className="hidden min-w-0 leading-tight @4xl:grid">
        <span className="text-foreground text-sm font-medium">Observer</span>
        <span className="truncate text-xs">{pending.length > 0 ? `${pending.length} waiting for an OK` : observerStatusLook[status].label}</span>
      </span>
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
            on
              ? "border-border bg-white text-muted-foreground hover:bg-muted-foreground"
              : "bg-background/95 text-muted-foreground hover:bg-accent hover:text-foreground backdrop-blur",
          )}
        />
      }
    >
      {eye}
    </SheetTrigger>
  )

  return (
    <Sheet open={open} onOpenChange={setOpen}>
      {slot ? createPortal(trigger, slot) : trigger}
      <SheetPopup side={isMobile ? "bottom" : "right"} className={isMobile ? "max-h-[85dvh] gap-0 rounded-t-2xl p-0" : "h-dvh w-full gap-0 p-0 sm:max-w-md"}>
        <Panel
          observer={observer.data}
          error={observer.error}
          pending={pending}
          operator={operator}
          activeProject={activeProject}
          activeConversation={activeConversation}
          onCloseDrawer={() => setOpen(false)}
        />
      </SheetPopup>
    </Sheet>
  )
}
