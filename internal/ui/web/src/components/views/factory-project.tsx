import { Bug, CheckCircle, Gauge as GaugeIcon, Heartbeat, Kanban, ListChecks, Queue, ShieldWarning, Signpost, WarningOctagon, XCircle } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import type { ProjectPage } from "@/api/types"
import { BarList } from "@/components/charts"
import { Chips, Meter, StatTile, Tile } from "@/components/ui-kit"
import { BoardSummary, HealthTable, PanelState, SloppinessPointer, failureRate, roleName } from "@/components/views/factory-panels"
import { useBoard, useProjectMetrics, type MetricsRange } from "@/components/views/use-view-data"
import { nextMilestone } from "@/lib/client-view"
import { formatDuration, formatNumber, formatPercent, formatUsd } from "@/lib/format"
import { nowTone } from "@/components/status"
import type { FactoryLayout } from "@/lib/persona"
import { stepLabel } from "@/lib/steps"
import { plainTitle } from "@/lib/text"
import { projectPath } from "@/pages/project/shared"

const tips = {
  health: "How often each agent harness and model's tool calls failed on this project in the chosen window. Spend and model share are on the Analytics page.",
  burn: "What the factory spent on this project in the window. The all-time split is on the Analytics page.",
  queue: "Conversations that are not finished, with what each one is doing now.",
  failures: "Tool calls that failed, by role, and conversations that stopped on their own.",
  sloppiness: "Quality measures that went past their limit in the window. Each one is a place to improve the factory.",
  lanes: "Open conversations that stopped on their own or wait for a person. Progress for every conversation is in the list below.",
  drift: "Planned milestones against what is done, and where the time went by phase.",
  board: "A summary of the project's board.",
  checks: "The checks run on the staged work, and which of them fail.",
  defects: "Problems the checks found before release and the ones that got through.",
  code: "Code quality measures that went past their limit in the window.",
}

const ranges = [
  { value: "7d", label: "7 days" },
  { value: "30d", label: "30 days" },
  { value: "90d", label: "90 days" },
] satisfies { value: MetricsRange; label: string }[]

function RangePicker({ value, onChange }: { value: MetricsRange; onChange: (r: MetricsRange) => void }) {
  return <Chips label="Time window" value={value} onChange={(v) => onChange(v as MetricsRange)} options={ranges} />
}

type Request = ProjectPage["requests"][number]

const unfinished = (d: ProjectPage): Request[] => d.requests.filter((r) => !r.state.startsWith("done"))
const stuck = (r: Request) => nowTone(r.now ?? "") === "danger"

function OperatorPanels({ project, d }: { project: string; d: ProjectPage }) {
  const [range, setRange] = useState<MetricsRange>("30d")
  const metrics = useProjectMetrics(project, range)
  const open = unfinished(d)
  const waitingList = open.filter((r) => r.needsYou || stuck(r))

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-muted-foreground text-sm">Factory health for this project</p>
        <RangePicker value={range} onChange={setRange} />
      </div>

      <PanelState page={metrics}>
        {(m) => (
          <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
            <StatTile label="Spent" info={tips.burn} text={formatUsd(m.totals.costUsd)} hint={`${formatNumber(m.totals.conversations)} conversations, ${formatNumber(m.totals.spans)} runs`} compact />
            <StatTile label="Per conversation" info={tips.burn} text={formatUsd(m.totals.conversations > 0 ? m.totals.costUsd / m.totals.conversations : 0)} hint="Average cost in this window" compact />
            <StatTile label="Tool failures" info={tips.failures} text={formatPercent(failureRate(m.totals.toolCalls, m.totals.toolFailures))} hint={`${formatNumber(m.totals.toolFailures)} of ${formatNumber(m.totals.toolCalls)} calls`} compact />
            <StatTile label="Waiting on people" info={tips.queue} seconds={m.totals.waitSeconds} hint={`${formatDuration(m.totals.seconds)} of agent work`} compact />
          </div>
        )}
      </PanelState>

      <div className="grid gap-4 xl:grid-cols-2">
        <Tile id="op-health" info={tips.health} title="Harness and model health" icon={<Heartbeat aria-hidden />}>
          <PanelState page={metrics}>
            {(m) => (
              <div className="space-y-5">
                <HealthTable compact groups={m.byHarness} label="Harness" empty="No agent runs recorded in this window." />
                <HealthTable compact groups={m.byModel} label="Model" empty="No model runs recorded in this window." />
              </div>
            )}
          </PanelState>
        </Tile>

        <Tile id="op-queue" info={tips.queue} title="Queue" icon={<Queue aria-hidden />}>
          <p className="text-muted-foreground text-sm tabular-nums">
            {formatNumber(d.active.conversations)} open, {formatNumber(d.active.building)} building, {formatNumber(d.active.needsYou)} waiting for a person, {formatNumber(d.active.approvals)} {d.active.approvals === 1 ? "approval" : "approvals"}
          </p>
          {open.length === 0 ? (
            <p className="text-muted-foreground text-sm">Nothing is queued.</p>
          ) : (
            <ul className="divide-y">
              {open.slice(0, 6).map((r) => (
                <li key={r.id} className="flex items-center justify-between gap-3 py-2 text-sm first:pt-0 last:pb-0">
                  <Link to={`/c/${r.id}`} className="line-clamp-1 font-medium hover:underline">
                    {plainTitle(r.title)}
                  </Link>
                  <span className="text-muted-foreground line-clamp-1 shrink-0 text-xs">{r.building ? "Building" : r.needsYou ? "Waiting for a person" : "Queued"}</span>
                </li>
              ))}
            </ul>
          )}
        </Tile>

        <Tile id="op-failures" info={tips.failures} title="Failures" icon={<WarningOctagon aria-hidden />}>
          <PanelState page={metrics}>
            {(m) => {
              const failing = m.byRole.filter((g) => g.toolFailures > 0).sort((a, b) => b.toolFailures - a.toolFailures)
              return (
                <div className="space-y-3">
                  {waitingList.filter(stuck).map((r) => (
                    <p key={r.id} className="text-danger flex items-center gap-2 text-sm">
                      <XCircle className="size-4 shrink-0" weight="fill" aria-hidden />
                      <Link to={`/c/${r.id}`} className="hover:underline">{plainTitle(r.title)}</Link> stopped on its own.
                    </p>
                  ))}
                  {failing.length === 0 ? (
                    <p className="text-muted-foreground flex items-center gap-2 text-sm">
                      <CheckCircle className="size-4 text-emerald-500" weight="fill" aria-hidden /> No failed tool calls in this window.
                    </p>
                  ) : (
                    <BarList rows={failing.slice(0, 6).map((g) => ({ label: roleName(g.key), value: g.toolFailures, tone: "bg-red-500" }))} empty="" />
                  )}
                </div>
              )
            }}
          </PanelState>
        </Tile>

        <Tile id="op-sloppiness" info={tips.sloppiness} title="Sloppiness alerts" icon={<ShieldWarning aria-hidden />} className="xl:col-span-2">
          <PanelState page={metrics}>{(m) => <SloppinessPointer metrics={m.sloppiness} to={`${projectPath(project, "analytics")}#sloppiness`} />}</PanelState>
        </Tile>
      </div>
    </div>
  )
}

function LeadPanels({ project, d }: { project: string; d: ProjectPage }) {
  const metrics = useProjectMetrics(project, "30d")
  const board = useBoard(project)
  const blocked = unfinished(d).filter((r) => r.needsYou || stuck(r))
  const milestone = nextMilestone(d, Date.now() / 1000)

  return (
    <div className="grid gap-4 xl:grid-cols-2">
      <Tile id="lead-blockers" info={tips.lanes} title="Blockers" icon={<Signpost aria-hidden />}>
        {blocked.length === 0 ? (
          <p className="text-muted-foreground flex items-center gap-2 text-sm">
            <CheckCircle className="size-4 text-emerald-500" weight="fill" aria-hidden /> Nothing is blocked. Every open conversation is moving.
          </p>
        ) : (
          <ul className="divide-y">
            {blocked.map((r) => (
              <li key={r.id} className="space-y-1 py-2.5 first:pt-0 last:pb-0">
                <Link to={`/c/${r.id}`} className="line-clamp-1 text-sm font-medium hover:underline">
                  {plainTitle(r.title)}
                </Link>
                <p className={stuck(r) ? "text-danger text-xs" : "text-xs text-amber-700 dark:text-amber-300"}>
                  {stuck(r) ? "Stopped: " : "Waiting: "}
                  {r.now || "needs a person"}
                </p>
              </li>
            ))}
          </ul>
        )}
      </Tile>

      <Tile id="lead-drift" info={tips.drift} title="Plan drift" icon={<GaugeIcon aria-hidden />}>
        <p className="text-muted-foreground text-sm tabular-nums">
          {formatNumber(d.tasksReady)} of {formatNumber(d.tasksTotal)} planned tasks are done
          {milestone ? `. ${milestone.name} is ${milestone.done} of ${milestone.total}${milestone.etaDays !== null ? `, about ${milestone.etaDays} days away at this pace` : ""}.` : "."}
        </p>
        {d.milestones.length > 0 && (
          <ul className="space-y-2">
            {d.milestones.map((m) => (
              <li key={m.name} className="space-y-1">
                <div className="flex items-center justify-between text-xs tabular-nums">
                  <span className="font-medium">{m.name}</span>
                  <span className="text-muted-foreground">{m.tasksDone} of {m.tasksTotal} done{m.tasksBlocked > 0 ? `, ${m.tasksBlocked} blocked` : ""}</span>
                </div>
                <Meter value={m.tasksDone} max={Math.max(1, m.tasksTotal)} tone={m.tasksBlocked > 0 ? "bg-amber-500" : "bg-violet-500"} />
              </li>
            ))}
          </ul>
        )}
        <PanelState page={metrics}>
          {(m) => (
            <div className="space-y-2 border-t pt-3">
              <p className="text-sm font-medium">Where the time went</p>
              <BarList rows={m.phases.map((p) => ({ label: stepLabel(p.phase), value: p.seconds, tone: "bg-blue-500" }))} format={formatDuration} empty="No time recorded in the last 30 days." />
            </div>
          )}
        </PanelState>
      </Tile>

      <Tile id="lead-board" info={tips.board} title="Board" icon={<Kanban aria-hidden />}>
        <PanelState page={board}>{(b) => <BoardSummary board={b} boardPath={projectPath(project, "board")} />}</PanelState>
      </Tile>
    </div>
  )
}

function ChecksPanels({ project, d }: { project: string; d: ProjectPage }) {
  const metrics = useProjectMetrics(project, "30d")
  const checks = [...d.release.checks].sort((a, b) => Number(a.verdict === "pass") - Number(b.verdict === "pass"))
  const failing = checks.filter((c) => c.verdict !== "pass")

  return (
    <div className="grid gap-4 xl:grid-cols-2">
      <Tile id="checks-list" info={tips.checks} title="Checks on the staged work" icon={<ListChecks aria-hidden />}>
        {checks.length === 0 ? (
          <p className="text-muted-foreground text-sm">No checks have run on staged work yet.</p>
        ) : (
          <>
            <p className="text-muted-foreground text-sm tabular-nums">
              {failing.length === 0 ? "Every check passes." : `${formatNumber(failing.length)} of ${formatNumber(checks.length)} failing.`}
            </p>
            <ul className="divide-y">
              {checks.map((c) => (
                <li key={c.name} className="flex items-center justify-between gap-3 py-2 text-sm first:pt-0 last:pb-0">
                  <span className="font-mono text-xs">{c.name}</span>
                  <span className={c.verdict === "pass" ? "flex items-center gap-1.5 text-emerald-600 dark:text-emerald-400" : "text-danger flex items-center gap-1.5"}>
                    {c.verdict === "pass" ? <CheckCircle className="size-4" weight="fill" aria-hidden /> : <XCircle className="size-4" weight="fill" aria-hidden />}
                    {c.verdict}
                  </span>
                </li>
              ))}
            </ul>
            {failing.length > 0 && d.release.reasons.slice(0, 3).map((r) => (
              <p key={r} className="text-muted-foreground text-xs text-pretty">{r}</p>
            ))}
          </>
        )}
      </Tile>

      <div className="space-y-4">
        <Tile id="checks-defects" info={tips.defects} title="Bugs found and missed" icon={<Bug aria-hidden />}>
          <div className="grid grid-cols-3 divide-x rounded-lg border py-2.5 text-center text-xs tabular-nums">
            <div className="px-2"><p className="text-muted-foreground">Found</p><p className="mt-0.5 text-base font-semibold">{formatNumber(d.found)}</p></div>
            <div className="px-2"><p className="text-muted-foreground">Escaped</p><p className="mt-0.5 text-base font-semibold">{formatNumber(d.escaped)}</p></div>
            <div className="px-2"><p className="text-muted-foreground">Style findings</p><p className="mt-0.5 text-base font-semibold">{formatNumber(d.advisorySlop)}</p></div>
          </div>
          <p className="text-muted-foreground text-xs">Bug bash runs inside each conversation: open one to see its steps and results.</p>
        </Tile>

        <Tile id="checks-code" info={tips.code} title="Code quality alerts" icon={<ShieldWarning aria-hidden />}>
          <PanelState page={metrics}>
            {(m) => <SloppinessPointer metrics={m.sloppiness.filter((x) => x.scope === "code")} to={`${projectPath(project, "analytics")}#sloppiness`} />}
          </PanelState>
        </Tile>
      </div>
    </div>
  )
}

/** The part of the factory view that depends on who is looking. */
export function FactoryProjectPanels({ layout, project, d }: { layout: FactoryLayout; project: string; d: ProjectPage }) {
  if (layout === "operator") return <OperatorPanels project={project} d={d} />
  if (layout === "lead") return <LeadPanels project={project} d={d} />
  return <ChecksPanels project={project} d={d} />
}
