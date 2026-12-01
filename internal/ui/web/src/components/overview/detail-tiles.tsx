import { CheckCircle, WarningCircle } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { MetricGroup, OverviewPage, TimelinePage, TimelineSpan } from "@/api/types"
import { ActivityLog } from "@/components/activity-log"
import { FactoryDiagram } from "@/components/factory-diagram"
import { FindingsList, isMerged, LaneGrid, ModelUseTable } from "@/components/lane-grid"
import { barTone, RankRow } from "@/components/rank-row"
import { toneClasses, type Tone } from "@/components/status"
import { plainReasons } from "@/components/signoff/verdict"
import { StepLabel } from "@/components/step-name"
import { MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { failingSpans, failureRate } from "@/components/views/factory-panels"
import { formatNumber, formatPercent } from "@/lib/format"
import { failedExit } from "@/lib/gantt"
import { ownerOf } from "@/lib/owners"
import { conversationPath } from "@/lib/request-tabs"
import { stepLabel } from "@/lib/steps"
import type { Page } from "@/lib/use-page"
import { cn } from "@/lib/utils"

const plural = (n: number, one: string, many = `${one}s`) => `${formatNumber(n)} ${n === 1 ? one : many}`

/** Every part against the conversation's steps, ending in the goal; the header counts the parts merged so far. */
export function PartsTile({ d }: { d: OverviewPage }) {
  const ready = d.lanes.filter(isMerged).length
  const meta = [`${formatNumber(ready)}/${formatNumber(d.lanes.length)} merged`, d.extraTries > 0 ? plural(d.extraTries, "extra try", "extra tries") : ""].filter(Boolean).join(" · ")
  return (
    <Tile id="grid" title="Parts" meta={meta}>
      <LaneGrid steps={d.steps} lanes={d.lanes} />
    </Tile>
  )
}

const release: Record<OverviewPage["release"]["state"], { word: string; tone: Tone }> = {
  none: { word: "Nothing to release yet", tone: "neutral" },
  red: { word: "Not ready", tone: "warn" },
  green: { word: "Ready to release", tone: "success" },
  delivered: { word: "Released", tone: "success" },
}

const sentence = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

/** Whether this can go live, then the four numbers behind it, each opening its own page. */
export function ReleaseTile({ id, d, detailed }: { id: string; d: OverviewPage; detailed: boolean }) {
  const look = release[d.release.state]
  const word = d.release.state === "red" && d.release.standing ? sentence(d.release.standing) : look.word
  const reasons = d.release.state === "red" ? plainReasons(d.release.reasons, id) : []
  const o = d.outcomes
  const bb = d.bugbash
  const rate = d.quality.catchRate
  const page = (p: string) => conversationPath(id, p, detailed)
  return (
    <Tile id="release" title="Release" to={page("signoff")}>
      <div className="space-y-1">
        <p className="flex items-center gap-2 text-sm font-medium">
          <span aria-hidden className={cn("size-2 rounded-full", toneClasses[look.tone].dot)} />
          {word}
        </p>
        {reasons.length > 0 && (
          <ul className="text-muted-foreground space-y-0.5 pl-4 text-xs">
            {reasons.map((r) => (
              <li key={r} className="text-pretty">
                {r}
              </li>
            ))}
          </ul>
        )}
      </div>
      <MetricRow label="Release checks" className="mt-auto -mb-4 border-b-0 @4xl/main:grid-cols-4 [&>*]:border-b-0">
        <MetricCell
          label="Requirements"
          value={o.criteriaTotal > 0 ? `${formatNumber(o.criteriaMet)}/${formatNumber(o.criteriaTotal)}` : "–"}
          hint={o.criteriaTotal > 0 && o.criteriaMet === o.criteriaTotal ? "All met" : o.criteriaTotal > 0 ? `${formatNumber(o.criteriaTotal - o.criteriaMet)} open` : "None written"}
          to={page("signoff?section=checks")}
        />
        <MetricCell
          label="Caught"
          value={rate === null ? "–" : `${Math.round(rate * 100)}%`}
          hint={`${formatNumber(d.quality.found)} found, ${formatNumber(d.quality.escaped)} got through`}
          tone={d.quality.escaped > 0 ? toneClasses.warn.text : undefined}
          to={page("signoff?section=quality")}
        />
        <MetricCell
          label="Bug bash"
          value={bb ? `${formatNumber(bb.tried)}/${formatNumber(bb.total)}` : "–"}
          hint={bb ? (bb.fail > 0 ? `${formatNumber(bb.fail)} failed` : bb.tried === 0 ? "Not started" : `${formatNumber(bb.pass)} passed`) : "None yet"}
          tone={bb && bb.fail > 0 ? toneClasses.danger.text : undefined}
          to={page("signoff?section=bugbash")}
        />
        <MetricCell
          label="Chosen for you"
          value={`${formatNumber(d.decisions.chosen)}/${formatNumber(d.decisions.total)}`}
          hint="decisions"
          to={page("evidence/decisions")}
        />
      </MetricRow>
    </Tile>
  )
}

/** Problems the checks found that are still open. Only blocking ones are here: they hold the part back until fixed. */
export function BlockersTile({ id, d, detailed }: { id: string; d: OverviewPage; detailed: boolean }) {
  const blocking = d.openFindings.filter((f) => f.severity === "blocking")
  const advisory = d.outcomes.advisorySlopCount
  return (
    <Tile id="findings" title="Blockers" meta={formatNumber(blocking.length)} to={conversationPath(id, "evidence/factory", detailed)}>
      <FindingsList findings={blocking.slice(0, 4)} empty="Nothing is blocking." />
      {(blocking.length > 4 || advisory > 0) && (
        <p className="text-muted-foreground text-xs">
          {[blocking.length > 4 ? `${formatNumber(blocking.length - 4)} more` : "", advisory > 0 ? `${plural(advisory, "advisory finding")}, not blocking` : ""].filter(Boolean).join(" · ")}
        </p>
      )}
    </Tile>
  )
}

export function ActivityTile({ id, d, detailed }: { id: string; d: OverviewPage; detailed: boolean }) {
  return (
    <Tile id="recent" title="Activity" to={conversationPath(id, "evidence/logs", detailed)}>
      {d.recent.length === 0 ? <p className="text-muted-foreground text-sm">Nothing yet.</p> : <ActivityLog events={d.recent} filters={false} pageSize={8} />}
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
    g.tokens += s.tokensIn + s.tokensOut + s.cacheRead + s.cacheWrite
    g.costUsd += s.costUsd
    g.toolCalls += s.toolCalls
    g.toolFailures += s.toolFailures
  }
  return Object.values(by)
}

/** Amber from one failed call in ten; tool errors slow the work down, they do not stop it. */
const slowsWork = (rate: number) => rate >= 0.1

const worstRunsShown = 3

/** How often the agents' tool calls failed: the totals, the steps ranked by failed calls with their failure rate as the bar,
 * then the few runs to read first. A failed tool call is one the agent saw fail and usually retried; a run that ended in
 * an error is the one to read. The full list of runs is in Evidence. */
export function ToolErrorsTile({ id, detailed, timeline }: { id: string; detailed: boolean; timeline: Page<TimelinePage> }) {
  const t = timeline.data
  if (!t) return null
  const now = t.endMs ?? Date.now()
  const calls = t.totals.toolCalls
  const failed = t.totals.toolFailures
  const rate = failureRate(calls, failed)
  const ranked = groupSpans(t.spans, (s) => s.role, now)
    .filter((g) => g.toolFailures > 0)
    .sort((a, b) => b.toolFailures - a.toolFailures || failureRate(b.toolCalls, b.toolFailures) - failureRate(a.toolCalls, a.toolFailures))
  const worst = ranked[0]
  const highest = Math.max(...ranked.map((g) => failureRate(g.toolCalls, g.toolFailures)))
  const ended = new Set(t.spans.filter((s) => failedExit(s) || s.error !== ""))
  const runs = [...ended, ...failingSpans(t.spans).filter((s) => !ended.has(s)).toSorted((a, b) => b.toolFailures - a.toolFailures)]
  const to = conversationPath(id, "evidence/factory", detailed)
  return (
    <Tile id="tool-errors" title="Tool errors" to={to}>
      {failed === 0 && ended.size === 0 ? (
        <p className="text-muted-foreground flex items-center gap-2 text-sm">
          <CheckCircle className="text-success size-4" weight="fill" aria-hidden /> No tool call failed.
        </p>
      ) : (
        <>
          <MetricRow label="Tool errors">
            <MetricCell label="Failed calls" value={formatNumber(failed)} hint={`of ${formatNumber(calls)}`} tone={slowsWork(rate) ? toneClasses.warn.text : undefined} />
            <MetricCell
              label="Failure rate"
              value={formatPercent(rate)}
              tone={slowsWork(rate) ? toneClasses.warn.text : undefined}
              tip="Failed tool calls as a share of all of them. The agent saw each failure and usually tried again."
            />
            <MetricCell label="Worst step" value={worst ? stepLabel(worst.key) : "–"} hint={worst ? `${formatNumber(worst.toolFailures)} failed` : undefined} tone="truncate" />
          </MetricRow>
          {ranked.length > 0 && (
            <div>
              <h3 className="text-muted-foreground mb-1 text-xs font-medium">By step</h3>
              <ul className="-mx-2 flex flex-col">
                {ranked.map((g) => {
                  const r = failureRate(g.toolCalls, g.toolFailures)
                  return (
                    <RankRow
                      key={g.key}
                      label={
                        <>
                          <span aria-hidden className={cn("size-2 shrink-0 rounded-full", ownerOf(g.key).bg)} />
                          {g.key ? <StepLabel id={g.key} /> : "Unknown"}
                        </>
                      }
                      extra={
                        <span className="text-muted-foreground text-xs">
                          {formatNumber(g.toolFailures)}/{formatNumber(g.toolCalls)}
                        </span>
                      }
                      value={<span className={slowsWork(r) ? toneClasses.warn.text : "text-muted-foreground"}>{formatPercent(r)}</span>}
                      width={highest > 0 ? (r / highest) * 100 : 0}
                      segments={[{ weight: 1, className: slowsWork(r) ? barTone.failed : barTone.share }]}
                    />
                  )
                })}
              </ul>
            </div>
          )}
          {runs.length > 0 && (
            <div>
              <h3 className="text-muted-foreground mb-1 text-xs font-medium">Worst runs</h3>
              <ul className="divide-y">
                {runs.slice(0, worstRunsShown).map((s) => {
                  const bad = ended.has(s)
                  return (
                    <li key={s.id} className="flex items-start gap-3 py-2 text-sm first:pt-0">
                      <WarningCircle className={cn("mt-0.5 size-4 shrink-0", bad ? toneClasses.warn.text : "text-muted-foreground")} weight={bad ? "fill" : "regular"} aria-hidden />
                      <div className="min-w-0 flex-1">
                        <p className="flex flex-wrap items-center gap-x-2">
                          <StepLabel id={s.role} />
                          <span className="text-muted-foreground text-xs">{s.lane || "Whole conversation"}</span>
                        </p>
                        {(s.error || bad) && <p className="text-muted-foreground line-clamp-2 text-xs text-pretty">{s.error || `Ended: ${s.exit}`}</p>}
                      </div>
                      <span className="text-muted-foreground shrink-0 text-xs tabular-nums">
                        {formatNumber(s.toolFailures)}/{formatNumber(s.toolCalls)}
                      </span>
                    </li>
                  )
                })}
              </ul>
              {runs.length > worstRunsShown && (
                <Link to={to} className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 mt-1 inline-block rounded text-xs outline-none hover:underline focus-visible:ring-2">
                  {formatNumber(runs.length - worstRunsShown)} more in Evidence
                </Link>
              )}
            </div>
          )}
        </>
      )}
    </Tile>
  )
}

export function ModelsTile({ id, d, detailed }: { id: string; d: OverviewPage; detailed: boolean }) {
  return (
    <Tile id="models" title="Models" to={conversationPath(id, "evidence/factory", detailed)}>
      <ModelUseTable roles={d.roles} />
    </Tile>
  )
}

/** The live map of parts and steps, for the people who run the factory. `refreshKey` changes when the conversation
 * starts or stops working, so a map that went quiet reads again at once. */
export function MapTile({ id, detailed, refreshKey, onSeqAdvance }: { id: string; detailed: boolean; refreshKey: string; onSeqAdvance: () => void }) {
  return (
    <Tile id="flow" title="Map" to={conversationPath(id, "evidence/factory", detailed)}>
      <FactoryDiagram id={id} detailed={false} variant="preview" refreshKey={refreshKey} onSeqAdvance={onSeqAdvance} />
    </Tile>
  )
}
