import { Eye, EyeClosed, Folder, Sparkle, TerminalWindow } from "@phosphor-icons/react"
import { useMemo, useState } from "react"
import { useSearchParams } from "react-router"

import { setObserver, useApprovals, useObserver } from "@/api/observer"
import { toast } from "@/components/optics/sonner"
import type { ObserverKind, ObserverPage } from "@/api/types"
import { CommandApprovals, RequestLink } from "@/components/command-approvals"
import {
  ObserverEntryCard,
  ObserverProjectBadge,
  ObserverStatusDot,
  observerKinds,
  observerStatusLook,
} from "@/components/observer-shared"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { Chips, SearchInput } from "@/components/ui-kit"
import { formatAgoAt, formatNumber, matches } from "@/lib/format"
import { useApp } from "@/lib/store"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"
import { ProfileWizard } from "@/pages/profile"

type ConvFilter = "active" | "all" | "done"
type KindFilter = "all" | "chat" | "build" | "command" | "release"

function matchesKindFilter(kind: ObserverKind, filter: KindFilter): boolean {
  if (filter === "all") return true
  if (filter === "chat") return kind === "answer" || kind === "confirm"
  if (filter === "build") return kind === "build" || kind === "approve-part" || kind === "stuck"
  if (filter === "command") return kind === "command"
  return kind === "signoff" || kind === "hold" || kind === "release"
}

function ScopeEditor({ observer, operator }: { observer: ObserverPage; operator: boolean }) {
  const [draftProjects, setDraftProjects] = useState<string[] | null>(null)
  const [draftConvs, setDraftConvs] = useState<string[] | null>(null)
  const [convFilter, setConvFilter] = useState<ConvFilter>("active")
  const [convQuery, setConvQuery] = useState("")
  const [saving, setSaving] = useState(false)

  const selectedProjects = draftProjects ?? observer.projects ?? []
  const selectedConvs = draftConvs ?? observer.conversations ?? []
  const availableProjects = observer.availableProjects ?? []
  const rawAvailableConvs = observer.availableConversations

  const toggleItem = (list: string[], id: string) => (list.includes(id) ? list.filter((x) => x !== id) : [...list, id])

  const filteredConvs = useMemo(() => {
    const availableConvs = rawAvailableConvs ?? []
    return availableConvs.filter((c) => {
      if (convFilter === "active" && c.done) return false
      if (convFilter === "done" && !c.done) return false
      return matches(convQuery, plainTitle(c.title), c.id, c.project ?? "", c.state)
    })
  }, [rawAvailableConvs, convFilter, convQuery])

  const hasDraft = draftProjects !== null || draftConvs !== null
  const totalSelected = selectedProjects.length + selectedConvs.length

  const apply = async () => {
    if (!operator) return
    setSaving(true)
    try {
      if (totalSelected === 0) {
        await setObserver(false)
        toast.success("Observer turned off.")
      } else {
        await setObserver(true, { projects: selectedProjects, conversations: selectedConvs })
        toast.success("Observer scope updated.")
      }
      setDraftProjects(null)
      setDraftConvs(null)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Couldn't update observer scope.")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Card className="gap-0 overflow-hidden py-0">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b px-5 py-3.5">
        <div>
          <h2 className="text-sm font-semibold">Observed scope</h2>
          <p className="text-muted-foreground text-xs">
            Choose which projects and conversations Observer monitors automatically.
          </p>
        </div>
        {operator && availableProjects.length > 0 && (
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="xs"
              disabled={saving}
              onClick={() => {
                setDraftProjects([...availableProjects])
                if (draftConvs === null) setDraftConvs([...(observer.conversations ?? [])])
              }}
            >
              Watch all projects
            </Button>
            {totalSelected > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="xs"
                disabled={saving}
                onClick={() => {
                  setDraftProjects([])
                  setDraftConvs([])
                }}
              >
                Clear
              </Button>
            )}
          </div>
        )}
      </div>

      <div className="grid divide-y lg:grid-cols-2 lg:divide-x lg:divide-y-0">
        <div className="grid content-start gap-3 p-5">
          <div className="flex items-center justify-between">
            <h3 className="text-muted-foreground text-xs font-medium tracking-wider uppercase">
              Projects ({selectedProjects.length}/{availableProjects.length})
            </h3>
          </div>
          {availableProjects.length === 0 ? (
            <p className="text-muted-foreground text-sm">No active projects available yet.</p>
          ) : (
            <ul className="grid max-h-72 gap-1.5 overflow-y-auto">
              {availableProjects.map((p) => {
                const checked = selectedProjects.includes(p)
                return (
                  <li key={p}>
                    <label
                      className={cn(
                        "flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm transition-colors",
                        operator ? "cursor-pointer hover:bg-muted/50" : "opacity-85",
                        checked && "border-foreground/40 bg-secondary/60",
                      )}
                    >
                      <span className="flex min-w-0 items-center gap-2.5">
                        <input
                          type="checkbox"
                          checked={checked}
                          disabled={!operator || saving}
                          onChange={() => {
                            setDraftProjects(toggleItem(selectedProjects, p))
                            if (draftConvs === null) setDraftConvs(selectedConvs)
                          }}
                          className="accent-primary size-4 shrink-0 rounded"
                        />
                        <Folder className="text-muted-foreground size-4 shrink-0" aria-hidden />
                        <span className="truncate font-mono text-xs font-medium">{p}</span>
                      </span>
                      {observer.on && observer.projects.includes(p) && (
                        <Badge variant="secondary" className="text-[0.625rem]">
                          Active
                        </Badge>
                      )}
                    </label>
                  </li>
                )
              })}
            </ul>
          )}
        </div>

        <div className="grid content-start gap-3 p-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-muted-foreground text-xs font-medium tracking-wider uppercase">
              Conversations ({selectedConvs.length})
            </h3>
            <Chips
              label="Conversation status"
              value={convFilter}
              onChange={(v) => setConvFilter(v as ConvFilter)}
              options={[
                { value: "active", label: "Active" },
                { value: "all", label: "All" },
                { value: "done", label: "Completed" },
              ]}
            />
          </div>
          {(rawAvailableConvs ?? []).length > 0 && (
            <SearchInput
              value={convQuery}
              onChange={setConvQuery}
              label="Filter conversations"
              placeholder="Filter conversations…"
            />
          )}
          {filteredConvs.length === 0 ? (
            <p className="text-muted-foreground py-4 text-center text-xs">No matching conversations.</p>
          ) : (
            <ul className="grid max-h-60 gap-1.5 overflow-y-auto">
              {filteredConvs.map((c) => {
                const checked = selectedConvs.includes(c.id)
                return (
                  <li key={c.id}>
                    <label
                      className={cn(
                        "flex items-start justify-between gap-2 rounded-lg border px-3 py-2 text-xs transition-colors",
                        operator ? "cursor-pointer hover:bg-muted/50" : "opacity-85",
                        checked && "border-foreground/40 bg-secondary/60",
                      )}
                    >
                      <span className="flex min-w-0 items-start gap-2.5">
                        <input
                          type="checkbox"
                          checked={checked}
                          disabled={!operator || saving}
                          onChange={() => {
                            setDraftConvs(toggleItem(selectedConvs, c.id))
                            if (draftProjects === null) setDraftProjects(selectedProjects)
                          }}
                          className="accent-primary mt-0.5 size-4 shrink-0 rounded"
                        />
                        <span className="grid min-w-0 gap-0.5">
                          <span className="truncate font-medium">{plainTitle(c.title)}</span>
                          <span className="text-muted-foreground flex flex-wrap items-center gap-1.5 font-mono text-[0.6875rem]">
                            <span>{c.id}</span>
                            {c.project && <span>· {c.project}</span>}
                            {c.state && <span>· {c.state}</span>}
                          </span>
                        </span>
                      </span>
                    </label>
                  </li>
                )
              })}
            </ul>
          )}
        </div>
      </div>

      {operator && (
        <div className="bg-muted/20 flex flex-wrap items-center justify-between gap-3 border-t px-5 py-3">
          <p className="text-muted-foreground text-xs tabular-nums">
            {totalSelected === 0
              ? "No targets selected"
              : `${selectedProjects.length} project${selectedProjects.length === 1 ? "" : "s"}, ${selectedConvs.length} conversation${selectedConvs.length === 1 ? "" : "s"} selected`}
          </p>
          <div className="flex items-center gap-2">
            {hasDraft && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                disabled={saving}
                onClick={() => {
                  setDraftProjects(null)
                  setDraftConvs(null)
                }}
              >
                Reset
              </Button>
            )}
            <Button
              type="button"
              size="sm"
              disabled={saving || (!hasDraft && (observer.on ? totalSelected > 0 : totalSelected === 0))}
              onClick={() => void apply()}
            >
              {totalSelected === 0 ? "Turn off Observer" : observer.on ? "Apply scope" : "Start observing"}
            </Button>
          </div>
        </div>
      )}
    </Card>
  )
}

export function ObserverPageView() {
  const [params, setParams] = useSearchParams()
  const activeTab: "console" | "profile" = params.get("tab") === "profile" ? "profile" : "console"
  const observer = useObserver()
  const approvals = useApprovals()
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [timelineQuery, setTimelineQuery] = useState("")
  const [kindFilter, setKindFilter] = useState<KindFilter>("all")
  const [projectFilter, setProjectFilter] = useState<string>("all")
  const [toggling, setToggling] = useState(false)

  const selectTab = (next: "console" | "profile") => {
    const nextParams = new URLSearchParams(params)
    if (next === "console") nextParams.delete("tab")
    else nextParams.set("tab", "profile")
    setParams(nextParams, { replace: true })
  }

  const data = observer.data
  const pending = approvals.data?.pending ?? []

  const logProjects = useMemo(() => {
    const set = new Set<string>()
    for (const e of data?.log ?? []) {
      if (e.project) set.add(e.project)
    }
    return [...set].sort()
  }, [data?.log])

  const filteredLog = useMemo(() => {
    const entries = data?.log ?? []
    return entries.filter((e) => {
      if (!matchesKindFilter(e.kind, kindFilter)) return false
      if (projectFilter !== "all" && e.project !== projectFilter) return false
      return matches(timelineQuery, e.request, e.project ?? "", e.chosen, e.text, e.reason, observerKinds[e.kind].label)
    })
  }, [data?.log, kindFilter, projectFilter, timelineQuery])

  const toggleMaster = async () => {
    if (!data || !operator) return
    setToggling(true)
    try {
      if (data.on) {
        await setObserver(false)
        toast.success("Observer turned off.")
      } else {
        const projects = data.availableProjects ?? []
        const convs = (data.availableConversations ?? []).filter((c) => !c.done).slice(0, 5).map((c) => c.id)
        if (projects.length === 0 && convs.length === 0) return
        await setObserver(true, projects.length > 0 ? { projects } : { conversations: convs })
        toast.success("Observer is watching.")
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Couldn't update observer.")
    } finally {
      setToggling(false)
    }
  }

  return (
    <PageBody>
      <PageHeader
        title="Observer"
        description="Monitor live decisions, configure watched projects and conversations, approve pending commands, and shape Observer's persona."
        actions={
          activeTab === "console" && operator && data ? (
            <Button
              type="button"
              size="sm"
              variant={data.on ? "outline" : "default"}
              disabled={toggling || (!data.on && (data.availableProjects?.length ?? 0) === 0 && (data.availableConversations?.length ?? 0) === 0)}
              onClick={() => void toggleMaster()}
            >
              {data.on ? <EyeClosed aria-hidden /> : <Eye aria-hidden />}
              {data.on ? "Turn off" : "Watch all projects"}
            </Button>
          ) : undefined
        }
      />

      <div role="tablist" aria-label="Observer sections" className="mb-6 flex flex-wrap gap-2 border-b pb-3">
        {[
          { id: "console" as const, label: "Console", icon: Eye },
          { id: "profile" as const, label: "Observer profile", icon: Sparkle },
        ].map((item) => {
          const Glyph = item.icon
          const active = activeTab === item.id
          return (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => selectTab(item.id)}
              className={cn(
                "focus-visible:ring-ring/50 inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-sm font-medium transition-colors outline-none focus-visible:ring-2",
                active ? "bg-foreground text-background border-foreground" : "text-muted-foreground hover:bg-accent hover:text-foreground",
              )}
            >
              <Glyph className="size-4" aria-hidden />
              {item.label}
            </button>
          )
        })}
      </div>

      {activeTab === "profile" ? (
        <div className="max-w-3xl">
          <ProfileWizard mode="settings" />
        </div>
      ) : !data ? (
        observer.error ? (
          <Card className="p-5">
            <p className="text-danger text-sm">Could not load Observer: {observer.error.message}</p>
          </Card>
        ) : (
          <PageSkeleton rows={3} />
        )
      ) : (
        <div className="space-y-6">
          <div className="grid gap-4 md:grid-cols-3">
            <Card className="gap-2 p-4">
              <div className="text-muted-foreground flex items-center justify-between text-xs font-medium">
                <span>Status</span>
                <ObserverStatusDot status={data.status} />
              </div>
              <p className="text-lg font-semibold">{observerStatusLook[data.status].label}</p>
              <p className="text-muted-foreground text-xs text-pretty">
                {data.current ? (
                  <>
                    {observerKinds[data.current.kind].label} in{" "}
                    <RequestLink id={data.current.request} tab={observerKinds[data.current.kind].tab} />{" "}
                    <ObserverProjectBadge project={data.current.project} />
                  </>
                ) : data.on && data.by ? (
                  `Acts for ${data.by} · started ${formatAgoAt(data.since)}`
                ) : (
                  observerStatusLook[data.status].idle
                )}
              </p>
            </Card>

            <Card className="gap-2 p-4">
              <div className="text-muted-foreground flex items-center justify-between text-xs font-medium">
                <span>Watched scope</span>
                <Folder className="size-4" aria-hidden />
              </div>
              <p className="text-lg font-semibold tabular-nums">
                {formatNumber(data.projects.length)} {data.projects.length === 1 ? "project" : "projects"} ·{" "}
                {formatNumber(data.conversations.length)} {data.conversations.length === 1 ? "chat" : "chats"}
              </p>
              <p className="text-muted-foreground text-xs">
                {data.on ? "Active across selected targets below." : "Select targets below to enable Observer."}
              </p>
            </Card>

            <Card className="gap-2 p-4">
              <div className="text-muted-foreground flex items-center justify-between text-xs font-medium">
                <span>Profile & approvals</span>
                <TerminalWindow className="size-4" aria-hidden />
              </div>
              <p className="text-lg font-semibold tabular-nums">
                {pending.length > 0 ? `${formatNumber(pending.length)} pending` : "No commands waiting"}
              </p>
              <p className="text-muted-foreground text-xs">
                {data.profileReady ? (
                  <>
                    Observer profile active ·{" "}
                    <button type="button" onClick={() => selectTab("profile")} className="text-foreground underline underline-offset-2">
                      Edit preferences
                    </button>
                  </>
                ) : (
                  <>
                    Profile not configured ·{" "}
                    <button type="button" onClick={() => selectTab("profile")} className="text-primary font-medium underline underline-offset-2">
                      Set up profile
                    </button>
                  </>
                )}
              </p>
            </Card>
          </div>

          {pending.length > 0 && (
            <Card className="gap-3 border-warning/40 p-5">
              <div className="flex items-center justify-between gap-2">
                <h2 className="flex items-center gap-2 text-sm font-semibold">
                  Commands waiting for an OK
                  <Badge variant="secondary" className="tabular-nums">
                    {pending.length}
                  </Badge>
                </h2>
              </div>
              <CommandApprovals items={pending} showRequest />
            </Card>
          )}

          <ScopeEditor observer={data} operator={operator} />

          <Card className="gap-4 p-5">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div>
                <h2 className="text-sm font-semibold">Decision timeline</h2>
                <p className="text-muted-foreground text-xs">
                  Every choice Observer made, with its reasoning and weighed options.
                </p>
              </div>
              <span className="text-muted-foreground text-xs tabular-nums">
                {formatNumber(filteredLog.length)} of {formatNumber(data.log.length)}
              </span>
            </div>

            {data.log.length > 0 && (
              <div className="flex flex-wrap items-center gap-2">
                <SearchInput
                  value={timelineQuery}
                  onChange={setTimelineQuery}
                  label="Search decisions"
                  placeholder="Search decisions, reasons, conversations…"
                  className="w-full sm:w-72"
                />
                <Chips
                  label="Decision type"
                  value={kindFilter}
                  onChange={(v) => setKindFilter(v as KindFilter)}
                  options={[
                    { value: "all", label: "All" },
                    { value: "chat", label: "Chat & Plans" },
                    { value: "build", label: "Build" },
                    { value: "command", label: "Commands" },
                    { value: "release", label: "Release" },
                  ]}
                />
                {logProjects.length > 1 && (
                  <Chips
                    label="Project"
                    value={projectFilter}
                    onChange={setProjectFilter}
                    options={[{ value: "all", label: "All projects" }, ...logProjects.map((p) => ({ value: p, label: p }))]}
                  />
                )}
              </div>
            )}

            {filteredLog.length === 0 ? (
              <Empty className="border py-8">
                <EmptyHeader>
                  <EmptyMedia variant="icon">
                    <Eye />
                  </EmptyMedia>
                  <EmptyTitle>{data.log.length === 0 ? "No decisions yet" : "No matching decisions"}</EmptyTitle>
                  <EmptyDescription>
                    {data.log.length === 0
                      ? "Once Observer is watching and acts on a conversation, each decision appears here."
                      : "Try clearing a filter or search term."}
                  </EmptyDescription>
                </EmptyHeader>
              </Empty>
            ) : (
              <ul className="grid gap-4 divide-y [&>li]:pt-4 [&>li:first-child]:pt-0">
                {filteredLog.map((e, i) => (
                  <ObserverEntryCard key={`${e.at}-${e.kind}-${e.item}-${i}`} entry={e} />
                ))}
              </ul>
            )}
          </Card>
        </div>
      )}
    </PageBody>
  )
}
