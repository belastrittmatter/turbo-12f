import { CheckCircle, WarningCircle } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"

import type { MetricGroup, OverviewPage, TimelinePage, TimelineSpan } from "@/api/types"
import { ActivityLog } from "@/components/activity-log"
import { FactoryDiagram } from "@/components/factory-diagram"
import { FindingsList, LaneGrid, ModelUseTable, OwnerName, reachedGoal } from "@/components/lane-grid"
import { Button } from "@/components/optics/button"
import { toneClasses, type Tone } from "@/components/status"
import { plainReasons } from "@/components/signoff/verdict"
import { StepLabel } from "@/components/step-name"
import { Meter, MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { failingSpans, failureRate } from "@/components/views/factory-panels"
import { formatNumber } from "@/lib/format"
import { failedExit } from "@/lib/gantt"
import { ownerOf, ownerOrder } from "@/lib/owners"
import { conversationPath } from "@/lib/request-tabs"
import type { Page } from "@/lib/use-page"
import { cn } from "@/lib/utils"

const plural = (n: number, one: string, many = `${one}s`) => `${formatNumber(n)} ${n === 1 ? one : many}`

/** Every part against the conversation's steps, ending in the goal; the header counts the parts that reached it. */
export function PartsTile({ d }: { d: OverviewPage }) {
  const ready = d.lanes.filter(reachedGoal).length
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
const rateTone = (rate: number) => (rate >= 0.1 ? "bg-warning" : "bg-muted-foreground")

function RateRow({ name, g }: { name: ReactNode; g: MetricGroup }) {
  const rate = failureRate(g.toolCalls, g.toolFailures)
  return (
    <li className="grid grid-cols-[minmax(0,10rem)_minmax(0,1fr)_auto] items-center gap-3 py-1.5 text-sm">
      <span className="min-w-0 truncate">{name}</span>
      <Meter value={g.toolFailures} max={Math.max(1, g.toolCalls)} tone={rateTone(rate)} className="h-1.5" />
      <span className="text-muted-foreground w-16 text-right text-xs tabular-nums">
        {formatNumber(g.toolFailures)}/{formatNumber(g.toolCalls)}
      </span>
    </li>
  )
}

const listLimit = 5

/** How often the agents' tool calls failed, by role and by model, then the runs that did not end cleanly. A failed
 * tool call is one the agent saw fail and usually retried; a run that ended in an error is the one to read. */
export function ToolErrorsTile({ timeline }: { timeline: Page<TimelinePage> }) {
  const [all, setAll] = useState(false)
  const t = timeline.data
  if (!t) return null
  const now = t.endMs ?? Date.now()
  const calls = t.totals.toolCalls
  const failed = t.totals.toolFailures
  const byOwner = groupSpans(t.spans, (s) => ownerOf(s.role).name, now).sort((a, b) => ownerOrder.indexOf(ownerOf(a.key).id) - ownerOrder.indexOf(ownerOf(b.key).id))
  const byModel = groupSpans(t.spans, (s) => (s.model ? `${s.harness}/${s.model}` : s.harness), now).sort((a, b) => b.toolCalls - a.toolCalls)
  const ended = t.spans.filter((s) => failedExit(s) || s.error !== "")
  const flaky = failingSpans(t.spans).filter((s) => !ended.includes(s))
  const runs = [...ended, ...flaky.toSorted((a, b) => b.toolFailures - a.toolFailures)]
  const shown = all ? runs : runs.slice(0, listLimit)
  return (
    <Tile id="tool-errors" title="Tool errors" meta={calls > 0 ? `${formatNumber(failed)}/${formatNumber(calls)} calls · ${Math.round(failureRate(calls, failed) * 100)}%` : undefined}>
      {failed === 0 && ended.length === 0 ? (
        <p className="text-muted-foreground flex items-center gap-2 text-sm">
          <CheckCircle className="text-success size-4" weight="fill" aria-hidden /> No tool call failed.
        </p>
      ) : (
        <>
          <div className="grid gap-x-8 gap-y-3 md:grid-cols-2">
            <div>
              <h3 className="text-muted-foreground mb-1 text-xs font-medium">By role</h3>
              <ul>
                {byOwner.map((g) => (
                  <RateRow key={g.key} name={<OwnerName id={g.key} />} g={g} />
                ))}
              </ul>
            </div>
            <div>
              <h3 className="text-muted-foreground mb-1 text-xs font-medium">By model</h3>
              <ul>
                {byModel.map((g) => (
                  <RateRow key={g.key} name={g.key || "Unknown"} g={g} />
                ))}
              </ul>
            </div>
          </div>
          {runs.length > 0 && (
            <div>
              <h3 className="text-muted-foreground mb-1 text-xs font-medium">Runs</h3>
              <ul className="divide-y">
                {shown.map((s) => {
                  const bad = ended.includes(s)
                  return (
                    <li key={s.id} className="flex items-start gap-3 py-2 text-sm">
                      <WarningCircle className={cn("mt-0.5 size-4 shrink-0", bad ? "text-warning" : "text-muted-foreground")} weight={bad ? "fill" : "regular"} aria-hidden />
                      <div className="min-w-0 flex-1">
                        <p>
                          <StepLabel id={s.role} /> <span className="text-muted-foreground">· {s.lane || "whole conversation"}</span>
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
              {runs.length > listLimit && (
                <Button variant="ghost" size="sm" className="-ml-2" onClick={() => setAll((v) => !v)}>
                  {all ? "Show fewer" : `Show ${formatNumber(runs.length - listLimit)} more`}
                </Button>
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
