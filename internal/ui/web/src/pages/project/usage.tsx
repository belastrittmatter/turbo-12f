import { useState } from "react"
import { useSearchParams } from "react-router"

import type { ScorecardPage } from "@/api/types"
import { BarList, DaysChart, ModelShareChart, StackedRoles, compactNumber, type DayKey } from "@/components/charts"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { SloppinessMonitor } from "@/components/sloppiness-monitor"
import { StepLabel } from "@/components/step-name"
import { Headline, plural, TelemetrySection } from "@/components/telemetry/section"
import { modelLabel } from "@/components/telemetry/model-label"
import { DataTable } from "@/components/telemetry/tables"
import { WindowSwitch, windowLabel } from "@/components/telemetry/window-switch"
import { ContributorsTile, TeamRolesTile } from "@/components/team-metrics"
import { Chips, ClampText } from "@/components/ui-kit"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatDay, formatDuration, formatNumber, formatPercent, formatUsd } from "@/lib/format"
import { usePage } from "@/lib/use-page"
import { ProjectPageFrame, projectApi, projectPath, useProjectName } from "@/pages/project/shared"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"

const measures: Record<DayKey, { chip: string; format: (n: number) => string; noun: string }> = {
  tokens: { chip: "Tokens", format: compactNumber, noun: "tokens" },
  usd: { chip: "Cost", format: formatUsd, noun: "spent" },
  requests: { chip: "Conversations", format: formatNumber, noun: "conversations" },
}

const day = (seconds: number) => formatDay(new Date(seconds * 1000).toISOString().slice(0, 10))

function Over({ d, metric, setMetric }: { d: ScorecardPage; metric: DayKey; setMetric: (m: DayKey) => void }) {
  const m = measures[metric]
  const busiest = d.byDay.reduce<ScorecardPage["byDay"][number] | null>((best, item) => (item[metric] > (best?.[metric] ?? 0) ? item : best), null)
  return (
    <TelemetrySection
      id="over-time"
      title="Day by day"
      answer={busiest ? `Busiest day: ${formatDay(busiest.date)}, ${m.format(busiest[metric])} ${m.noun}.` : "Nothing happened in this window."}
      action={<Chips label="Measure" value={metric} onChange={setMetric} options={(Object.keys(measures) as DayKey[]).map((k) => ({ value: k, label: measures[k].chip }))} />}
    >
      <DaysChart data={d.byDay} metric={metric} chartType="bar" label={`${measures[metric].chip} per day, ${d.days} days`} />
    </TelemetrySection>
  )
}

function Models({ d }: { d: ScorecardPage }) {
  const rows = (d.models ?? []).map((m) => ({ label: modelLabel(m), tokens: m.tokens, usd: m.usd, runs: m.runs }))
  const total = rows.reduce((sum, r) => sum + r.tokens, 0)
  const top = rows.slice().sort((a, b) => b.tokens - a.tokens)[0]
  const answer = !top
    ? "No model was used in this window."
    : rows.filter((r) => r.tokens > 0).length <= 1
      ? `${top.label} did all of the work.`
      : `${top.label} used ${formatPercent(top.tokens / Math.max(1, total))} of the tokens.`
  return (
    <TelemetrySection id="models" title="Models" answer={answer}>
      <ModelShareChart rows={rows} />
    </TelemetrySection>
  )
}

function Roles({ d }: { d: ScorecardPage }) {
  const runs = d.totalRuns ?? d.roles.reduce((sum, r) => sum + r.runs, 0)
  const passed = d.roles.reduce((sum, r) => sum + r.passed, 0)
  const failed = d.roles.reduce((sum, r) => sum + r.failed, 0)
  return (
    <TelemetrySection
      id="roles"
      title="Runs by step"
      answer={runs === 0 ? "No runs in this window." : `${formatPercent(passed / runs)} of ${plural(runs, "run")} passed${failed > 0 ? `, ${failed} failed` : ""}.`}
    >
      {d.roles.length === 0 ? <p className="text-muted-foreground text-sm">The factory has not run anything here in this window.</p> : <StackedRoles rows={d.roles} />}
    </TelemetrySection>
  )
}

function DetailedTables({ d, project }: { d: ScorecardPage; project: string }) {
  const rate = (r: ScorecardPage["roles"][number]) => (r.runs > 0 ? formatPercent(r.passed / r.runs) : "–")
  return (
    <div className="space-y-10 border-t pt-7">
      <section aria-labelledby="usage-roles-table" className="space-y-3">
        <h2 id="usage-roles-table" className="text-lg font-semibold">
          Every step
        </h2>
        {d.roles.length === 0 ? (
          <p className="text-muted-foreground text-sm">No runs in this window.</p>
        ) : (
          <DataTable
            label="Every step, in full"
            rows={d.roles}
            rowKey={(r) => r.role}
            columns={[
              { head: "Step", cell: (r) => <StepLabel id={r.role} /> },
              { head: "Runs", align: "right", cell: (r) => formatNumber(r.runs) },
              { head: "Passed", align: "right", cell: (r) => formatNumber(r.passed) },
              { head: "Failed", align: "right", cell: (r) => formatNumber(r.failed) },
              { head: "Blocked", align: "right", cell: (r) => formatNumber(r.blocked) },
              { head: "Pass rate", align: "right", cell: rate },
              { head: "Findings", align: "right", cell: (r) => formatNumber(r.findings) },
              { head: "Tokens", align: "right", cell: (r) => formatNumber(r.tokens) },
              { head: "Time", align: "right", cell: (r) => formatDuration(r.seconds) },
            ]}
          />
        )}
      </section>

      {(d.models ?? []).length > 0 && (
        <section aria-labelledby="usage-models-table" className="space-y-3">
          <h2 id="usage-models-table" className="text-lg font-semibold">
            Every model
          </h2>
          <DataTable
            label="Usage by model"
            rows={d.models ?? []}
            rowKey={(m) => `${m.harness}/${m.model}/${m.thinking}`}
            columns={[
              { head: "Model", cell: modelLabel },
              { head: "Runs", align: "right", cell: (m) => formatNumber(m.runs) },
              { head: "Tokens", align: "right", cell: (m) => formatNumber(m.tokens) },
              { head: "Time", align: "right", cell: (m) => formatDuration(m.seconds) },
              { head: "Cost", align: "right", cell: (m) => (m.usd > 0 || m.tokens === 0 ? formatUsd(m.usd) : "not reported") },
            ]}
          />
        </section>
      )}

      <section aria-labelledby="usage-quality" className="space-y-3">
        <h2 id="usage-quality" className="text-lg font-semibold">
          Quality in this window
        </h2>
        <dl className="grid max-w-3xl grid-cols-2 gap-x-8 gap-y-4 text-sm sm:grid-cols-4">
          {[
            ["Criteria done", `${formatNumber(d.criteriaMet ?? 0)} of ${formatNumber(d.criteriaTotal ?? 0)}`],
            ["Problems caught", d.catchRate == null ? "none found" : `${formatPercent(d.catchRate)} (${formatNumber(d.foundDefects ?? 0)})`],
            ["Escaped to release", formatNumber(d.escapedDefects ?? 0)],
            ["Advisory findings", formatNumber(d.advisorySlop ?? 0)],
          ].map(([term, value]) => (
            <div key={term}>
              <dt className="text-muted-foreground">{term}</dt>
              <dd className="mt-0.5 text-base font-semibold tabular-nums">{value}</dd>
            </div>
          ))}
        </dl>
      </section>

      {d.escalated.length > 0 && (
        <section aria-labelledby="usage-escalated" className="max-w-3xl space-y-3">
          <h2 id="usage-escalated" className="text-lg font-semibold">
            Why work went to a person
          </h2>
          <BarList rows={d.escalated.map((e) => ({ label: e.cause, value: e.count, tone: "bg-warning" }))} />
        </section>
      )}

      {d.outcomes.length > 0 && (
        <section aria-labelledby="usage-outcomes" className="space-y-3">
          <h2 id="usage-outcomes" className="text-lg font-semibold">
            Decisions that were changed later
          </h2>
          <DataTable
            label="Decisions that were changed later"
            rows={d.outcomes}
            rowKey={(o, i) => `${o.request}/${o.lane}/${i}`}
            columns={[
              { head: "Conversation", cell: (o) => <span className="font-mono text-xs font-normal">{o.request}</span> },
              { head: "Decision", wrap: true, cell: (o) => <ClampText text={o.decision} title="Decision" lines={2} /> },
              { head: "Value", wrap: true, cell: (o) => <ClampText text={o.value} title="Value" lines={2} /> },
              { head: "Why", wrap: true, cell: (o) => <ClampText text={o.why} title="Why" lines={2} /> },
            ]}
          />
        </section>
      )}

      <ContributorsTile contributors={d.contributors ?? []} />
      <TeamRolesTile roles={d.teamRoles ?? []} />
      <SloppinessMonitor project={project} />
    </div>
  )
}

export function ProjectUsagePage() {
  useTopBarViewSwitch()
  const project = useProjectName()
  const detailed = useDetailed()
  const [params] = useSearchParams()
  const days = Number(params.get("days")) || 30
  const query = new URLSearchParams({ days: String(days) })
  if (detailed) query.set("view", "detailed")
  const page = usePage<ScorecardPage>(`${projectApi(project, "usage")}?${query.toString()}`)
  const [metric, setMetric] = useState<DayKey>("tokens")

  if (isTeamOnly(page)) return <TeamOnlyPage project={project} />

  return (
    <PageBody>
      <ProjectPageFrame
        project={project}
        title="Usage"
        description={page.data ? `${day(page.data.from)} to ${day(page.data.to)}. Runs, spend and models for this project.` : "Runs, spend and models for this project."}
      >
        <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
          {(d) => {
            const runs = d.totalRuns ?? d.roles.reduce((sum, r) => sum + r.runs, 0)
            const failed = d.roles.reduce((sum, r) => sum + r.failed, 0)
            return (
              <div>
                <div className="mb-8 flex flex-wrap items-end justify-between gap-x-8 gap-y-4">
                  <Headline className="mb-0">
                    {windowLabel(days)}: <strong>{plural(runs, "run")}</strong>, <strong>{formatUsd(d.usd)}</strong>, <strong>{failed === 0 ? "no failures" : plural(failed, "failure")}</strong>.
                  </Headline>
                  <WindowSwitch base={projectPath(project, "usage")} days={days} detailed={detailed} />
                </div>
                <Over d={d} metric={metric} setMetric={setMetric} />
                <Models d={d} />
                <Roles d={d} />
                {detailed && <DetailedTables d={d} project={project} />}
              </div>
            )
          }}
        </Loaded>
      </ProjectPageFrame>
    </PageBody>
  )
}
