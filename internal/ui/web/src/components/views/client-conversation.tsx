import { ArrowRight, ChartLineUp, Coins, Eye, Hammer, ListChecks, MapTrifold, SealCheck, Target } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { OverviewPage } from "@/api/types"
import { Gauge } from "@/components/charts"
import { NeedsYou } from "@/components/needs-you"
import { Button } from "@/components/optics/button"
import { PartRow } from "@/components/part-row"
import { Meter, Tile } from "@/components/ui-kit"
import { StepsChart } from "@/components/views/client-charts"
import { Journey, conversationStations } from "@/components/views/journey"
import { StatusHero } from "@/components/views/status-hero"
import { useTimeline } from "@/components/views/use-view-data"
import { allDone, conversationStage, conversationStatus, spendForecast, stages, stepSeries } from "@/lib/client-view"
import { formatCost } from "@/lib/cost"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import { conversationPath } from "@/lib/request-tabs"
import type { RunAction } from "@/lib/use-actions"

const tips = {
  where: "Where this piece of work is on the way from first conversation to going live.",
  scope: "The planned tasks that are finished.",
  requirements: "The requirements agreed in the plan that are already met and checked.",
  next: "What happens next, and who it waits for.",
  spend: "What this work has cost so far, and what the plan is likely to cost in all at the same cost per finished task.",
  progress: "Work steps finished over time.",
  quality: "How many problems were caught and fixed before anything reached you.",
  parts: "The parts of the plan and where each one stands.",
}

export function ClientConversationView({ id, d, detailed, pending, run }: { id: string; d: OverviewPage; detailed: boolean; pending: boolean; run: RunAction }) {
  const working = d.busy || d.building
  const stage = conversationStage(d)
  const status = conversationStatus(d)
  const next = stages[Math.min(stage + 1, stages.length - 1)]!
  const forecast = spendForecast(d.spend, d.outcomes.tasksReady, d.outcomes.tasksTotal, d.costSource !== "unreported")
  const timeline = useTimeline(id)
  const series = stepSeries(timeline.data?.spans.map((s) => s.endMs) ?? [], Date.now())

  return (
    <div className="space-y-4">
      <StatusHero status={status} label="Where this work stands">
        {d.access.run && d.bound && !working && stage <= 3 && (
          <Button disabled={pending} onClick={() => void run(`/api/c/${id}/build`, {}, "The build has started.")}>
            <Hammer aria-hidden /> Build it
          </Button>
        )}
        {d.bound &&
          (d.preview.running ? (
            <Button variant="outline" render={<a href={d.preview.url} target="_blank" rel="noopener noreferrer" />} nativeButton={false}>
              <Eye aria-hidden /> Open the preview
            </Button>
          ) : d.preview.other ? (
            <span className="text-muted-foreground text-sm">A preview of {d.preview.other} is using the test site.</span>
          ) : (
            <Button variant="outline" disabled={pending} onClick={() => void run(`/api/c/${id}/preview`, {}, "The preview is starting.")}>
              <Eye aria-hidden /> Start the preview
            </Button>
          ))}
      </StatusHero>
      {d.preview.failed && <p className="text-danger text-sm">The preview did not start: {d.preview.failed}</p>}

      <NeedsYou id={id} lanes={d.lanes} access={d.access} working={working} pending={pending} run={run} />

      <Tile id="client-conv-where" info={tips.where} title="Where this work is" icon={<MapTrifold aria-hidden />}>
        <Journey label="Stages from first conversation to going live" stations={conversationStations(stage)} />
      </Tile>

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Tile id="client-conv-scope" info={tips.scope} title="Planned work finished" icon={<ListChecks aria-hidden />}>
          <div className="mt-auto space-y-3">
            <p className="text-4xl leading-none font-semibold tracking-tight tabular-nums">
              {formatNumber(d.outcomes.tasksReady)}
              <span className="text-muted-foreground ml-1.5 text-lg font-normal">of {formatNumber(d.outcomes.tasksTotal)} tasks</span>
            </p>
            <Meter value={d.outcomes.tasksReady} max={Math.max(1, d.outcomes.tasksTotal)} tone="bg-success" />
          </div>
        </Tile>
        <Tile id="client-conv-requirements" info={tips.requirements} title="Requirements met" icon={<Target aria-hidden />}>
          <div className="mt-auto space-y-3">
            <p className="text-4xl leading-none font-semibold tracking-tight tabular-nums">
              {formatNumber(d.outcomes.criteriaMet)}
              <span className="text-muted-foreground ml-1.5 text-lg font-normal">of {formatNumber(d.outcomes.criteriaTotal)}</span>
            </p>
            <Meter value={d.outcomes.criteriaMet} max={Math.max(1, d.outcomes.criteriaTotal)} tone="bg-info" />
          </div>
        </Tile>
        <Tile id="client-conv-next" info={tips.next} title="Next up" icon={<ArrowRight aria-hidden />}>
          <div className="mt-auto space-y-1">
            <p className="text-3xl leading-none font-semibold tracking-tight">{stage === allDone ? "Nothing" : next.label}</p>
            <p className="text-muted-foreground text-sm text-pretty">{stage === allDone ? "This work is live." : next.hint}</p>
          </div>
        </Tile>
        <Tile id="client-conv-spend" info={tips.spend} title="Spend" icon={<Coins aria-hidden />}>
          <div className="mt-auto space-y-3">
            <p className="text-4xl leading-none font-semibold tracking-tight tabular-nums">
              {formatCost(d.spend.usd, d.costSource)}
              {forecast && <span className="text-muted-foreground ml-1.5 text-lg font-normal">of about {formatUsd(forecast.expected)}</span>}
            </p>
            {forecast && <Meter value={forecast.spent} max={forecast.expected} tone="bg-warning" />}
            <p className="text-muted-foreground text-xs">
              {d.costSource === "unreported" ? "The tools that did this work do not report what it cost. " : ""}
              {formatDuration(d.spend.seconds)} of work so far.
            </p>
          </div>
        </Tile>
      </div>

      <div className="grid gap-4 lg:grid-cols-5">
        <Tile id="client-conv-progress" info={tips.progress} title="Progress over time" icon={<ChartLineUp aria-hidden />} className="lg:col-span-3">
          <StepsChart points={series} />
        </Tile>
        <Tile id="client-conv-quality" info={tips.quality} title="Quality" icon={<SealCheck aria-hidden />} className="lg:col-span-2">
          <Gauge value={d.quality.catchRate} label="problems caught early" />
          <p className="text-muted-foreground text-center text-xs tabular-nums">
            {formatNumber(d.quality.found)} found before release, {formatNumber(d.quality.escaped)} got through
          </p>
        </Tile>
      </div>

      {d.lanes.length > 0 && (
        <Tile id="client-conv-parts" info={tips.parts} title="Part by part" icon={<ListChecks aria-hidden />}>
          <ul className="grid gap-2 [grid-template-columns:repeat(auto-fill,minmax(20rem,1fr))]">
            {d.lanes.map((l) => (
              <PartRow key={l.lane} title={l.title} lane={l.lane} state={l.state} reason={l.reason} />
            ))}
          </ul>
        </Tile>
      )}

      <p className="text-muted-foreground text-sm">
        <Link to={conversationPath(id, "signoff", detailed)} className="hover:text-foreground underline underline-offset-2">
          Open the sign-off page
        </Link>{" "}
        to read the full report.
      </p>
    </div>
  )
}
