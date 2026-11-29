import { ChartLineUp, SealCheck } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { ProjectPage } from "@/api/types"
import { Gauge } from "@/components/charts"
import { Outcome } from "@/components/project/outcome"
import { Meter, Tile } from "@/components/ui-kit"
import { DeliveryChart, RequirementsChart } from "@/components/views/client-charts"
import { deliverySeries, nextMilestone, spendForecast } from "@/lib/client-view"
import { formatNumber, formatUsd } from "@/lib/format"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { cn } from "@/lib/utils"

function Figure({ label, big, of, hint, value, max, tone }: { label: string; big: string; of?: string; hint: string; value?: number; max?: number; tone?: string }) {
  return (
    <div className="flex min-w-0 flex-col gap-1.5 px-5 first:pl-0 max-lg:odd:pl-0">
      <p className="text-muted-foreground text-sm">{label}</p>
      <p className="text-2xl leading-tight font-semibold tabular-nums text-balance">
        {big}
        {of && <span className="text-muted-foreground ml-1.5 text-sm font-normal">{of}</span>}
      </p>
      {value !== undefined && max !== undefined && <Meter value={value} max={Math.max(1, max)} tone={tone} className="h-1.5" />}
      <p className="text-muted-foreground text-xs text-pretty">{hint}</p>
    </div>
  )
}

/** The project in four numbers: planned work, requirements, the next milestone and spend. */
export function ProjectFigures({ d, milestone: withMilestone }: { d: ProjectPage; milestone: boolean }) {
  const milestone = nextMilestone(d, Date.now() / 1000)
  const forecast = spendForecast(d.spend, d.tasksReady, d.tasksTotal, d.costNotReported === 0)
  return (
    <section aria-labelledby="project-figures" className="space-y-3">
      <h2 id="project-figures" className="text-lg font-semibold">
        How far along
      </h2>
      <div className={cn("grid grid-cols-2 gap-y-6 lg:divide-x", withMilestone ? "lg:grid-cols-4" : "lg:grid-cols-3")}>
        <Figure
          label="Planned work finished"
          big={formatNumber(d.tasksReady)}
          of={`of ${formatNumber(d.tasksTotal)} tasks`}
          hint={d.tasksTotal === 0 ? "No tasks are planned yet." : `${Math.round((d.tasksReady / d.tasksTotal) * 100)}% of the plan is done.`}
          value={d.tasksReady}
          max={d.tasksTotal}
          tone="bg-success"
        />
        <Figure
          label="Requirements met"
          big={formatNumber(d.criteriaMet)}
          of={`of ${formatNumber(d.criteriaTotal)}`}
          hint={d.criteriaTotal === 0 ? "Requirements appear once a plan is confirmed." : "Each one is checked before it counts."}
          value={d.criteriaMet}
          max={d.criteriaTotal}
          tone="bg-info"
        />
        {withMilestone && (milestone ? (
          <Figure
            label="Next milestone"
            big={milestone.name}
            hint={`${milestone.done} of ${milestone.total} tasks done${milestone.etaDays !== null ? `. About ${milestone.etaDays} ${milestone.etaDays === 1 ? "day" : "days"} to go at the current pace.` : "."}`}
            value={milestone.done}
            max={milestone.total}
            tone="bg-chart-2"
          />
        ) : (
          <Figure label="Next milestone" big="None" hint={d.milestones.length > 0 ? "Every planned milestone is finished." : "No milestones are planned yet."} />
        ))}
        {forecast ? (
          <Figure label="Spend" big={formatUsd(forecast.spent)} of={`of about ${formatUsd(forecast.expected)}`} hint={`About ${formatUsd(forecast.perTask)} per finished task. The total is an estimate from that.`} value={forecast.spent} max={forecast.expected} tone="bg-warning" />
        ) : d.spend.usd <= 0 && d.costNotReported > 0 ? (
          <Figure label="Spend" big="Not reported" hint="The tools that did this work do not report what it cost." />
        ) : (
          <Figure
            label="Spend"
            big={formatUsd(d.spend.usd)}
            hint={d.costNotReported > 0 ? `Spent so far, not counting ${d.costNotReported} ${d.costNotReported === 1 ? "piece of work" : "pieces of work"} whose cost was not reported.` : "Spent so far. A forecast appears once the first task is finished."}
          />
        )}
      </div>
    </section>
  )
}

/** Where the project's code lives, how the test site and the observer are doing. */
export function ProjectFacts({ d }: { d: ProjectPage }) {
  const repo = d.repository
  const repoUrl = repo.slug ? safeGitHubRepoURL({ slug: repo.slug, url: repo.url }) : undefined
  const obs = d.observer
  const watching = Boolean(obs.watching || obs.on)
  const preview = d.preview
  return (
    <section aria-labelledby="project-facts" className="space-y-3">
      <h2 id="project-facts" className="text-lg font-semibold">
        Repository and test site
      </h2>
      <dl className="grid gap-x-8 gap-y-4 text-sm sm:grid-cols-2 lg:grid-cols-3 [&_dt]:text-muted-foreground [&_dd]:mt-0.5">
        <div>
          <dt>Repository</dt>
          <dd>
            {repo.slug ? (
              repoUrl ? (
                <a href={repoUrl} target="_blank" rel="noopener noreferrer" className="font-mono underline underline-offset-4">
                  {repo.slug}
                </a>
              ) : (
                <span className="font-mono">{repo.slug}</span>
              )
            ) : (
              "Not published to GitHub yet"
            )}
          </dd>
        </div>
        <div>
          <dt>Branches</dt>
          <dd className="font-mono">
            {repo.defaultBranch || "main"}
            {repo.stagingBranch ? `, staging: ${repo.stagingBranch}` : ""}
          </dd>
        </div>
        <div>
          <dt>Stack</dt>
          <dd>{repo.stack || repo.projectType || "Not detected"}</dd>
        </div>
        <div>
          <dt>Repository health</dt>
          <dd>{repo.healthy ? <Outcome tone="success">Healthy</Outcome> : <Outcome tone="danger">Needs attention</Outcome>}</dd>
        </div>
        <div>
          <dt>Test site</dt>
          <dd>
            {preview.running ? (
              <a href={preview.url} target="_blank" rel="noopener noreferrer" className="text-primary underline underline-offset-4">
                Running at <span className="font-mono">{preview.url}</span>
              </a>
            ) : preview.other ? (
              <>Busy showing {preview.other}</>
            ) : preview.failed ? (
              <span className="text-danger">Did not start: {preview.failed}</span>
            ) : (
              "Not running. Start it from a built conversation."
            )}
          </dd>
        </div>
        <div>
          <dt>Observer</dt>
          <dd className={cn(!watching && "text-muted-foreground")}>
            {obs.current ? (
              <>
                Acting on{" "}
                <Link to={`/c/${obs.current.request}`} className="font-mono underline underline-offset-4">
                  {obs.current.request}
                </Link>
              </>
            ) : watching && !obs.watchingProject && obs.conversations.length > 0 ? (
              `Watching ${formatNumber(obs.conversations.length)} conversation${obs.conversations.length === 1 ? "" : "s"} on this project.`
            ) : watching ? (
              "Watching this project"
            ) : (
              "Not observing"
            )}
          </dd>
        </div>
      </dl>
    </section>
  )
}

/** For people who asked for the work: how it has moved over time, and how well it was checked. */
export function ClientCharts({ d }: { d: ProjectPage }) {
  const series = deliverySeries(
    d.requests.map((r) => r.started),
    d.release.delivered.map((row) => row.at),
    Date.now() / 1000,
  )
  return (
    <div className="grid gap-4 lg:grid-cols-5">
      <Tile id="client-delivery" info="Work started and work delivered over time. The gap between the lines is work still in progress." title="Delivery over time" icon={<ChartLineUp aria-hidden />} className="lg:col-span-3">
        <DeliveryChart points={series} />
      </Tile>
      <Tile id="client-quality" info="How many problems were caught and fixed before anything reached you, and how many of the agreed requirements are met." title="Quality" icon={<SealCheck aria-hidden />} className="lg:col-span-2">
        <Gauge value={d.catchRate} label="problems caught early" />
        <p className="text-muted-foreground text-center text-xs tabular-nums">
          {formatNumber(d.found)} found before release, {formatNumber(d.escaped)} got through
        </p>
        <RequirementsChart requests={d.requests} />
      </Tile>
    </div>
  )
}
