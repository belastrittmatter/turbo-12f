import { ChartLineUp, Eye, ShieldWarning } from "@phosphor-icons/react"

import type { OverviewPage } from "@/api/types"
import { Loaded, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { RequestFrame } from "@/components/request-frame"
import { ActivityTile, CostTile, FailingRunsTile, FindingsTile, HealthTile, MapTile, ModelsTile, PartsByStep, ReleaseTile } from "@/components/overview/detail-tiles"
import { NextBand } from "@/components/overview/next-band"
import { PartsSummary } from "@/components/overview/parts-summary"
import { etaSeconds, readConversation } from "@/components/overview/stage"
import { PipelineTrack } from "@/components/overview/track"
import { useAskFacts } from "@/components/overview/use-ask-facts"
import { Tile } from "@/components/ui-kit"
import { TimelineTile } from "@/components/timeline-tile"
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
  const { pending, run } = useActions(page.refetch)

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={4} />}>
        {(d) => <OverviewBody id={id} detailed={detailed} d={d} pending={pending} run={run} refetch={page.refetch} />}
      </Loaded>
    </RequestFrame>
  )
}

function PreviewAction({ id, d, pending, run }: { id: string; d: OverviewPage; pending: boolean; run: RunAction }) {
  if (!d.bound) return null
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

function OverviewBody({ id, detailed, d, pending, run, refetch }: { id: string; detailed: boolean; d: OverviewPage; pending: boolean; run: RunAction; refetch: () => void }) {
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const testing = useApp((s) => s.home?.testing.includes(id) ?? false)
  const audience = useAudience({ operator, access: d.access, inProject: d.project !== "", testing })
  const layout = factoryLayout(audience.persona)
  const factory = audience.view === "factory"
  const ops = factory && layout === "operator"

  const asking = d.state === "asking" && d.lanes.length === 0
  const ask = useAskFacts(id, asking)
  const timeline = useTimeline(id)
  const reading = readConversation(d, ask)
  const eta = reading.running ? etaSeconds(timeline.data?.spans ?? [], reading.ready, reading.total, Date.now()) : null
  const failing = timeline.data ? failingSpans(timeline.data.spans).length > 0 : false
  const series = stepSeries(timeline.data?.spans.map((s) => s.endMs) ?? [], Date.now())

  return (
    <div className="space-y-4">
      <PipelineTrack reading={reading} detailed={detailed} title="Progress" actions={reading.finished ? undefined : <PreviewAction id={id} d={d} pending={pending} run={run} />} />
      {d.preview.failed && (
        <p role="alert" className="text-danger text-sm">
          The preview did not start: {d.preview.failed}
        </p>
      )}

      <NextBand id={id} d={d} detailed={detailed} pending={pending} run={run} operator={operator} reading={reading} eta={eta} />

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
          {factory && <TimelineTile id={id} />}
          {factory && layout !== "checks" && <MapTile id={id} detailed={detailed} onSeqAdvance={refetch} />}
        </>
      )}
    </div>
  )
}
