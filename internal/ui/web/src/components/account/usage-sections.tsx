import { Cpu, FolderSimple, ListChecks, Pulse, type Icon } from "@phosphor-icons/react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import type { ScorecardPage } from "@/api/types"
import { BarList, DaysChart, compactNumber, type DayKey } from "@/components/charts"
import { Tip } from "@/components/optics/tooltip"
import { barTone, RankRow } from "@/components/rank-row"
import { toneClasses, type Tone } from "@/components/status"
import { plural } from "@/components/telemetry/section"
import { modelLabel } from "@/components/telemetry/model-label"
import { DataTable } from "@/components/telemetry/tables"
import { windowLabel } from "@/components/telemetry/window-switch"
import { Chips, ClampText, MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { formatDay, formatDuration, formatNumber, formatPercent, formatUsd } from "@/lib/format"
import { ownerOf } from "@/lib/owners"
import { stepInfo, stepLabel } from "@/lib/steps"
import { cn } from "@/lib/utils"

const measures: Record<DayKey, { chip: string; format: (n: number) => string }> = {
  tokens: { chip: "Tokens", format: compactNumber },
  usd: { chip: "Cost", format: formatUsd },
  requests: { chip: "Conversations", format: formatNumber },
}

const day = (seconds: number) => formatDay(new Date(seconds * 1000).toISOString().slice(0, 10))

const dash = "–"

/** The totals of the window: runs, spend, and what failed. */
export function UsageWindow({ d, days }: { d: ScorecardPage; days: number }) {
  const runs = d.totalRuns ?? d.roles.reduce((sum, r) => sum + r.runs, 0)
  const failed = d.roles.reduce((sum, r) => sum + r.failed, 0)
  return (
    <Tile id="usage-window" title={windowLabel(days)} meta={`${day(d.from)} to ${day(d.to)}`}>
      <MetricRow label="Totals" className="-mb-4 grid-cols-3 overflow-hidden rounded-b-xl border-b-0 [&>*]:border-b-0">
        <MetricCell label="Runs" value={formatNumber(runs)} hint={plural(d.requests, "conversation")} />
        <MetricCell label="Spend" value={formatUsd(d.usd)} hint={`${compactNumber(d.tokens)} tokens`} />
        <MetricCell label="Failed" value={formatNumber(failed)} tone={failed > 0 ? toneClasses.warn.text : undefined} />
      </MetricRow>
    </Tile>
  )
}

const transferUnits = ["B", "KB", "MB", "GB", "TB"]

/** Bytes the way Neon counts its plan, in thousands: 5 GB is 5,000,000,000. */
export function formatTransfer(bytes: number): string {
  let value = Math.max(0, bytes)
  let unit = 0
  while (value >= 1000 && unit < transferUnits.length - 1) {
    value /= 1000
    unit++
  }
  return `${value >= 100 || unit === 0 ? Math.round(value) : value.toFixed(1)} ${transferUnits[unit]}`
}

/** How much of the plan's month the transfer has used: amber from 70 %, red from 90 %, when the database is about to
 * stop answering. Under 70 % it is plain. */
export function transferTone(monthBytes: number, limitBytes: number): string | undefined {
  if (limitBytes <= 0) return undefined
  const used = monthBytes / limitBytes
  if (used >= 0.9) return toneClasses.danger.text
  if (used >= 0.7) return toneClasses.warn.text
  return undefined
}

const unknown = "—"

/** What the database has sent the factory, against Neon's monthly allowance. Operator only: its figures are the whole
 * factory's. A factory that has not saved a count yet shows a dash, not a zero. */
export function DatabaseUsage({ d }: { d: ScorecardPage }) {
  const u = d.database
  return (
    <Tile id="usage-database" title="Database">
      <MetricRow label="Database" className="-mb-4 grid-cols-3 overflow-hidden rounded-b-xl border-b-0 [&>*]:border-b-0">
        <MetricCell label="Transfer today" value={u ? formatTransfer(u.todayBytes) : unknown} />
        <MetricCell
          label="Transfer this month"
          value={u ? formatTransfer(u.monthBytes) : unknown}
          hint={u ? `${formatPercent(u.monthBytes / u.monthLimitBytes)} of ${formatTransfer(u.monthLimitBytes)}` : undefined}
          tone={u ? transferTone(u.monthBytes, u.monthLimitBytes) : undefined}
        />
        <MetricCell label="Calls today" value={u ? formatNumber(u.todayCalls) : unknown} />
      </MetricRow>
    </Tile>
  )
}

export function Daily({ d, metric, setMetric }: { d: ScorecardPage; metric: DayKey; setMetric: (m: DayKey) => void }) {
  const m = measures[metric]
  const busiest = d.byDay.reduce<ScorecardPage["byDay"][number] | null>((best, item) => (item[metric] > (best?.[metric] ?? 0) ? item : best), null)
  return (
    <Tile
      id="usage-daily"
      title="Daily"
      meta={busiest && busiest[metric] > 0 ? `Busiest ${formatDay(busiest.date)}, ${m.format(busiest[metric])}` : undefined}
      action={<Chips label="Measure" value={metric} onChange={setMetric} options={(Object.keys(measures) as DayKey[]).map((k) => ({ value: k, label: measures[k].chip }))} />}
    >
      <DaysChart data={d.byDay} metric={metric} chartType="bar" label={`${m.chip} per day, ${d.days} days`} />
    </Tile>
  )
}

function Empty({ icon: Icon, children }: { icon: Icon; children: ReactNode }) {
  return (
    <p className="text-muted-foreground flex items-center gap-2 text-sm">
      <Icon className="size-4" aria-hidden /> {children}
    </p>
  )
}

export function Models({ d }: { d: ScorecardPage }) {
  const rows = (d.models ?? [])
    .filter((m) => m.tokens > 0 || m.usd > 0)
    .map((m) => ({ key: `${m.harness}/${m.model}/${m.thinking}`, label: modelLabel(m), tokens: m.tokens, usd: m.usd, runs: m.runs, seconds: m.seconds }))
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
              label={
                <Tip label={plural(r.runs, "run")}>
                  <span tabIndex={0} className="focus-visible:ring-ring/50 min-w-0 break-words rounded outline-none focus-visible:ring-2">
                    {r.label}
                  </span>
                </Tip>
              }
              extra={
                <>
                  {r.seconds > 0 && <span className="text-muted-foreground text-xs">{formatDuration(r.seconds)}</span>}
                  {r.usd > 0 && <span className="text-muted-foreground text-xs">{formatUsd(r.usd)}</span>}
                </>
              }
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

export function Runs({ d }: { d: ScorecardPage }) {
  const runs = d.totalRuns ?? d.roles.reduce((sum, r) => sum + r.runs, 0)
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
                  <Tip label={`${stepInfo(r.role).description} ${formatNumber(r.passed)} passed${r.blocked > 0 ? `, ${formatNumber(r.blocked)} blocked` : ""}${r.findings > 0 ? `, ${plural(r.findings, "finding")}` : ""}.`}>
                    <span tabIndex={0} className="focus-visible:ring-ring/50 min-w-0 truncate rounded outline-none focus-visible:ring-2">
                      {stepLabel(r.role)}
                    </span>
                  </Tip>
                </>
              }
              extra={
                <>
                  {r.failed > 0 && <span className="text-warning text-xs">{formatNumber(r.failed)} failed</span>}
                  {r.tokens > 0 && <span className="text-muted-foreground text-xs">{compactNumber(r.tokens)}</span>}
                  {r.seconds > 0 && <span className="text-muted-foreground text-xs">{formatDuration(r.seconds)}</span>}
                </>
              }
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

const SHOWN_PROJECTS = 6

/** Where the tokens went, by project. Simple shows the top few; Detailed shows every project with its counts. */
export function Projects({ d, detailedHref, detailed }: { d: ScorecardPage; detailedHref: string; detailed: boolean }) {
  const rows = d.projects ?? []
  const truncated = !detailed && rows.length > SHOWN_PROJECTS
  const shown = detailed ? rows : rows.slice(0, SHOWN_PROJECTS)
  const largest = Math.max(1, ...shown.map((p) => p.tokens))
  const name = (project: string) => (project === "Unassigned" ? project : <Link to={`/p/${encodeURIComponent(project)}`} className="hover:underline">{project}</Link>)
  return (
    <Tile
      id="usage-projects"
      title="Projects"
      meta={rows.length === 0 ? undefined : truncated ? `Top ${SHOWN_PROJECTS} of ${rows.length}` : detailed ? undefined : "tokens"}
      to={truncated ? detailedHref : undefined}
    >
      {rows.length === 0 ? (
        <Empty icon={FolderSimple}>No project used the factory in this window</Empty>
      ) : detailed ? (
        <DataTable
          label="Usage by project"
          rows={rows}
          rowKey={(p) => p.project}
          columns={[
            { head: "Project", cell: (p) => name(p.project) },
            { head: "Conversations", align: "right", cell: (p) => formatNumber(p.requests) },
            { head: "Released", align: "right", cell: (p) => formatNumber(p.released) },
            { head: "Tokens", align: "right", cell: (p) => formatNumber(p.tokens) },
            { head: "Cost", align: "right", cell: (p) => formatUsd(p.usd) },
          ]}
        />
      ) : (
        <ul className="-mx-2 flex flex-col">
          {shown.map((p) => (
            <RankRow
              key={p.project}
              label={<span className="min-w-0 truncate">{name(p.project)}</span>}
              extra={p.usd > 0 ? <span className="text-muted-foreground text-xs">{formatUsd(p.usd)}</span> : undefined}
              value={compactNumber(p.tokens)}
              width={(p.tokens / largest) * 100}
              segments={[{ weight: 1, className: barTone.share }]}
            />
          ))}
        </ul>
      )}
    </Tile>
  )
}

const proposalLook: Record<string, { label: string; tone: Tone }> = {
  proposed: { label: "Proposed", tone: "warn" },
  pending: { label: "Pending", tone: "warn" },
  approved: { label: "Approved", tone: "success" },
  applied: { label: "Applied", tone: "success" },
  rejected: { label: "Rejected", tone: "neutral" },
}

/** A suggestion waiting for a person is the only one that earns a pill; a decided one is a dot and a word. */
function ProposalStatus({ status }: { status: string }) {
  const look = proposalLook[status] ?? { label: status, tone: "neutral" as Tone }
  if (status === "proposed" || status === "pending") {
    return <span className={cn("rounded-full px-2 py-0.5 text-xs font-medium", toneClasses[look.tone].chip)}>{look.label}</span>
  }
  return (
    <span className="text-muted-foreground inline-flex items-center gap-1.5 text-xs">
      <span aria-hidden className={cn("size-2 rounded-full", toneClasses[look.tone].dot)} />
      {look.label}
    </span>
  )
}

/** Changes to the factory's own rules that the numbers suggest. Each one with its status and how to approve it. */
export function RuleSuggestions({ d }: { d: ScorecardPage }) {
  const waiting = d.proposals.filter((p) => p.status === "proposed").length
  return (
    <Tile id="usage-rules" title="Rule suggestions" meta={waiting > 0 ? `${waiting} waiting` : undefined}>
      {d.proposals.length === 0 ? (
        <Empty icon={ListChecks}>Nothing to change</Empty>
      ) : (
        <ul className="divide-y">
          {d.proposals.map((p, i) => (
            <li key={i} className="space-y-1 py-3 first:pt-0 last:pb-0">
              <p className="flex flex-wrap items-center gap-2 text-sm">
                <span className="font-mono text-xs">{p.rule || p.kind}</span>
                <ProposalStatus status={p.status} />
                {p.manifesto?.map((m) => (
                  <span key={m} className="text-muted-foreground font-mono text-xs">
                    {m}
                  </span>
                ))}
              </p>
              <ClampText text={p.propose} title={p.kind} lines={2} className="text-sm" />
              <Tip label={`Window ${p.window}`}>
                <p className="text-muted-foreground w-fit text-sm tabular-nums">
                  {p.kind.startsWith("guardrail-")
                    ? `${plural(p.bad, "finding")} in ${plural(p.count, "run")}`
                    : `${formatNumber(p.bad)}/${formatNumber(p.count)} overturned, ${formatPercent(p.ratio)}`}
                </p>
              </Tip>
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
    </Tile>
  )
}

function Quality({ d }: { d: ScorecardPage }) {
  const escaped = d.escapedDefects ?? 0
  return (
    <Tile id="usage-quality" title="Quality">
      <MetricRow label="Quality" className="-mb-4 grid-cols-2 overflow-hidden rounded-b-xl border-b-0 @4xl/main:grid-cols-4 [&>*]:border-b-0">
        <MetricCell label="Criteria done" value={d.criteriaTotal ? `${formatNumber(d.criteriaMet ?? 0)}/${formatNumber(d.criteriaTotal)}` : dash} />
        <MetricCell label="Problems caught" value={d.catchRate == null ? dash : formatPercent(d.catchRate)} hint={d.catchRate == null ? undefined : `${formatNumber(d.foundDefects ?? 0)} found`} />
        <MetricCell label="Escaped" value={formatNumber(escaped)} tone={escaped > 0 ? toneClasses.warn.text : undefined} tip="Problems that got through to release." />
        <MetricCell label="Advisory" value={formatNumber(d.advisorySlop ?? 0)} tip="Findings the checks reported without blocking." />
      </MetricRow>
    </Tile>
  )
}

/** What the ranked tiles leave out: quality, escalations and changed decisions. */
export function DetailedTables({ d }: { d: ScorecardPage }) {
  return (
    <div className="space-y-10 border-t pt-7">
      <Quality d={d} />

      {d.escalated.length > 0 && (
        <section aria-labelledby="usage-escalated" className="max-w-3xl space-y-3">
          <h2 id="usage-escalated" className="text-lg font-semibold">
            Escalations
          </h2>
          <BarList rows={d.escalated.map((e) => ({ label: e.cause, value: e.count, tone: "bg-warning" }))} />
        </section>
      )}

      {d.outcomes.length > 0 && (
        <section aria-labelledby="usage-outcomes" className="space-y-3">
          <h2 id="usage-outcomes" className="text-lg font-semibold">
            Changed decisions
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
