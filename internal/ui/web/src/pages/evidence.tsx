import { useParams } from "react-router"

import type { ConversationPage, ProgressPage, QuestionsPage, TracePage } from "@/api/types"
import { useAnchor } from "@/components/evidence/anchor"
import { FactoryView } from "@/components/evidence/factory"
import { LogsDetailed, LogsSimple } from "@/components/evidence/logs"
import { PlanView } from "@/components/evidence/plan"
import { QuestionsDetailed, QuestionsSimple } from "@/components/evidence/questions"
import { BusyBanner, FailedBanner } from "@/components/banners"
import { Loaded, PageSkeleton } from "@/components/page"
import { RequestFrame } from "@/components/request-frame"
import { useDetailed } from "@/components/view-switch"
import { apiPath } from "@/lib/request-tabs"
import { usePage } from "@/lib/use-page"
import { useRequestPage } from "@/lib/use-request"

export function QuestionsTab() {
  const { id, detailed, page } = useRequestPage<QuestionsPage>("questions")
  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <div className="space-y-4">
            {d.busy && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
            <FailedBanner failed={d.failed} details={d.failedLines} />
            {detailed ? <QuestionsDetailed questions={d.questions} /> : <QuestionsSimple conversation={id} questions={d.questions} />}
          </div>
        )}
      </Loaded>
    </RequestFrame>
  )
}

export function PlanTab() {
  const { id, detailed, page } = useRequestPage<ConversationPage>("conversation")
  const progress = usePage<ProgressPage>(apiPath(id, "progress", false), 5000)
  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <Loaded page={progress} skeleton={<PageSkeleton rows={3} />}>
            {(p) => (
              <PlanView
                conversation={id}
                detailed={detailed}
                plan={{ confirmed: Boolean(d.confirmed), text: d.confirmedPlain ?? d.plain, understood: d.mustHaves?.filter((m) => m.given) ?? [], lanes: p.lanes }}
              />
            )}
          </Loaded>
        )}
      </Loaded>
    </RequestFrame>
  )
}

export function FactoryTab() {
  const { id, detailed, page } = useRequestPage<ProgressPage>("progress")
  const trace = usePage<TracePage>(apiPath(id, "trace", detailed), 5000)
  const refetchPage = page.refetch
  const refetchTrace = trace.refetch
  const active = useAnchor(page.data !== null)

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={4} />}>
        {(d) => (
          <div className="space-y-4">
            {(d.busy || d.building) && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
            <FailedBanner failed={d.failed} details={d.failedLines} />
            <FactoryView
              conversation={id}
              detailed={detailed}
              data={{ progress: d, trace: trace.data?.lanes ?? null }}
              active={active}
              onSeqAdvance={() => {
                refetchPage()
                refetchTrace()
              }}
            />
          </div>
        )}
      </Loaded>
    </RequestFrame>
  )
}

export function LogsTab() {
  const { id = "" } = useParams()
  const detailed = useDetailed()
  const page = usePage<TracePage>(apiPath(id, "trace", true), 5000)

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (detailed ? <LogsDetailed events={d.events} /> : <LogsSimple conversation={id} events={d.events} />)}
      </Loaded>
    </RequestFrame>
  )
}
