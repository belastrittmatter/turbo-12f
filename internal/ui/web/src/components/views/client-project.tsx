import { ArrowRight, ArrowSquareOut, ChartLineUp, Coins, Eye, FlagCheckered, Hammer, ListChecks, MapTrifold, Rocket, SealCheck, Target } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { ProjectPage } from "@/api/types"
import { Gauge } from "@/components/charts"
import { Button } from "@/components/optics/button"
import { Badge } from "@/components/optics/badge"
import { Meter, Tile } from "@/components/ui-kit"
import { DeliveryChart, RequirementsChart } from "@/components/views/client-charts"
import { DecisionList } from "@/components/views/decision-list"
import { Journey, projectStations, stageNotes } from "@/components/views/journey"
import { StatusHero } from "@/components/views/status-hero"
import { allDone, deliverySeries, nextMilestone, projectStatus, requestStage, spendForecast, stages } from "@/lib/client-view"
import { formatAgo, formatNumber, formatTime, formatUsd } from "@/lib/format"
import { plainTitle } from "@/lib/text"
import { projectPath } from "@/pages/project/shared"

const tips = {
  where: "Every piece of work on this project, placed on the way from first conversation to going live.",
  scope: "The planned tasks that are finished, out of every task planned so far.",
  requirements: "The requirements agreed in the plans that are already met and checked.",
  milestone: "The next group of work that is not finished yet. The date is an estimate from the pace so far.",
  spend: "What the project has cost so far, and what the planned work is likely to cost in all at the same cost per finished task.",
  decisions: "Things only you can decide. Answer here and the work carries on.",
  delivery: "Work started and work delivered over time. The gap between the lines is work still in progress.",
  quality: "How many problems were caught and fixed before anything reached you, and how many of the agreed requirements are met.",
  preview: "The test version of your project, to try before it goes live.",
  work: "Everything being worked on, with how far along each piece is.",
  delivered: "The most recent work that went live.",
}

function Figure({ big, of, hint, value, max, tone }: { big: string; of?: string; hint: string; value: number; max: number; tone: string }) {
  return (
    <div className="mt-auto space-y-3">
      <p className="text-4xl leading-none font-semibold tracking-tight tabular-nums">
        {big}
        {of && <span className="text-muted-foreground ml-1.5 text-lg font-normal">{of}</span>}
      </p>
      <Meter value={value} max={Math.max(1, max)} tone={tone} />
      <p className="text-muted-foreground text-xs text-pretty">{hint}</p>
    </div>
  )
}

export function ClientProjectView({ project, d, onChanged }: { project: string; d: ProjectPage; onChanged: () => void }) {
  const now = Date.now() / 1000
  const status = projectStatus(d)
  const counts = Array.from({ length: stages.length + 1 }, () => 0)
  for (const r of d.requests) counts[requestStage(r)]!++
  const milestone = nextMilestone(d, now)
  const forecast = spendForecast(d.spend, d.tasksReady, d.tasksTotal, d.costNotReported === 0)
  const series = deliverySeries(
    d.requests.map((r) => r.started),
    d.release.delivered.map((row) => row.at),
    now,
  )
  const open = d.requests.filter((r) => requestStage(r) < allDone)
  const staged = d.release.primaryRequest

  return (
    <div className="space-y-4">
      <StatusHero status={status} label="Where your project stands">
        {d.preview.running && (
          <Button render={<a href={d.preview.url} target="_blank" rel="noopener noreferrer" />} nativeButton={false}>
            <Eye aria-hidden /> Open the preview
          </Button>
        )}
      </StatusHero>

      {d.inbox.length > 0 && (
        <Tile id="client-decisions" info={tips.decisions} title="Waiting for your decision" icon={<SealCheck aria-hidden />} className="border-amber-500/40">
          <DecisionList items={d.inbox} onAnswered={onChanged} />
        </Tile>
      )}

      <Tile id="client-where" info={tips.where} title="Where the work is" icon={<MapTrifold aria-hidden />}>
        <Journey label="Stages from first conversation to going live" stations={projectStations(counts)} notes={stageNotes(counts)} />
      </Tile>

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Tile id="client-scope" info={tips.scope} title="Planned work finished" icon={<ListChecks aria-hidden />}>
          <Figure big={formatNumber(d.tasksReady)} of={`of ${formatNumber(d.tasksTotal)} tasks`} hint={d.tasksTotal === 0 ? "No tasks are planned yet." : `${Math.round((d.tasksReady / d.tasksTotal) * 100)}% of the plan is done.`} value={d.tasksReady} max={d.tasksTotal} tone="bg-emerald-500" />
        </Tile>
        <Tile id="client-requirements" info={tips.requirements} title="Requirements met" icon={<Target aria-hidden />}>
          <Figure big={formatNumber(d.criteriaMet)} of={`of ${formatNumber(d.criteriaTotal)}`} hint={d.criteriaTotal === 0 ? "Requirements appear once a plan is confirmed." : "Each one is checked before it counts."} value={d.criteriaMet} max={d.criteriaTotal} tone="bg-blue-500" />
        </Tile>
        <Tile id="client-milestone" info={tips.milestone} title="Next milestone" icon={<FlagCheckered aria-hidden />}>
          {milestone ? (
            <Figure
              big={milestone.name}
              hint={`${milestone.done} of ${milestone.total} tasks done${milestone.etaDays !== null ? `. About ${milestone.etaDays} ${milestone.etaDays === 1 ? "day" : "days"} to go at the current pace.` : "."}`}
              value={milestone.done}
              max={milestone.total}
              tone="bg-violet-500"
            />
          ) : (
            <p className="text-muted-foreground mt-auto text-sm text-pretty">{d.milestones.length > 0 ? "Every planned milestone is finished." : "No milestones are planned yet."}</p>
          )}
        </Tile>
        <Tile id="client-spend" info={tips.spend} title="Spend" icon={<Coins aria-hidden />}>
          {forecast ? (
            <Figure big={formatUsd(forecast.spent)} of={`of about ${formatUsd(forecast.expected)}`} hint={`Each finished task has cost about ${formatUsd(forecast.perTask)}. The total is an estimate from that.`} value={forecast.spent} max={forecast.expected} tone="bg-amber-500" />
          ) : d.spend.usd <= 0 && d.costNotReported > 0 ? (
            <Figure big="Not reported" hint="The tools that did this work do not report what it cost." value={0} max={1} tone="bg-amber-500" />
          ) : (
            <Figure
              big={formatUsd(d.spend.usd)}
              hint={
                d.costNotReported > 0
                  ? `Spent so far, not counting ${d.costNotReported} ${d.costNotReported === 1 ? "piece of work" : "pieces of work"} whose cost was not reported.`
                  : "Spent so far. A forecast appears once the first task is finished."
              }
              value={0}
              max={1}
              tone="bg-amber-500"
            />
          )}
        </Tile>
      </div>

      <div className="grid gap-4 lg:grid-cols-5">
        <Tile id="client-delivery" info={tips.delivery} title="Delivery over time" icon={<ChartLineUp aria-hidden />} className="lg:col-span-3">
          <DeliveryChart points={series} />
        </Tile>
        <Tile id="client-quality" info={tips.quality} title="Quality" icon={<SealCheck aria-hidden />} className="lg:col-span-2">
          <Gauge value={d.catchRate} label="problems caught early" />
          <p className="text-muted-foreground text-center text-xs tabular-nums">
            {formatNumber(d.found)} found before release, {formatNumber(d.escaped)} got through
          </p>
          <RequirementsChart requests={d.requests} />
        </Tile>
      </div>

      <div className="grid gap-4 lg:grid-cols-5">
        <Tile id="client-work" info={tips.work} title="What we are working on" icon={<Hammer aria-hidden />} className="lg:col-span-3">
          {open.length === 0 ? (
            <p className="text-muted-foreground text-sm">{d.requests.length === 0 ? "Nothing has started yet." : "Nothing is in progress right now."}</p>
          ) : (
            <ul className="divide-y">
              {open.map((r) => (
                <li key={r.id} className="relative flex flex-col gap-1.5 py-3 first:pt-0 last:pb-0">
                  <div className="flex items-center justify-between gap-3">
                    <Link to={`/c/${r.id}`} className="line-clamp-1 text-sm font-medium outline-none after:absolute after:inset-0 hover:underline focus-visible:underline">
                      {plainTitle(r.title)}
                    </Link>
                    <Badge variant="secondary">{stages[requestStage(r)]?.label}</Badge>
                  </div>
                  <Meter value={r.lanesDone} max={Math.max(1, r.lanes)} tone="bg-emerald-500" />
                  <p className="text-muted-foreground line-clamp-1 text-xs">{r.now || `${r.lanesDone} of ${r.lanes} parts finished`} · updated {formatAgo(r.updated)}</p>
                </li>
              ))}
            </ul>
          )}
        </Tile>

        <div className="space-y-4 lg:col-span-2">
          <Tile id="client-preview" info={tips.preview} title="Try it" icon={<Eye aria-hidden />}>
            {d.preview.running ? (
              <div className="space-y-2">
                <p className="text-sm">The latest version is ready to look at.</p>
                <Button variant="outline" size="sm" render={<a href={d.preview.url} target="_blank" rel="noopener noreferrer" />} nativeButton={false}>
                  <ArrowSquareOut aria-hidden /> Open the preview
                </Button>
              </div>
            ) : staged ? (
              <div className="space-y-2">
                <p className="text-sm text-pretty">{d.preview.failed ? "The preview did not start. Open the work to try again." : "A new version is ready. Open it to start the preview."}</p>
                <Button variant="outline" size="sm" render={<Link to={`/c/${staged}`} />} nativeButton={false}>
                  Open the work <ArrowRight aria-hidden />
                </Button>
              </div>
            ) : (
              <p className="text-muted-foreground text-sm">There is nothing to try yet.</p>
            )}
          </Tile>

          <Tile
            id="client-delivered"
            info={tips.delivered}
            title="Gone live"
            icon={<Rocket aria-hidden />}
            action={
              <Button render={<Link to={projectPath(project, "deployments")} />} nativeButton={false} variant="ghost" size="xs">
                All releases <ArrowRight aria-hidden />
              </Button>
            }
          >
            {d.release.delivered.length === 0 ? (
              <p className="text-muted-foreground text-sm">Nothing has gone live yet.</p>
            ) : (
              <ul className="divide-y">
                {d.release.delivered.slice(0, 4).map((row) => (
                  <li key={`${row.request}-${row.at}`} className="py-2 first:pt-0 last:pb-0">
                    <Link to={`/c/${row.request}/signoff`} className="line-clamp-1 text-sm font-medium hover:underline">
                      {plainTitle(row.title)}
                    </Link>
                    <p className="text-muted-foreground text-xs">{row.at > 0 ? formatTime(row.at) : "Date unknown"}</p>
                  </li>
                ))}
              </ul>
            )}
          </Tile>
        </div>
      </div>
    </div>
  )
}
