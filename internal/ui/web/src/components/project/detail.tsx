import { Link } from "react-router"

import type { ProjectPage } from "@/api/types"
import { Gauge } from "@/components/charts"
import { DotWord } from "@/components/project/standing"
import { MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { DeliveryChart, RequirementsChart } from "@/components/views/client-charts"
import { deliverySeries, nextMilestone, spendForecast } from "@/lib/client-view"
import { formatNumber, formatUsd } from "@/lib/format"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { useLanding } from "@/lib/landing"
import { cn } from "@/lib/utils"

/** Done over total as a big "6/6" with its share under it; unknown is "–". */
function share(done: number, total: number, none: string): { value: string; hint: string } {
  if (total <= 0) return { value: "–", hint: none }
  return { value: `${formatNumber(done)}/${formatNumber(total)}`, hint: `${Math.round((done / total) * 100)}%` }
}

/** The project in a few numbers: planned parts, requirements, the next milestone and spend. */
export function ProjectFigures({ d, milestone: withMilestone }: { d: ProjectPage; milestone: boolean }) {
  const milestone = nextMilestone(d, Date.now() / 1000)
  const forecast = spendForecast(d.spend, d.tasksReady, d.tasksTotal, d.costNotReported === 0)
  const parts = share(d.tasksReady, d.tasksTotal, "Not planned")
  const requirements = share(d.criteriaMet, d.criteriaTotal, "None yet")
  const next = milestone ? share(milestone.done, milestone.total, "") : { value: "–", hint: d.milestones.length > 0 ? "All finished" : "None planned" }
  return (
    <Tile id="project-figures" title="Progress">
      <MetricRow label="Progress" className={cn("-mb-4 border-b-0 [&>*]:border-b-0", withMilestone ? "@4xl/main:grid-cols-4" : "sm:grid-cols-3")}>
        <MetricCell label="Parts" value={parts.value} hint={parts.hint} />
        <MetricCell label="Requirements" value={requirements.value} hint={requirements.hint} />
        {withMilestone && (
          <MetricCell
            label="Next milestone"
            value={next.value}
            hint={milestone?.name ?? next.hint}
            tip={milestone?.etaDays ? `About ${milestone.etaDays} ${milestone.etaDays === 1 ? "day" : "days"} to go at the current pace.` : undefined}
          />
        )}
        {forecast ? (
          <MetricCell label="Spend" value={formatUsd(forecast.spent)} hint={`of about ${formatUsd(forecast.expected)}`} tip={`An estimate from about ${formatUsd(forecast.perTask)} per finished part.`} />
        ) : d.spend.usd <= 0 && d.costNotReported > 0 ? (
          <MetricCell label="Spend" value="–" hint="Not reported" tip="The tools that did this work do not report what it cost." />
        ) : (
          <MetricCell
            label="Spend"
            value={formatUsd(d.spend.usd)}
            hint={d.costNotReported > 0 ? `${formatNumber(d.costNotReported)} not reported` : "so far"}
            tip={d.costNotReported > 0 ? "Some of the work does not report what it cost, so the real total is higher." : undefined}
          />
        )}
      </MetricRow>
    </Tile>
  )
}

/** Where the project's code lives, how the test site and the observer are doing. */
export function ProjectFacts({ d }: { d: ProjectPage }) {
  const landing = useLanding()
  const repo = d.repository
  const repoUrl = repo.slug ? safeGitHubRepoURL({ slug: repo.slug, url: repo.url }) : undefined
  const obs = d.observer
  const watching = Boolean(obs.watching || obs.on)
  const preview = d.preview
  return (
    <Tile id="project-facts" title="Repository">
      <dl className="grid gap-x-8 gap-y-4 text-sm sm:grid-cols-2 @4xl/main:grid-cols-3 [&_dt]:text-muted-foreground [&_dd]:mt-0.5">
        <div>
          <dt>GitHub</dt>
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
              <span className="text-muted-foreground">Not on GitHub</span>
            )}
          </dd>
        </div>
        <div>
          <dt>Branches</dt>
          <dd className="font-mono">
            {repo.defaultBranch || "main"}
            {repo.stagingBranch ? `, ${repo.stagingBranch}` : ""}
          </dd>
        </div>
        <div>
          <dt>Stack</dt>
          <dd>{repo.stack || repo.projectType || "–"}</dd>
        </div>
        <div>
          <dt>Repository health</dt>
          <dd>{repo.healthy ? <DotWord tone="success">Healthy</DotWord> : <DotWord tone="danger" tip={repo.diagnostic}>Needs attention</DotWord>}</dd>
        </div>
        <div>
          <dt>Test site</dt>
          <dd className="flex flex-wrap items-center gap-x-3">
            {preview.running ? (
              <>
                <DotWord tone="success">Running</DotWord>
                <a href={preview.url} target="_blank" rel="noopener noreferrer" className="text-muted-foreground font-mono text-xs underline underline-offset-4">
                  {preview.url}
                </a>
              </>
            ) : preview.other ? (
              <DotWord tone="neutral" tip={`Showing ${preview.other}. Only one project is shown at a time.`}>
                Busy
              </DotWord>
            ) : preview.failed ? (
              <DotWord tone="danger" tip={preview.failed}>
                Did not start
              </DotWord>
            ) : (
              <DotWord tone="neutral">Not running</DotWord>
            )}
          </dd>
        </div>
        <div>
          <dt>Observer</dt>
          <dd className="flex flex-wrap items-center gap-x-3">
            {obs.current ? (
              <>
                <DotWord tone="info" pulse>
                  Acting on
                </DotWord>
                <Link to={landing(obs.current.request)} className="font-mono text-xs underline underline-offset-4">
                  {obs.current.request}
                </Link>
              </>
            ) : watching ? (
              <>
                <DotWord tone="success">Watching</DotWord>
                {!obs.watchingProject && obs.conversations.length > 0 && (
                  <span className="text-muted-foreground text-xs tabular-nums">
                    {formatNumber(obs.conversations.length)} {obs.conversations.length === 1 ? "conversation" : "conversations"}
                  </span>
                )}
              </>
            ) : (
              <DotWord tone="neutral">Not observing</DotWord>
            )}
          </dd>
        </div>
      </dl>
    </Tile>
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
    <div className="grid gap-4 @4xl/main:grid-cols-5">
      <Tile id="client-delivery" title="Delivery" className="@4xl/main:col-span-3">
        <DeliveryChart points={series} />
      </Tile>
      <Tile id="client-quality" title="Quality" className="@4xl/main:col-span-2">
        <Gauge value={d.catchRate} label="caught early" />
        <MetricRow label="Problems" className="grid-cols-2">
          <MetricCell label="Found" value={formatNumber(d.found)} />
          <MetricCell label="Escaped" value={formatNumber(d.escaped)} tip="Problems the checks missed." />
        </MetricRow>
        {d.requests.some((r) => r.criteriaTotal > 0) && (
          <>
            <p className="text-muted-foreground text-xs">Requirements</p>
            <RequirementsChart requests={d.requests} />
          </>
        )}
      </Tile>
    </div>
  )
}
