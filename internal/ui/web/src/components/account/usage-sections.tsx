import { Link } from "react-router"

import type { ScorecardPage } from "@/api/types"
import { BarList, DaysChart, ModelShareChart, StackedRoles, compactNumber, type DayKey } from "@/components/charts"
import { Badge } from "@/components/optics/badge"
import { StepLabel } from "@/components/step-name"
import { plural, TelemetrySection } from "@/components/telemetry/section"
import { modelLabel } from "@/components/telemetry/model-label"
import { DataTable } from "@/components/telemetry/tables"
import { Chips, ClampText } from "@/components/ui-kit"
import { formatDay, formatDuration, formatNumber, formatPercent, formatUsd } from "@/lib/format"

const measures: Record<DayKey, { chip: string; format: (n: number) => string; noun: string }> = {
  tokens: { chip: "Tokens", format: compactNumber, noun: "tokens" },
  usd: { chip: "Cost", format: formatUsd, noun: "spent" },
  requests: { chip: "Conversations", format: formatNumber, noun: "conversations" },
}

export function OverTime({ d, metric, setMetric }: { d: ScorecardPage; metric: DayKey; setMetric: (m: DayKey) => void }) {
  const m = measures[metric]
  const busiest = d.byDay.reduce<ScorecardPage["byDay"][number] | null>((best, item) => (item[metric] > (best?.[metric] ?? 0) ? item : best), null)
  return (
    <TelemetrySection
      id="over-time"
      title="Day by day"
      answer={busiest && busiest[metric] > 0 ? `Busiest day: ${formatDay(busiest.date).replace(" ", "\u00a0")}, ${m.format(busiest[metric])} ${m.noun}.` : "Nothing happened in this window."}
      action={<Chips label="Measure" value={metric} onChange={setMetric} options={(Object.keys(measures) as DayKey[]).map((k) => ({ value: k, label: measures[k].chip }))} />}
    >
      <DaysChart data={d.byDay} metric={metric} chartType="area" label={`${m.chip} per day, ${d.days} days`} />
    </TelemetrySection>
  )
}

export function Models({ d }: { d: ScorecardPage }) {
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

export function Projects({ d, detailedHref, detailed }: { d: ScorecardPage; detailedHref: string; detailed: boolean }) {
  const rows = d.projects ?? []
  const top = rows[0]
  return (
    <TelemetrySection
      id="projects"
      title="Projects"
      answer={!top ? "No project has used the factory in this window." : `${top.project} used the most: ${formatNumber(top.tokens)} tokens, ${formatUsd(top.usd)}.`}
    >
      {rows.length === 0 ? null : detailed ? (
        <DataTable
          label="Usage by project"
          rows={rows}
          rowKey={(p) => p.project}
          columns={[
            {
              head: "Project",
              cell: (p) => (p.project === "Unassigned" ? p.project : <Link to={`/p/${encodeURIComponent(p.project)}`} className="hover:underline">{p.project}</Link>),
            },
            { head: "Conversations", align: "right", cell: (p) => formatNumber(p.requests) },
            { head: "Released", align: "right", cell: (p) => formatNumber(p.released) },
            { head: "Tokens", align: "right", cell: (p) => formatNumber(p.tokens) },
            { head: "Cost", align: "right", cell: (p) => formatUsd(p.usd) },
          ]}
        />
      ) : (
        <div className="space-y-3">
          <BarList rows={rows.slice(0, 6).map((p) => ({ label: p.project, value: p.tokens, tone: "bg-info" }))} />
          {rows.length > 6 && (
            <Link to={detailedHref} className="text-primary focus-visible:ring-ring/50 inline-block rounded text-sm font-medium underline-offset-4 outline-none hover:underline focus-visible:ring-2">
              See all {rows.length} projects
            </Link>
          )}
        </div>
      )}
    </TelemetrySection>
  )
}

const statusTone: Record<string, "default" | "secondary" | "outline" | "destructive"> = {
  approved: "default",
  applied: "default",
  proposed: "secondary",
  pending: "secondary",
  rejected: "destructive",
}

/** Changes to the factory's own rules that the numbers suggest. Each one with its status and how to approve it. */
export function RuleSuggestions({ d }: { d: ScorecardPage }) {
  const waiting = d.proposals.filter((p) => p.status === "proposed").length
  return (
    <TelemetrySection
      id="rules"
      title="Rule suggestions"
      answer={d.proposals.length === 0 ? "Nothing crossed a limit, so no rule changes are suggested." : waiting > 0 ? `${plural(waiting, "suggested change")} waiting for you.` : "Every suggestion has been decided."}
    >
      {d.proposals.length > 0 && (
        <ul className="divide-y">
          {d.proposals.map((p, i) => (
            <li key={i} className="space-y-1 py-3 first:pt-0 last:pb-0">
              <p className="flex flex-wrap items-center gap-2 text-sm">
                <span className="font-mono text-xs">{p.rule || p.kind}</span>
                <Badge variant={statusTone[p.status] ?? "outline"}>{p.status}</Badge>
                {p.manifesto?.map((m) => (
                  <Badge key={m} variant="outline" className="font-mono text-[0.6875rem]">
                    {m}
                  </Badge>
                ))}
              </p>
              <ClampText text={p.propose} title={p.kind} lines={2} className="text-sm" />
              <p className="text-muted-foreground text-sm tabular-nums">
                {p.kind.startsWith("guardrail-")
                  ? `${plural(p.bad, "finding")} across ${plural(p.count, "run")}, window ${p.window}`
                  : `${formatNumber(p.bad)} of ${formatNumber(p.count)} overturned (${formatPercent(p.ratio)}), window ${p.window}`}
              </p>
              {p.name &&
                p.status === "proposed" &&
                (p.preview ? (
                  <p className="text-muted-foreground text-sm">
                    Preview only: run <span className="font-mono text-xs">t12 scorecard</span> to write <span className="font-mono text-xs">{p.name}</span> before approving.
                  </p>
                ) : (
                  <p className="text-muted-foreground font-mono text-xs">t12 rules approve --proposal {p.name}</p>
                ))}
            </li>
          ))}
        </ul>
      )}
    </TelemetrySection>
  )
}

export function Roles({ d }: { d: ScorecardPage }) {
  const runs = d.totalRuns ?? d.roles.reduce((sum, r) => sum + r.runs, 0)
  const passed = d.roles.reduce((sum, r) => sum + r.passed, 0)
  const failed = d.roles.reduce((sum, r) => sum + r.failed, 0)
  return (
    <TelemetrySection
      id="roles"
      title="Runs by step"
      answer={runs === 0 ? "No runs in this window." : `${formatPercent(passed / runs)} of ${plural(runs, "run")} passed${failed > 0 ? `, ${failed} failed` : ""}.`}
    >
      {d.roles.length === 0 ? <p className="text-muted-foreground text-sm">The factory has not run anything in this window.</p> : <StackedRoles rows={d.roles} />}
    </TelemetrySection>
  )
}

/** Everything behind the simple answers: every step, every model, quality, escalations and changed decisions. */
export function DetailedTables({ d }: { d: ScorecardPage }) {
  const rate = (r: ScorecardPage["roles"][number]) => (r.runs > 0 ? formatPercent(r.passed / r.runs) : "–")
  return (
    <div className="space-y-10 border-t pt-7">
      {d.roles.length > 0 && (
        <section aria-labelledby="usage-roles-table" className="space-y-3">
          <h2 id="usage-roles-table" className="text-lg font-semibold">
            Every step
          </h2>
          <DataTable
            label="Runs by step"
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
        </section>
      )}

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
    </div>
  )
}
