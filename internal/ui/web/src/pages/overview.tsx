import { Eye, GithubLogo, ShieldWarning } from "@phosphor-icons/react"
import { useCallback, useState } from "react"

import type { ConversationPage, OverviewPage } from "@/api/types"
import { Loaded, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { TryOnlineButton, TrySiteLine } from "@/components/project/try-online"
import { PlanSyncButton } from "@/components/plan-sync-button"
import { useLaneQuestions } from "@/components/needs-you"
import { RequestFrame } from "@/components/request-frame"
import { ActivityTile, BlockersTile, MapTile, ModelsTile, PartsTile, ReleaseTile, ToolErrorsTile } from "@/components/overview/detail-tiles"
import { JobButtons, WorkStatus, isInterrupted } from "@/components/overview/actions/work-controls"
import { useConversation } from "@/components/overview/actions/use-conversation"
import { NextBand } from "@/components/overview/next-band"
import { etaSeconds, readConversation } from "@/components/overview/stage"
import { PipelineTrack } from "@/components/overview/track"
import { Tile } from "@/components/ui-kit"
import { TimelineView } from "@/components/timeline-tile"
import { StepsChart } from "@/components/views/client-charts"
import { useTimeline } from "@/components/views/use-view-data"
import { spendForecast, stepSeries } from "@/lib/client-view"
import { useAudience } from "@/lib/audience"
import { factoryLayout } from "@/lib/persona"
import { useApp } from "@/lib/store"
import { useActions, type RunAction } from "@/lib/use-actions"
import { useRequestPage } from "@/lib/use-request"

export function OverviewTab() {
  const { id, detailed, page } = useRequestPage<OverviewPage>("overview")
  const conv = useConversation(id)
  const refetchOverview = page.refetch
  const refetchConversation = conv.refetch
  const refetch = useCallback(() => {
    refetchOverview()
    refetchConversation()
  }, [refetchOverview, refetchConversation])
  const { pending, pendingPath, run } = useActions(refetch)

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={4} />}>
        {(d) => <OverviewBody id={id} detailed={detailed} d={d} conv={conv.data} pending={pending} pendingPath={pendingPath} run={run} refetch={refetch} />}
      </Loaded>
    </RequestFrame>
  )
}

function onGitHub(url: string): boolean {
  try {
    return new URL(url).hostname === "github.com"
  } catch {
    return false
  }
}

function PreviewAction({ id, d, pending, run }: { id: string; d: OverviewPage; pending: boolean; run: RunAction }) {
  if (onGitHub(d.preview.url)) {
    return (
      <Button variant="ghost" size="sm" render={<a href={d.preview.url} target="_blank" rel="noopener noreferrer" />} nativeButton={false}>
        <GithubLogo aria-hidden /> Open on GitHub
      </Button>
    )
  }
  if (!d.bound || d.preview.url === "") return null
  if (d.preview.running) {
    return (
      <Button variant="ghost" size="sm" render={<a href={d.preview.url} target="_blank" rel="noopener noreferrer" />} nativeButton={false}>
        <Eye aria-hidden /> Open the test site
      </Button>
    )
  }
  if (d.preview.other) return <span className="text-muted-foreground text-xs">{d.preview.other} is using the test site.</span>
  return (
    <Button variant="ghost" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/preview`, {}, "The test site is starting.")}>
      <Eye aria-hidden /> Start the test site
    </Button>
  )
}

function PreviewFailed({ id, d, pending, run }: { id: string; d: OverviewPage; pending: boolean; run: RunAction }) {
  if (!d.preview.failed || onGitHub(d.preview.url)) return null
  if (d.preview.url === "") return <p className="text-muted-foreground text-sm text-pretty break-words">{d.preview.failed}</p>
  return (
    <div role="alert" className="text-danger flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
      <span className="min-w-0 text-pretty break-words">The test site did not start: {d.preview.failed}</span>
      {d.bound && (
        <Button variant="outline" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/preview`, {}, "The test site is starting.")}>
          Try again
        </Button>
      )}
    </div>
  )
}

function OverviewBody({
  id,
  detailed,
  d,
  conv,
  pending,
  pendingPath,
  run,
  refetch,
}: {
  id: string
  detailed: boolean
  d: OverviewPage
  conv: ConversationPage | null
  pending: boolean
  pendingPath: string | null
  run: RunAction
  refetch: () => void
}) {
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const testing = useApp((s) => s.home?.testing.includes(id) ?? false)
  const audience = useAudience({ operator, role: d.access.role, access: d.access, testing })
  const layout = factoryLayout(audience.persona)
  const factory = audience.view === "factory"
  const ops = factory && layout === "operator"
  const [nameDraft, setName] = useState<string | null>(null)
  const name = nameDraft ?? conv?.suggestedRepoName ?? ""

  const asking = d.state === "asking" && d.lanes.length === 0
  const ask = asking && conv ? { planReady: Boolean(conv.plain), questions: conv.questions?.length ?? 0 } : null
  const timeline = useTimeline(id)
  const laneQuestions = useLaneQuestions(id, d.waitPaused === true)
  const reading = readConversation(d, ask, new Set(laneQuestions.map((q) => q.lane ?? "")))
  const eta = reading.running ? etaSeconds(timeline.data?.spans ?? [], reading.ready, reading.total, Date.now()) : null
  const series = stepSeries(timeline.data?.spans.map((s) => s.endMs) ?? [], Date.now())
  const interrupted = conv ? isInterrupted(conv) : false
  const priced = d.costSource !== "unreported"
  const forecast = spendForecast(d.spend, d.outcomes.tasksReady, d.outcomes.tasksTotal, priced)?.expected
  const blocking = d.openFindings.some((f) => f.severity === "blocking")
  const canSync = conv !== null && (conv.confirmed || Boolean(conv.githubBoard)) && (conv.access.acceptor || conv.access.editor)
  const track = (
    <>
      {conv && <JobButtons d={conv} id={id} pendingPath={pendingPath} run={run} />}
      {canSync && <PlanSyncButton id={id} synced={(conv.githubBoard?.issues.length ?? 0) > 0} disabled={pending || conv.busy} run={run} />}
      {!reading.finished && <PreviewAction id={id} d={d} pending={pending} run={run} />}
      {!reading.finished && conv?.bound && conv.trySite && (
        <TryOnlineButton site={conv.trySite} pending={pending} onPublish={() => void run(`/api/c/${id}/try`, {}, "Publishing the test site. It takes a few minutes.")} />
      )}
    </>
  )

  const progress = (
    <PipelineTrack
      reading={reading}
      lanes={d.lanes}
      detailed={detailed}
      title="Progress"
      actions={track}
      status={
        <>
          <PreviewFailed id={id} d={d} pending={pending} run={run} />
          {conv?.bound && conv.trySite && <TrySiteLine site={conv.trySite} />}
          {conv && <WorkStatus d={conv} id={id} interrupted={interrupted} pendingPath={pendingPath} run={run} />}
        </>
      }
    />
  )
  const needs = (
    <NextBand
      id={id}
      d={d}
      detailed={detailed}
      pending={pending}
      pendingPath={pendingPath}
      run={run}
      operator={operator}
      reading={reading}
      eta={eta}
      conv={conv}
      name={name}
      setName={setName}
    />
  )
  const timelineTile = <TimelineView page={timeline} working={reading.running} cost={{ usd: d.spend.usd, forecast, unpriced: !priced }} />
  const warnings = d.warnings && d.warnings.length > 0 && (
    <Alert variant="destructive">
      <ShieldWarning aria-hidden />
      <AlertTitle>Checks or guardrail records incomplete</AlertTitle>
      <AlertDescription>
        <ul className="list-disc space-y-0.5 pl-4 text-xs">
          {d.warnings.map((w) => (
            <li key={w}>{w}</li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  )
  const blockers = factory && layout !== "lead" && blocking && <BlockersTile id={id} d={d} detailed={detailed} />
  const parts = d.lanes.length > 0 && (factory || detailed) && <PartsTile d={d} />
  const map = factory && layout !== "checks" && <MapTile id={id} detailed={detailed} refreshKey={`${d.building}:${d.state}`} onSeqAdvance={refetch} />

  if (!detailed)
    return (
      <div className="space-y-4">
        {progress}
        {needs}
        {timelineTile}
        {warnings}
        {blockers}
        {parts}
        <ReleaseTile id={id} d={d} detailed={detailed} />
        {map}
      </div>
    )

  return (
    <div className="space-y-4">
      {progress}
      {map}
      {blockers ? (
        <div className="grid items-start gap-4 @3xl/main:grid-cols-2">
          {blockers}
          {needs}
        </div>
      ) : (
        needs
      )}
      {warnings}
      {parts}
      <div className="grid gap-4 @5xl/main:grid-cols-2">
        <ReleaseTile id={id} d={d} detailed={detailed} />
        <ActivityTile id={id} d={d} detailed={detailed} />
      </div>
      {!factory && (
        <Tile id="progress" title="Steps done">
          <StepsChart points={series} />
        </Tile>
      )}
      {ops && <ToolErrorsTile id={id} detailed={detailed} timeline={timeline} />}
      {timelineTile}
      {ops && <ModelsTile id={id} d={d} detailed={detailed} />}
    </div>
  )
}
