import { Cpu, Pulse } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"
import { useSearchParams } from "react-router"

import type { ScorecardPage } from "@/api/types"
import { BarList, DaysChart, compactNumber, type DayKey } from "@/components/charts"
import { Tip } from "@/components/optics/tooltip"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { SloppinessMonitor } from "@/components/sloppiness-monitor"
import { StepLabel } from "@/components/step-name"
import { toneClasses } from "@/components/status"
import { plural } from "@/components/telemetry/section"
import { modelLabel } from "@/components/telemetry/model-label"
import { DataTable } from "@/components/telemetry/tables"
import { WindowSwitch, windowLabel } from "@/components/telemetry/window-switch"
import { ContributorsTile, TeamRolesTile } from "@/components/team-metrics"
import { Chips, ClampText, MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatDay, formatDuration, formatNumber, formatPercent, formatUsd } from "@/lib/format"
import { ownerOf } from "@/lib/owners"
import { stepInfo, stepLabel } from "@/lib/steps"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { ProjectPageFrame, projectApi, projectPath, useProjectName } from "@/pages/project/shared"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"

const measures: Record<DayKey, { chip: string; format: (n: number) => string }> = {
  tokens: { chip: "Tokens", format: compactNumber },
  usd: { chip: "Cost", format: formatUsd },
  requests: { chip: "Conversations", format: formatNumber },
}

const day = (seconds: number) => formatDay(new Date(seconds * 1000).toISOString().slice(0, 10))

function Over({ d, metric, setMetric }: { d: ScorecardPage; metric: DayKey; setMetric: (m: DayKey) => void }) {
  const m = measures[metric]
  const busiest = d.byDay.reduce<ScorecardPage["byDay"][number] | null>((best, item) => (item[metric] > (best?.[metric] ?? 0) ? item : best), null)
  return (
    <Tile
      id="usage-daily"
      title="Daily"
      meta={busiest ? `Busiest ${formatDay(busiest.date)}, ${m.format(busiest[metric])}` : undefined}
      action={<Chips label="Measure" value={metric} onChange={setMetric} options={(Object.keys(measures) as DayKey[]).map((k) => ({ value: k, label: measures[k].chip }))} />}
    >
      <DaysChart data={d.byDay} metric={metric} chartType="bar" label={`${measures[metric].chip} per day, ${d.days} days`} />
    </Tile>
  )
}

const barTone = { passed: "bg-foreground/[0.07]", failed: "bg-warning/30", blocked: "bg-warning/15", share: "bg-foreground/[0.07]" }

/** A ranked row: label left, value right, the share as a faint bar behind. `segments` split the bar (weights). */
function RankRow({ label, value, extra, width, segments }: { label: ReactNode; value: ReactNode; extra?: ReactNode; width: number; segments: { weight: number; className: string }[] }) {
  const total = segments.reduce((sum, s) => sum + s.weight, 0)
  return (
    <li className="relative flex items-center justify-between gap-4 rounded-md px-2 py-2 text-sm">
      <span aria-hidden className="pointer-events-none absolute inset-y-0 left-0 flex overflow-hidden rounded-md" style={{ width: `${width}%` }}>
        {segments.map((s, i) => (
          <span key={i} className={s.className} style={{ width: `${total > 0 ? (s.weight / total) * 100 : 0}%` }} />
        ))}
      </span>
      <span className="relative flex min-w-0 items-center gap-2">{label}</span>
      <span className="relative flex shrink-0 items-baseline gap-3 tabular-nums">
        {extra}
        <span className="min-w-12 text-right">{value}</span>
      </span>
    </li>
  )
}

function Empty({ icon: Icon, children }: { icon: typeof Cpu; children: ReactNode }) {
  return (
    <p className="text-muted-foreground flex items-center gap-2 text-sm">
      <Icon className="size-4" aria-hidden /> {children}
    </p>
  )
}

function Models({ d }: { d: ScorecardPage }) {
  const rows = (d.models ?? []).map((m) => ({ key: `${m.harness}/${m.model}/${m.thinking}`, label: modelLabel(m), tokens: m.tokens, usd: m.usd, runs: m.runs }))
  const byTokens = rows.some((r) => r.tokens > 0)
  const weight = (r: (typeof rows)[number]) => (byTokens ? r.tokens : r.runs)
  const ranked = rows.toSorted((a, b) => weight(b) - weight(a))
  const largest = Math.max(1, ...ranked.map(weight))
  return (
    <Tile id="usage-models" title="Models" meta={ranked.length > 0 ? (byTokens ? "tokens" : "runs") : undefined}>
      {ranked.length === 0 ? (
        <Empty icon={Cpu}>No model used in this window</Empty>
      ) : (
        <ul className="-mx-2 flex flex-col">
          {ranked.map((r) => (
            <RankRow
              key={r.key}
              label={<span className="min-w-0 break-words">{r.label}</span>}
              extra={r.usd > 0 ? <span className="text-muted-foreground text-xs">{formatUsd(r.usd)}</span> : undefined}
              value={byTokens ? compactNumber(r.tokens) : formatNumber(r.runs)}
              width={(weight(r) / largest) * 100}
              segments={[{ weight: 1, className: barTone.share }]}
            />
          ))}
        </ul>
      )}
    </Tile>
  )
}

function Roles({ d, runs }: { d: ScorecardPage; runs: number }) {
  const passed = d.roles.reduce((sum, r) => sum + r.passed, 0)
  const ranked = d.roles.toSorted((a, b) => b.runs - a.runs)
  const largest = Math.max(1, ...ranked.map((r) => r.runs))
  return (
    <Tile id="usage-runs" title="Runs" meta={runs > 0 ? `${formatNumber(passed)}/${formatNumber(runs)} passed` : undefined}>
      {ranked.length === 0 ? (
        <Empty icon={Pulse}>Nothing ran in this window</Empty>
      ) : (
        <ul className="-mx-2 flex flex-col">
          {ranked.map((r) => (
            <RankRow
              key={r.role}
              label={
                <>
                  <span aria-hidden className={cn("size-2 shrink-0 rounded-full", ownerOf(r.role).bg)} />
                  <Tip label={`${stepInfo(r.role).description} ${formatNumber(r.passed)} passed${r.blocked > 0 ? `, ${formatNumber(r.blocked)} blocked` : ""}.`}>
                    <span tabIndex={0} className="focus-visible:ring-ring/50 min-w-0 truncate rounded outline-none focus-visible:ring-2">
                      {stepLabel(r.role)}
                    </span>
                  </Tip>
                </>
              }
              extra={r.failed > 0 ? <span className="text-warning text-xs">{formatNumber(r.failed)} failed</span> : undefined}
              value={formatNumber(r.runs)}
              width={(r.runs / largest) * 100}
              segments={[
                { weight: r.passed, className: barTone.passed },
                { weight: r.failed, className: barTone.failed },
                { weight: r.blocked, className: barTone.blocked },
                { weight: Math.max(0, r.runs - r.passed - r.failed - r.blocked), className: barTone.passed },
              ]}
            />
          ))}
        </ul>
      )}
    </Tile>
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
      <ProjectPageFrame project={project} title="Usage" actions={<WindowSwitch base={projectPath(project, "usage")} days={days} detailed={detailed} />}>
        <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
          {(d) => {
            const runs = d.totalRuns ?? d.roles.reduce((sum, r) => sum + r.runs, 0)
            const failed = d.roles.reduce((sum, r) => sum + r.failed, 0)
            return (
              <div className="grid gap-4">
                <Tile id="usage-window" title={windowLabel(days)} meta={`${day(d.from)} to ${day(d.to)}`}>
                  <MetricRow label="Totals" className="grid-cols-3 [&>*]:border-b-0">
                    <MetricCell label="Runs" value={formatNumber(runs)} hint={plural(d.requests, "conversation")} />
                    <MetricCell label="Spend" value={formatUsd(d.usd)} hint={`${compactNumber(d.tokens)} tokens`} />
                    <MetricCell label="Failed" value={formatNumber(failed)} tone={failed > 0 ? toneClasses.warn.text : undefined} />
                  </MetricRow>
                </Tile>
                <Over d={d} metric={metric} setMetric={setMetric} />
                <div className="grid items-start gap-4 lg:grid-cols-2">
                  <Models d={d} />
                  <Roles d={d} runs={runs} />
                </div>
                {detailed && <DetailedTables d={d} project={project} />}
              </div>
            )
          }}
        </Loaded>
      </ProjectPageFrame>
    </PageBody>
  )
}
