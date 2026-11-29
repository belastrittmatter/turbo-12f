import { Eye, EyeClosed } from "@phosphor-icons/react"
import { useState } from "react"
import { useSearchParams } from "react-router"

import { setObserver, useApprovals, useObserver } from "@/api/observer"
import type { ObserverPage } from "@/api/types"
import { ObserverHistory } from "@/components/account/observer-history"
import { ObserverScope } from "@/components/account/observer-scope"
import { CommandApprovals, RequestLink } from "@/components/command-approvals"
import { Section } from "@/components/evidence/frame"
import { ObserverProjectBadge, ObserverStatusDot, observerKinds, observerStatusLook } from "@/components/observer-shared"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { formatAgoAt, formatNumber } from "@/lib/format"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"
import { ProfileWizard } from "@/pages/profile"

type Tab = "activity" | "profile"

const tabs: { id: Tab; label: string }[] = [
  { id: "activity", label: "Activity" },
  { id: "profile", label: "Observer profile" },
]

const plural = (n: number, one: string, many: string) => `${formatNumber(n)} ${n === 1 ? one : many}`

function TabBar({ active, onSelect }: { active: Tab; onSelect: (t: Tab) => void }) {
  return (
    <div role="tablist" aria-label="Observer sections" className="mb-6 flex gap-5 border-b">
      {tabs.map((t) => (
        <button
          key={t.id}
          type="button"
          role="tab"
          aria-selected={active === t.id}
          onClick={() => onSelect(t.id)}
          className={cn(
            "focus-visible:ring-ring/50 -mb-px border-b-2 py-2.5 text-sm font-medium outline-none transition-colors focus-visible:ring-2",
            active === t.id ? "border-primary text-foreground" : "text-muted-foreground hover:text-foreground border-transparent",
          )}
        >
          {t.label}
        </button>
      ))}
    </div>
  )
}

/** The one sentence that says what Observer is doing right now. */
function Doing({ data }: { data: ObserverPage }) {
  if (data.current) {
    return (
      <>
        {observerKinds[data.current.kind].label} in <RequestLink id={data.current.request} tab={observerKinds[data.current.kind].tab} />
        <ObserverProjectBadge project={data.current.project} />
      </>
    )
  }
  if (!data.on) return <>{observerStatusLook.off.idle}</>
  const scope = [
    data.projects.length > 0 && plural(data.projects.length, "project", "projects"),
    data.conversations.length > 0 && plural(data.conversations.length, "conversation", "conversations"),
  ].filter(Boolean)
  return (
    <>
      {scope.length > 0 ? scope.join(" and ") : "Nothing chosen yet"}
      {data.by ? ` for ${data.by}` : ""}, since {formatAgoAt(data.since)}.
    </>
  )
}

function Watching({ data, operator, onOpenProfile }: { data: ObserverPage; operator: boolean; onOpenProfile: () => void }) {
  const [editing, setEditing] = useState(false)
  const shown = data.projects.slice(0, 8)
  return (
    <div className="grid gap-4">
      <div className="flex items-start gap-3">
        <ObserverStatusDot status={data.status} className="mt-1.5" />
        <div className="min-w-0 flex-1 space-y-2">
          <p className="text-sm text-pretty">
            <span className="font-medium">{observerStatusLook[data.status].label}.</span>{" "}
            <span className="text-muted-foreground">
              <Doing data={data} />
            </span>
          </p>
          {shown.length > 0 && (
            <ul aria-label="Watched projects" className="flex flex-wrap gap-1.5">
              {shown.map((p) => (
                <li key={p}>
                  <ObserverProjectBadge project={p} />
                </li>
              ))}
              {data.projects.length > shown.length && <li className="text-muted-foreground self-center text-xs">and {data.projects.length - shown.length} more</li>}
            </ul>
          )}
          <p className="text-muted-foreground text-sm">
            {data.profileReady ? "It follows your Observer profile." : "It has no Observer profile yet, so it uses safe defaults."}{" "}
            <button type="button" onClick={onOpenProfile} className="text-primary focus-visible:ring-ring/50 rounded font-medium underline underline-offset-2 outline-none focus-visible:ring-2">
              {data.profileReady ? "Edit profile" : "Set up profile"}
            </button>
          </p>
        </div>
        <Button type="button" variant="outline" size="sm" aria-expanded={editing} onClick={() => setEditing((v) => !v)}>
          {editing ? "Close" : operator ? "Change what it watches" : "See what it watches"}
        </Button>
      </div>
      {editing && <ObserverScope observer={data} operator={operator} onClose={() => setEditing(false)} />}
    </div>
  )
}

export function ObserverPageView() {
  const [params, setParams] = useSearchParams()
  const tab: Tab = params.get("tab") === "profile" ? "profile" : "activity"
  const observer = useObserver()
  const approvals = useApprovals()
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [toggling, setToggling] = useState(false)

  const selectTab = (next: Tab) => {
    const nextParams = new URLSearchParams(params)
    if (next === "activity") nextParams.delete("tab")
    else nextParams.set("tab", "profile")
    setParams(nextParams, { replace: true })
  }

  const data = observer.data
  const pending = approvals.data?.pending ?? []
  const nothingToWatch = data ? (data.availableProjects?.length ?? 0) === 0 && (data.availableConversations?.length ?? 0) === 0 : true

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
      toast.error(err instanceof Error ? err.message : "Couldn't update Observer.")
    } finally {
      setToggling(false)
    }
  }

  return (
    <PageBody>
      <PageHeader
        title="Observer"
        description="Answers routine questions for you so conversations keep moving. Commands still wait for your OK."
        actions={
          tab === "activity" && operator && data ? (
            <Button type="button" variant={data.on ? "outline" : "default"} disabled={toggling || (!data.on && nothingToWatch)} onClick={() => void toggleMaster()}>
              {data.on ? <EyeClosed aria-hidden /> : <Eye aria-hidden />}
              {data.on ? "Turn off Observer" : "Watch all projects"}
            </Button>
          ) : undefined
        }
      />
      <TabBar active={tab} onSelect={selectTab} />

      {tab === "profile" ? (
        <div className="max-w-3xl">
          <ProfileWizard mode="settings" />
        </div>
      ) : !data ? (
        observer.error ? (
          <p role="alert" className="text-danger text-sm">
            Could not load Observer: {observer.error.message}. Reload the page to try again.
          </p>
        ) : (
          <PageSkeleton rows={3} />
        )
      ) : (
        <div className="max-w-5xl space-y-10">
          {pending.length > 0 && (
            <Section title="Waiting for your OK" count={pending.length}>
              <CommandApprovals items={pending} showRequest edge />
            </Section>
          )}

          <Section title="What it watches">
            <Watching data={data} operator={operator} onOpenProfile={() => selectTab("profile")} />
          </Section>

          <Section title="Decisions so far" count={data.log.length > 0 ? data.log.length : undefined}>
            <ObserverHistory log={data.log} />
          </Section>
        </div>
      )}
    </PageBody>
  )
}
