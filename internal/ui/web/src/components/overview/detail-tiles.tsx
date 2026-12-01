import NumberFlow from "@number-flow/react"
import { ArrowRight, Brain, ChartBar, FlowArrow, Heartbeat, Pulse, Rows, Scales, ShieldWarning, WarningOctagon } from "@phosphor-icons/react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import type { MetricGroup, OverviewPage, TimelinePage, TimelineSpan } from "@/api/types"
import { ActivityLog } from "@/components/activity-log"
import { BarList } from "@/components/charts"
import { FactoryDiagram } from "@/components/factory-diagram"
import { FindingsList, LaneGrid, ModelUseTable } from "@/components/lane-grid"
import { Badge } from "@/components/optics/badge"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { toneClasses } from "@/components/status"
import { Meter, Tile } from "@/components/ui-kit"
import { FailingSpans, HealthTable, PanelState } from "@/components/views/factory-panels"
import { spendForecast } from "@/lib/client-view"
import { formatCost } from "@/lib/cost"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import { modelName, stageLabel, stageOf, stageTotals } from "@/lib/model-use"
import { conversationPath } from "@/lib/request-tabs"
import { stepInfo } from "@/lib/steps"
import type { Page } from "@/lib/use-page"
import { cn } from "@/lib/utils"

const tips = {
  grid: "Every part against every step. Hover an icon for the step and its result.",
  release: "Whether this can go live, and the checks behind it: problems caught before release, the bug bash and the choices the factory made for you.",
  cost: "Time and money this work has used so far.",
  findings: "Blocking problems found by the checks that are not fixed yet.",
  recent: "The latest things that happened on this conversation.",
  health: "How often each harness and model's tool calls failed on this conversation.",
  failures: "Runs where a tool call failed or the run ended in an error.",
  models: "Which AI model each step used and how hard it was asked to think (its reasoning level), with runs, tokens, time and cost. Steps done by a script, with no model, show Script. A default effort is the harness's own level when the factory set none.",
  map: "The live map of every part and step. Drag to pan, click any node to inspect, or open the full map under Evidence.",
}

const releaseText: Record<OverviewPage["release"]["state"], string> = {
  none: "Nothing to release yet",
  red: "Not ready to release",
  green: "Ready to release",
  delivered: "Released",
}

function Jump({ to, children }: { to: string; children: string }) {
  return (
    <Link to={to} className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 inline-flex items-center gap-1 rounded text-xs outline-none focus-visible:ring-2">
      {children} <ArrowRight className="size-3" aria-hidden />
    </Link>
  )
}

function Fact({ label, to, tip, children }: { label: string; to?: string; tip?: ReactNode; children: ReactNode }) {
  return (
    <div className="grid gap-1">
      <dt className="text-muted-foreground flex items-center justify-between gap-2 text-xs">
        {label}
        {to && <Jump to={to}>Open</Jump>}
      </dt>
      {tip ? (
        <Tooltip>
          <TooltipTrigger render={<dd tabIndex={0} className="focus-visible:ring-ring/50 w-fit cursor-help rounded text-sm outline-none focus-visible:ring-2" />}>{children}</TooltipTrigger>
          <TooltipContent className="w-80">{tip}</TooltipContent>
        </Tooltip>
      ) : (
        <dd className="text-sm">{children}</dd>
      )}
    </div>
  )
}

export function PartsByStep({ d }: { d: OverviewPage }) {
  return (
    <Tile id="grid" info={tips.grid} title="Parts by step" icon={<Rows aria-hidden />}>
      <LaneGrid steps={d.steps} lanes={d.lanes} owners={d.owners} />
    </Tile>
  )
}

/** Release readiness and the checks behind it, in one place. */
export function ReleaseTile({ id, d, detailed }: { id: string; d: OverviewPage; detailed: boolean }) {
  const gate = d.release.state === "red" ? toneClasses.warn : d.release.state === "none" ? toneClasses.neutral : toneClasses.success
  const bb = d.bugbash
  const rate = d.quality.catchRate
  return (
    <Tile id="release" info={tips.release} title="Release and checks" icon={<Scales aria-hidden />} action={<Jump to={conversationPath(id, "signoff", detailed)}>Sign-off</Jump>}>
      <div className="space-y-1.5">
        <p className="flex items-center gap-2 text-sm font-medium">
          <span aria-hidden className={cn("size-2.5 rounded-full", gate.dot)} />
          {releaseText[d.release.state]}
          {d.release.standing && <span className="text-muted-foreground font-normal">· {d.release.standing}</span>}
        </p>
        {d.release.reasons.length > 0 && (
          <ul className="text-muted-foreground list-disc space-y-0.5 pl-5 text-xs">
            {d.release.reasons.map((r) => (
              <li key={r} className="text-pretty">
                {r}
              </li>
            ))}
          </ul>
        )}
      </div>
      <dl className="mt-auto grid gap-4 border-t pt-3 sm:grid-cols-3">
        <Fact label="Problems caught before release" to={conversationPath(id, "signoff?section=quality", detailed)}>
          <span className="text-xl font-semibold tabular-nums">{rate === null ? "–" : `${Math.round(rate * 100)}%`}</span>
          <span className="text-muted-foreground ml-1.5 text-xs tabular-nums">
            {formatNumber(d.quality.found)} found, {formatNumber(d.quality.escaped)} got through
          </span>
        </Fact>
        <Fact label="Bug bash" to={conversationPath(id, "signoff?section=bugbash", detailed)}>
          {bb ? (
            <>
              <span className="text-xl font-semibold tabular-nums">
                <NumberFlow value={bb.tried} locales="en-US" />
              </span>
              <span className="text-muted-foreground ml-1.5 text-xs tabular-nums">
                of {formatNumber(bb.total)} steps · {formatNumber(bb.pass)} pass, {formatNumber(bb.fail)} fail
              </span>
              <Meter value={bb.tried} max={Math.max(1, bb.total)} tone={bb.fail > 0 ? "bg-danger" : "bg-success"} className="mt-1.5 h-1.5" />
            </>
          ) : (
            <span className="text-muted-foreground">No bug bash yet.</span>
          )}
        </Fact>
        <Fact label="Chosen for you" to={conversationPath(id, "evidence/decisions", detailed)}>
          <span className="text-xl font-semibold tabular-nums">{formatNumber(d.decisions.chosen)}</span>
          <span className="text-muted-foreground ml-1.5 text-xs tabular-nums">of {formatNumber(d.decisions.total)} decisions</span>
        </Fact>
      </dl>
      {d.outcomes.advisorySlopCount > 0 && (
        <p className="text-muted-foreground flex items-center gap-2 text-xs">
          Advisory findings
          <Badge variant="outline" className="tabular-nums">
            {formatNumber(d.outcomes.advisorySlopCount)}
          </Badge>
        </p>
      )}
      {d.authorship && <p className="text-muted-foreground text-xs">{d.authorship}</p>}
    </Tile>
  )
}

/** A sentence on what a number is, then its breakdown as label and value rows. */
function Explain({ title, what, rows }: { title?: string; what: string; rows?: [string, string][] }) {
  return (
    <>
      {title && <p className="font-medium">{title}</p>}
      <p className="text-pretty">{what}</p>
      {rows && (
        <dl className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-0.5 tabular-nums">
          {rows.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-muted-foreground">{k}</dt>
              <dd className="text-right font-medium">{v}</dd>
            </div>
          ))}
        </dl>
      )}
    </>
  )
}

/** Cost and time. Roles and tokens are for the people who run the factory. Every figure says what it counts and how
 * it splits between the work before the build and the build itself. */
export function CostTile({ d, ops }: { d: OverviewPage; ops: boolean }) {
  const forecast = spendForecast(d.spend, d.outcomes.tasksReady, d.outcomes.tasksTotal, d.costSource !== "unreported")
  const stages = stageTotals(d.roles)
  const money = (usd: number) => formatCost(usd, d.costSource)
  const costRows: [string, string][] = [
    [stageLabel.before, money(stages.before.usd)],
    [stageLabel.build, money(stages.build.usd)],
    ["Total", money(d.spend.usd)],
  ]
  if (forecast) costRows.push(["Expected when every part is done", `about ${formatUsd(forecast.expected)}`])
  const roleSpend = d.roles
    .map((r) => {
      const stage = stageOf(r.role)
      return {
        label: stepInfo(r.role).label,
        value: r.tokens,
        tone: "bg-info",
        hint: stage === "before" ? stageLabel.before : undefined,
        tip: (
          <Explain
            title={stepInfo(r.role).label}
            what={stepInfo(r.role).description}
            rows={[
              ["Stage", stageLabel[stage]],
              ["Runs", formatNumber(r.runs)],
              ["Tokens", formatNumber(r.tokens)],
              ["Cost", money(r.usd)],
              ["Time, runs added up", formatDuration(r.seconds)],
              ...r.models.filter((m) => m.tokens > 0).map((m): [string, string] => [modelName(m), `${formatNumber(m.tokens)} tokens`]),
            ]}
          />
        ),
      }
    })
    .filter((r) => r.value > 0)
    .sort((a, b) => b.value - a.value)
  return (
    <Tile id="cost" info={tips.cost} title="Time and cost" icon={<ChartBar aria-hidden />}>
      <dl className="grid grid-cols-2 gap-x-4 gap-y-3 tabular-nums">
        <Fact
          label="Cost"
          tip={
            <Explain
              what={
                d.costSource === "unreported"
                  ? "The tools that did this work do not report what it cost."
                  : "What the AI models cost, priced from the tokens every run used, including the planning done before anything was built."
              }
              rows={costRows}
            />
          }
        >
          <span className="text-xl font-semibold">{formatCost(d.spend.usd, d.costSource)}</span>
          {forecast && <span className="text-muted-foreground ml-1.5 text-xs">of about {formatUsd(forecast.expected)}</span>}
        </Fact>
        <Fact
          label="Work time"
          tip={
            <Explain
              what="How long at least one run was working. Runs that overlap, such as parts built side by side, count once. Time spent waiting for you is not counted."
              rows={[
                [`${stageLabel.before}, runs added up`, formatDuration(stages.before.seconds)],
                [`${stageLabel.build}, runs added up`, formatDuration(stages.build.seconds)],
                ["Work time", formatDuration(d.spend.seconds)],
              ]}
            />
          }
        >
          <span className="text-xl font-semibold">{formatDuration(d.spend.seconds)}</span>
        </Fact>
        {ops && (
          <>
            <Fact
              label="Tokens used"
              tip={
                <Explain
                  what="Text the models read and wrote, including text read again from their cache or saved to it. A token is roughly a short word."
                  rows={[
                    [stageLabel.before, formatNumber(stages.before.tokens)],
                    [stageLabel.build, formatNumber(stages.build.tokens)],
                    ["Total", formatNumber(d.spend.tokens)],
                  ]}
                />
              }
            >
              <span className="text-xl font-semibold">{formatNumber(d.spend.tokens)}</span>
            </Fact>
            <Fact
              label="Extra tries used"
              tip={<Explain what="Tries spent after a check found a blocking problem, each one another attempt at the same part. Tries the factory gives for free are not counted." rows={[["Extra tries used", formatNumber(d.extraTries)]]} />}
            >
              <span className="text-xl font-semibold">{formatNumber(d.extraTries)}</span>
            </Fact>
          </>
        )}
      </dl>
      {d.costSource === "unreported" && <p className="text-muted-foreground text-xs">The tools that did this work do not report what it cost.</p>}
      {ops && <BarList rows={roleSpend} empty="No spend yet." />}
    </Tile>
  )
}

export function FindingsTile({ id, d, detailed }: { id: string; d: OverviewPage; detailed: boolean }) {
  return (
    <Tile id="findings" info={tips.findings} title="Open blocking findings" icon={<ShieldWarning aria-hidden />} action={<Jump to={conversationPath(id, "evidence/factory", detailed)}>Details</Jump>}>
      <FindingsList findings={d.openFindings.slice(0, 4)} />
      {d.openFindings.length > 4 && <p className="text-muted-foreground text-xs">and {formatNumber(d.openFindings.length - 4)} more</p>}
    </Tile>
  )
}

export function ActivityTile({ id, d, detailed }: { id: string; d: OverviewPage; detailed: boolean }) {
  return (
    <Tile id="recent" info={tips.recent} title="Recent activity" icon={<Pulse aria-hidden />} action={<Jump to={conversationPath(id, "evidence/logs", detailed)}>All activity</Jump>}>
      {d.recent.length === 0 ? <p className="text-muted-foreground text-sm">Nothing has happened yet.</p> : <ActivityLog events={d.recent} filters={false} pageSize={8} />}
    </Tile>
  )
}

export function groupSpans(spans: TimelineSpan[], key: (s: TimelineSpan) => string, now: number): MetricGroup[] {
  const by: Record<string, MetricGroup> = {}
  for (const s of spans) {
    const k = key(s)
    const g = (by[k] ??= { key: k, spans: 0, seconds: 0, tokens: 0, costUsd: 0, toolCalls: 0, toolFailures: 0 })
    g.spans++
    g.seconds += Math.max(0, ((s.endMs ?? now) - s.startMs) / 1000)
    g.tokens += s.tokensIn + s.tokensOut
    g.costUsd += s.costUsd
    g.toolCalls += s.toolCalls
    g.toolFailures += s.toolFailures
  }
  return Object.values(by)
}

/** Runs where a tool call failed. Shown on its own, above the fold, only when there is something to look at. */
export function FailingRunsTile({ timeline }: { timeline: Page<TimelinePage> }) {
  return (
    <Tile id="conv-failures" info={tips.failures} title="Failing runs" icon={<WarningOctagon aria-hidden />}>
      <PanelState page={timeline}>{(t) => <FailingSpans spans={t.spans} none="No failed runs or tool calls." />}</PanelState>
    </Tile>
  )
}

export function HealthTile({ timeline }: { timeline: Page<TimelinePage> }) {
  const now = Date.now()
  return (
    <Tile id="conv-op-health" info={tips.health} title="Harness and model health" icon={<Heartbeat aria-hidden />}>
      <PanelState page={timeline}>
        {(t) => (
          <div className="space-y-5">
            <HealthTable compact groups={groupSpans(t.spans, (s) => s.harness, now)} label="Harness" empty="No agent runs recorded yet." />
            <HealthTable compact groups={groupSpans(t.spans, (s) => (s.model ? `${s.harness}/${s.model}` : s.harness), now)} label="Model" empty="No model runs recorded yet." />
          </div>
        )}
      </PanelState>
    </Tile>
  )
}

export function ModelsTile({ id, d, detailed }: { id: string; d: OverviewPage; detailed: boolean }) {
  return (
    <Tile id="models" info={tips.models} title="Models and reasoning" icon={<Brain aria-hidden />} action={<Jump to={conversationPath(id, "evidence/factory", detailed)}>Inside the factory</Jump>}>
      <ModelUseTable roles={d.roles} />
    </Tile>
  )
}

/** The live map of parts and steps, for the people who run the factory. */
export function MapTile({ id, detailed, onSeqAdvance }: { id: string; detailed: boolean; onSeqAdvance: () => void }) {
  return (
    <Tile id="flow" info={tips.map} title="Live map" icon={<FlowArrow aria-hidden />} action={<Jump to={conversationPath(id, "evidence/factory", detailed)}>Open full map</Jump>}>
      <FactoryDiagram id={id} detailed={false} variant="preview" onSeqAdvance={onSeqAdvance} />
    </Tile>
  )
}
