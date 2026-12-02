import { CheckCircle } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"
import { Link } from "react-router"

import type { ProjectPage, SloppinessMetric } from "@/api/types"
import { DotWord, EmptyLine } from "@/components/project/standing"
import { nowTone } from "@/components/status"
import { MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { PanelState, failureRate, roleName } from "@/components/views/factory-panels"
import { useBoard, useProjectMetrics, type MetricsRange } from "@/components/views/use-view-data"
import { formatDuration, formatNumber, formatPercent, formatUsd } from "@/lib/format"
import type { FactoryLayout } from "@/lib/persona"
import { useLanding } from "@/lib/landing"
import { stepLabel } from "@/lib/steps"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"
import { projectPath } from "@/pages/project/shared"

const ranges = [
  { value: "7d", label: "7d", name: "Last 7 days" },
  { value: "30d", label: "30d", name: "Last 30 days" },
  { value: "90d", label: "90d", name: "Last 90 days" },
] satisfies { value: MetricsRange; label: string; name: string }[]

function RangeTabs({ value, onChange }: { value: MetricsRange; onChange: (r: MetricsRange) => void }) {
  return (
    <div role="tablist" aria-label="Time window" className="bg-muted inline-flex rounded-md p-0.5">
      {ranges.map((r) => (
        <button
          key={r.value}
          type="button"
          role="tab"
          aria-selected={r.value === value}
          aria-label={r.name}
          onClick={() => onChange(r.value)}
          className={cn(
            "focus-visible:ring-ring/50 rounded px-2 py-0.5 text-xs tabular-nums outline-none focus-visible:ring-2",
            r.value === value ? "bg-background text-foreground shadow-xs" : "text-muted-foreground hover:text-foreground",
          )}
        >
          {r.label}
        </button>
      ))}
    </div>
  )
}

type Ranked = { key: string; label: ReactNode; share: number; right: ReactNode }

/** A ranked list: the label left, the value right, a faint bar behind whose width is the share. */
function RankedList({ rows, label }: { rows: Ranked[]; label: string }) {
  return (
    <ul aria-label={label} className="space-y-px">
      {rows.map((r) => (
        <li key={r.key} className="relative flex items-center justify-between gap-3 rounded px-2 py-1.5 text-sm">
          <span aria-hidden className="bg-foreground/[0.07] absolute inset-y-0 left-0 rounded" style={{ width: `${Math.max(0, Math.min(1, r.share)) * 100}%` }} />
          <span className="relative min-w-0 truncate">{r.label}</span>
          <span className="text-muted-foreground relative shrink-0 tabular-nums">{r.right}</span>
        </li>
      ))}
    </ul>
  )
}

type Request = ProjectPage["requests"][number]

const unfinished = (d: ProjectPage): Request[] => d.requests.filter((r) => !r.state.startsWith("done"))
const stuck = (r: Request) => nowTone(r.now ?? "") === "danger"

/** Quality measures that went past their limit, ranked by how often; within limits is one positive line. */
function SloppinessTile({ id, title, metrics, to }: { id: string; title: string; metrics: SloppinessMetric[]; to: string }) {
  const hot = metrics.filter((m) => m.breaches > 0).toSorted((a, b) => b.breaches - a.breaches)
  const most = hot[0]?.breaches ?? 1
  return (
    <Tile id={id} title={title} meta={hot.length > 0 ? formatNumber(hot.length) : undefined} to={to}>
      {hot.length === 0 ? (
        <EmptyLine icon={CheckCircle} tone="success">
          Within limits
        </EmptyLine>
      ) : (
        <RankedList label={title} rows={hot.slice(0, 6).map((m) => ({ key: `${m.scope}-${m.metric}`, label: m.title, share: m.breaches / most, right: formatNumber(m.breaches) }))} />
      )}
    </Tile>
  )
}

function OperatorPanels({ project, d }: { project: string; d: ProjectPage }) {
  const landing = useLanding()
  const [range, setRange] = useState<MetricsRange>("30d")
  const metrics = useProjectMetrics(project, range)
  const open = unfinished(d)
  const sloppiness = `${projectPath(project, "analytics")}#sloppiness`

  return (
    <div className="space-y-4">
      <Tile id="op-health" title="Health" action={<RangeTabs value={range} onChange={setRange} />}>
        <PanelState page={metrics}>
          {(m) => {
            const rate = failureRate(m.totals.toolCalls, m.totals.toolFailures)
            const busiest = Math.max(1, ...m.byHarness.map((g) => g.spans), ...m.byModel.map((g) => g.spans))
            const rows = (groups: typeof m.byHarness, unknown: string): Ranked[] =>
              groups
                .toSorted((a, b) => b.spans - a.spans)
                .map((g) => ({
                  key: g.key,
                  label: g.key || unknown,
                  share: g.spans / busiest,
                  right: `${formatNumber(g.spans)} runs · ${formatPercent(failureRate(g.toolCalls, g.toolFailures))} failed`,
                }))
            return (
              <>
                <MetricRow label="Health" className="@4xl/main:grid-cols-4">
                  <MetricCell label="Spent" value={formatUsd(m.totals.costUsd)} hint={`${formatNumber(m.totals.spans)} runs`} />
                  <MetricCell label="Per conversation" value={formatUsd(m.totals.conversations > 0 ? m.totals.costUsd / m.totals.conversations : 0)} hint={`${formatNumber(m.totals.conversations)} ${m.totals.conversations === 1 ? "conversation" : "conversations"}`} />
                  <MetricCell label="Tool failures" value={formatPercent(rate)} hint={`${formatNumber(m.totals.toolFailures)}/${formatNumber(m.totals.toolCalls)} calls`} tone={rate >= 0.1 ? "text-warning" : undefined} />
                  <MetricCell label="Waiting on people" value={formatDuration(m.totals.waitSeconds)} hint={`${formatDuration(m.totals.seconds)} working`} tip="How long conversations waited for a person." />
                </MetricRow>
                {m.byHarness.length + m.byModel.length > 0 && (
                  <div className="grid gap-x-6 gap-y-4 pt-1 md:grid-cols-2">
                    {m.byHarness.length > 0 && (
                      <div className="space-y-1">
                        <p className="text-muted-foreground px-2 text-xs">Harness</p>
                        <RankedList label="Harness" rows={rows(m.byHarness, "Unknown")} />
                      </div>
                    )}
                    {m.byModel.length > 0 && (
                      <div className="space-y-1">
                        <p className="text-muted-foreground px-2 text-xs">Model</p>
                        <RankedList label="Model" rows={rows(m.byModel, "Unknown")} />
                      </div>
                    )}
                  </div>
                )}
              </>
            )
          }}
        </PanelState>
      </Tile>

      <div className="grid gap-4 @5xl/main:grid-cols-2">
        <Tile id="op-queue" title="Queue" meta={open.length > 0 ? formatNumber(open.length) : undefined}>
          {open.length === 0 ? (
            <EmptyLine icon={CheckCircle} tone="success">
              Nothing queued
            </EmptyLine>
          ) : (
            <ul className="divide-y">
              {open.slice(0, 6).map((r) => (
                <li key={r.id} className="flex items-center justify-between gap-3 py-2 text-sm first:pt-0 last:pb-0">
                  <Link to={landing(r.id)} className="line-clamp-1 font-medium hover:underline">
                    {plainTitle(r.title)}
                  </Link>
                  {stuck(r) ? (
                    <DotWord tone="danger">Stopped</DotWord>
                  ) : r.waitPaused ? (
                    <DotWord tone="neutral">Paused</DotWord>
                  ) : r.needsYou ? (
                    <DotWord tone="warn">Waiting</DotWord>
                  ) : r.building ? (
                    <DotWord tone="info" pulse>
                      Building
                    </DotWord>
                  ) : (
                    <DotWord tone="neutral">Queued</DotWord>
                  )}
                </li>
              ))}
            </ul>
          )}
        </Tile>

        <Tile id="op-failures" title="Failures">
          <PanelState page={metrics}>
            {(m) => {
              const failing = m.byRole.filter((g) => g.toolFailures > 0).toSorted((a, b) => b.toolFailures - a.toolFailures)
              return failing.length === 0 ? (
                <EmptyLine icon={CheckCircle} tone="success">
                  No failed tool calls
                </EmptyLine>
              ) : (
                <RankedList label="Failures by role" rows={failing.slice(0, 6).map((g) => ({ key: g.key, label: roleName(g.key), share: g.toolFailures / failing[0]!.toolFailures, right: formatNumber(g.toolFailures) }))} />
              )
            }}
          </PanelState>
        </Tile>
      </div>

      <PanelState page={metrics}>{(m) => <SloppinessTile id="op-sloppiness" title="Sloppiness" metrics={m.sloppiness} to={sloppiness} />}</PanelState>
    </div>
  )
}

function LeadPanels({ project }: { project: string }) {
  const metrics = useProjectMetrics(project, "30d")
  const board = useBoard(project)

  return (
    <div className="grid gap-4 @5xl/main:grid-cols-2">
      <Tile id="lead-time" title="Time by step" meta="30d">
        <PanelState page={metrics}>
          {(m) => {
            const longest = Math.max(1, ...m.phases.map((p) => p.seconds))
            return m.phases.length === 0 ? (
              <EmptyLine icon={CheckCircle}>No time recorded</EmptyLine>
            ) : (
              <RankedList label="Time by step" rows={m.phases.map((p) => ({ key: p.phase, label: stepLabel(p.phase), share: p.seconds / longest, right: formatDuration(p.seconds) }))} />
            )
          }}
        </PanelState>
      </Tile>

      <Tile id="lead-board" title="Board" to={projectPath(project, "board")}>
        <PanelState page={board}>
          {(b) => {
            const cards = b.columns.flatMap((c) => c.cards)
            const unassigned = b.columns.flatMap((c) => (c.id === "done" ? [] : c.cards)).filter((c) => c.assignee === "").length
            const shaky = b.columns.filter((c) => c.id === "implement" || c.id === "verify").flatMap((c) => c.cards).filter((c) => c.confidence <= 2).length
            const broken = cards.filter((c) => c.syncError).length
            return (
              <>
                <MetricRow label="Board" className="@4xl/main:grid-cols-4">
                  {b.columns.map((c) => (
                    <MetricCell key={c.id} label={c.name} value={formatNumber(c.cards.length)} />
                  ))}
                </MetricRow>
                {unassigned + shaky + broken > 0 && (
                  <div className="flex flex-wrap gap-x-4 gap-y-1">
                    {unassigned > 0 && <DotWord tone="warn">{formatNumber(unassigned)} unassigned</DotWord>}
                    {shaky > 0 && <DotWord tone="warn">{formatNumber(shaky)} low confidence</DotWord>}
                    {broken > 0 && <DotWord tone="warn">{formatNumber(broken)} not synced</DotWord>}
                  </div>
                )}
              </>
            )
          }}
        </PanelState>
      </Tile>
    </div>
  )
}

function ChecksPanels({ project, d }: { project: string; d: ProjectPage }) {
  const metrics = useProjectMetrics(project, "30d")

  return (
    <div className="grid gap-4 @5xl/main:grid-cols-2">
      <Tile id="checks-defects" title="Defects">
        <MetricRow label="Defects" className="-mb-4 grid-cols-3 border-b-0 [&>*]:border-b-0">
          <MetricCell label="Found" value={formatNumber(d.found)} />
          <MetricCell label="Escaped" value={formatNumber(d.escaped)} tip="Problems the checks missed." />
          <MetricCell label="Style" value={formatNumber(d.advisorySlop)} hint="findings" />
        </MetricRow>
      </Tile>

      <PanelState page={metrics}>
        {(m) => <SloppinessTile id="checks-code" title="Code quality" metrics={m.sloppiness.filter((x) => x.scope === "code")} to={`${projectPath(project, "analytics")}#sloppiness`} />}
      </PanelState>
    </div>
  )
}

/** The part of the factory view that depends on who is looking. */
export function FactoryProjectPanels({ layout, project, d }: { layout: FactoryLayout; project: string; d: ProjectPage }) {
  if (layout === "operator") return <OperatorPanels project={project} d={d} />
  if (layout === "lead") return <LeadPanels project={project} />
  return <ChecksPanels project={project} d={d} />
}
