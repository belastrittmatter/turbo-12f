import { Eye, EyeClosed } from "@phosphor-icons/react"
import { useState } from "react"

import { setObserver, useApprovals, useObserver } from "@/api/observer"
import type { ObserverPage } from "@/api/types"
import { ObserverHistory } from "@/components/account/observer-history"
import { ObserverScope } from "@/components/account/observer-scope"
import { CommandApprovals, RequestLink } from "@/components/command-approvals"
import { Section } from "@/components/evidence/frame"
import { Learned } from "@/components/observer-profile/learned"
import { YourProfile } from "@/components/observer-profile/your-profile"
import { ObserverStatusDot, observerKinds, observerStatusLook } from "@/components/observer-shared"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { formatAgoAt } from "@/lib/format"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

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
  const observer = useObserver()
  const approvals = useApprovals()
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [toggling, setToggling] = useState(false)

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
        description="Decides for you in the projects it watches, the way you would."
        actions={
          operator && data ? (
            <Button type="button" variant={data.on ? "outline" : "default"} disabled={toggling || (!data.on && nothingToWatch)} onClick={() => void toggleMaster()}>
              {data.on ? <EyeClosed aria-hidden /> : <Eye aria-hidden />}
              {data.on ? "Turn off Observer" : "Watch all projects"}
            </Button>
          ) : undefined
        }
      />
      {!data ? (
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
          <div className="grid items-start gap-4 @4xl/main:grid-cols-2">
            <YourProfile />
            <Learned />
          </div>
          <Tile id="observer-decisions" title="Decisions" meta={data.log.length > 0 ? data.log.length : undefined}>
            <ObserverHistory log={data.log} />
          </Tile>
        </div>
      )}
    </PageBody>
  )
}
