import { ChartLineUp, Eye, GithubLogo, ShieldWarning } from "@phosphor-icons/react"
import { useCallback, useState } from "react"

import type { ConversationPage, OverviewPage } from "@/api/types"
import { Loaded, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { GitHubBoardCard } from "@/components/github-board-card"
import { useLaneQuestions } from "@/components/needs-you"
import { RequestFrame } from "@/components/request-frame"
import { ActivityTile, CostTile, FailingRunsTile, FindingsTile, HealthTile, MapTile, ModelsTile, PartsByStep, ReleaseTile } from "@/components/overview/detail-tiles"
import { JobButtons, WorkStatus, isInterrupted } from "@/components/overview/actions/work-controls"
import { useConversation } from "@/components/overview/actions/use-conversation"
import { NextBand } from "@/components/overview/next-band"
import { PartsSummary } from "@/components/overview/parts-summary"
import { etaSeconds, readConversation } from "@/components/overview/stage"
import { PipelineTrack } from "@/components/overview/track"
import { Tile } from "@/components/ui-kit"
import { TimelineView } from "@/components/timeline-tile"
import { StepsChart } from "@/components/views/client-charts"
import { failingSpans } from "@/components/views/factory-panels"
import { useTimeline } from "@/components/views/use-view-data"
import { stepSeries } from "@/lib/client-view"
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
        <Eye aria-hidden /> Open the preview
      </Button>
    )
  }
  if (d.preview.other) return <span className="text-muted-foreground text-xs">A preview of {d.preview.other} is using the test site.</span>
  return (
    <Button variant="ghost" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/preview`, {}, "The preview is starting.")}>
      <Eye aria-hidden /> Start the preview
    </Button>
  )
}

function PreviewFailed({ id, d, pending, run }: { id: string; d: OverviewPage; pending: boolean; run: RunAction }) {
  if (!d.preview.failed || onGitHub(d.preview.url)) return null
  if (d.preview.url === "") return <p className="text-muted-foreground text-sm text-pretty break-words">{d.preview.failed}</p>
  return (
    <div role="alert" className="text-danger flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
      <span className="min-w-0 text-pretty break-words">The preview did not start: {d.preview.failed}</span>
      {d.bound && (
        <Button variant="outline" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/preview`, {}, "The preview is starting.")}>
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
  const laneQuestions = useLaneQuestions(id)
  const reading = readConversation(d, ask, new Set(laneQuestions.map((q) => q.lane ?? "")))
  const eta = reading.running ? etaSeconds(timeline.data?.spans ?? [], reading.ready, reading.total, Date.now()) : null
  const failing = timeline.data ? failingSpans(timeline.data.spans).length > 0 : false
  const series = stepSeries(timeline.data?.spans.map((s) => s.endMs) ?? [], Date.now())
  const interrupted = conv ? isInterrupted(conv) : false
  const track = conv ? (
    <>
      <JobButtons d={conv} id={id} pendingPath={pendingPath} run={run} />
      {!reading.finished && <PreviewAction id={id} d={d} pending={pending} run={run} />}
    </>
  ) : reading.finished ? undefined : (
    <PreviewAction id={id} d={d} pending={pending} run={run} />
  )

  return (
    <div className="space-y-4">
      <PipelineTrack
        reading={reading}
        detailed={detailed}
        title="Progress"
        actions={track}
        status={
          <>
            <PreviewFailed id={id} d={d} pending={pending} run={run} />
            {conv && <WorkStatus d={conv} id={id} interrupted={interrupted} pendingPath={pendingPath} run={run} />}
          </>
        }
      />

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

      <TimelineView page={timeline} working={reading.running} />

      {factory && layout !== "checks" && <MapTile id={id} detailed={detailed} onSeqAdvance={refetch} />}

      {d.warnings && d.warnings.length > 0 && (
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
      )}

      <PartsSummary d={d} detailed={detailed} spend={!detailed} />

      {factory && !detailed && (
        <>
          {failing && <FailingRunsTile timeline={timeline} />}
          {layout !== "lead" && d.openFindings.length > 0 && <FindingsTile id={id} d={d} detailed={detailed} />}
        </>
      )}

      {detailed && (
        <>
          {d.lanes.length > 0 && <PartsByStep d={d} />}
          <div className="grid gap-4 xl:grid-cols-2">
            <ReleaseTile id={id} d={d} detailed={detailed} />
            <CostTile d={d} ops={ops} />
          </div>
          {!factory && (
            <Tile id="progress" info="Work steps finished over time." title="Progress over time" icon={<ChartLineUp aria-hidden />}>
              <StepsChart points={series} />
            </Tile>
          )}
          {factory && layout !== "lead" && <FindingsTile id={id} d={d} detailed={detailed} />}
          <ActivityTile id={id} d={d} detailed={detailed} />
          {factory && (
            <div className="grid gap-4 xl:grid-cols-2">
              {ops && <HealthTile timeline={timeline} />}
              <div className={ops ? undefined : "xl:col-span-2"}>
                <FailingRunsTile timeline={timeline} />
              </div>
            </div>
          )}
          {ops && <ModelsTile id={id} d={d} detailed={detailed} />}
        </>
      )}

      {conv && (conv.confirmed || conv.githubBoard) && <GitHubBoardCard id={id} board={conv.githubBoard} canManage={conv.access.acceptor || conv.access.editor} disabled={pending || conv.busy} run={run} />}
    </div>
  )
}
