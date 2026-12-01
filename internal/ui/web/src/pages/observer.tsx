import { Eye, EyeClosed } from "@phosphor-icons/react"
import { useState } from "react"
import { useSearchParams } from "react-router"

import { setObserver, useApprovals, useObserver } from "@/api/observer"
import type { ObserverPage } from "@/api/types"
import { ObserverHistory } from "@/components/account/observer-history"
import { ObserverScope } from "@/components/account/observer-scope"
import { CommandApprovals, RequestLink } from "@/components/command-approvals"
import { Section } from "@/components/evidence/frame"
import { ObserverStatusDot, observerKinds, observerStatusLook } from "@/components/observer-shared"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { formatAgoAt } from "@/lib/format"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"
import { ProfileWizard } from "@/pages/profile"

type Tab = "activity" | "profile"

const tabs: { id: Tab; label: string }[] = [
  { id: "activity", label: "Activity" },
  { id: "profile", label: "Observer profile" },
]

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

/** Observer's state as a dot and one word, what it is doing under it, and how much it watches. */
function Watching({ data, operator }: { data: ObserverPage; operator: boolean }) {
  const [editing, setEditing] = useState(false)
  const doing = data.current ? (
    <>
      {observerKinds[data.current.kind].label} in <RequestLink id={data.current.request} tab={observerKinds[data.current.kind].tab} />
    </>
  ) : data.on ? (
    `since ${formatAgoAt(data.since)}`
  ) : undefined
  return (
    <Tile
      id="observer-watching"
      title="Watching"
      action={
        <Button type="button" variant="outline" size="sm" aria-expanded={editing} onClick={() => setEditing((v) => !v)}>
          {editing ? "Close" : operator ? "Change what it watches" : "See what it watches"}
        </Button>
      }
    >
      <MetricRow label="Observer status" className={cn("grid-cols-3 [&>*]:border-b-0", !editing && "-mb-4 overflow-hidden rounded-b-xl border-b-0")}>
        <MetricCell
          label="Status"
          value={
            <span className="inline-flex items-center gap-2">
              <ObserverStatusDot status={data.status} />
              {observerStatusLook[data.status].label}
            </span>
          }
          hint={doing}
          tip={data.on && data.by ? `Turned on by ${data.by}` : undefined}
        />
        <MetricCell label="Projects" value={data.projects.length} tip={data.projects.length > 0 ? data.projects.join(", ") : undefined} />
        <MetricCell label="Conversations" value={data.conversations.length} />
      </MetricRow>
      {editing && <ObserverScope observer={data} operator={operator} onClose={() => setEditing(false)} />}
    </Tile>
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
        <div className="mx-auto max-w-3xl">
          <ProfileWizard mode="settings" />
        </div>
      ) : !data ? (
        observer.error ? (
          <p role="alert" className="text-danger text-sm">
            Could not load Observer: {observer.error.message}
          </p>
        ) : (
          <PageSkeleton rows={3} />
        )
      ) : (
        <div className="grid gap-4">
          {pending.length > 0 && (
            <Section title="Waiting for your OK" count={pending.length}>
              <CommandApprovals items={pending} showRequest edge />
            </Section>
          )}
          <Watching data={data} operator={operator} />
          <Tile id="observer-decisions" title="Decisions" meta={data.log.length > 0 ? data.log.length : undefined}>
            <ObserverHistory log={data.log} />
          </Tile>
        </div>
      )}
    </PageBody>
  )
}
