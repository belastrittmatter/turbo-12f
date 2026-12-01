import { ArrowUUpLeft, CaretDown, CaretUp } from "@phosphor-icons/react"
import { useState } from "react"

import type { Lane, LaneSummary, ProgressPage, StepCell, StepSummary, TimelinePage } from "@/api/types"
import { proofPath, useCapped } from "@/components/evidence/anchor"
import { EvidenceHeadline, MoreButton, ProofLink, Row, Rows, Section } from "@/components/evidence/frame"
import { count, factoryHeadline } from "@/components/evidence/summary"
import { FactoryDiagram } from "@/components/factory-diagram"
import { GanttChart } from "@/components/gantt-chart"
import { ModelUseTable } from "@/components/lane-grid"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Trace, TraceCollapsible, TraceCollapsibleContent, TraceCollapsibleTrigger, TraceDescription, TraceIcon, TraceLine, TraceTitle } from "@/components/optics/trace"
import { StepLabel } from "@/components/step-name"
import { cellMeta, stateInfo, toneClasses, VerdictIcon, type Tone } from "@/components/status"
import { ClampText } from "@/components/ui-kit"
import { usePage } from "@/lib/use-page"
import { formatDuration, formatNumber, formatTime, formatUsd } from "@/lib/format"
import { stepLabel } from "@/lib/steps"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

const ring: Record<Tone, string> = {
  neutral: "ring-muted-foreground/30",
  info: "ring-info/30",
  success: "ring-success/30",
  warn: "ring-warning/30",
  danger: "ring-danger/30",
}

/**
 * A part's journey as a racing track: one sector per step. The orchid line is the path already driven, ending on the sector the part
 * is at now; dots are sectors not reached yet; a finished part ends in a chequered flag.
 */
export function SectorTrack({ steps, cells }: { steps: string[]; cells: StepCell[] }) {
  const n = steps.length
  if (n === 0) return null
  const reached = cells.reduce<number>((last, c, i) => (c ? i : last), -1)
  const finished = cells.length === n && cells.every((c) => c === "done")
  const inset = `${50 / n}%`
  return (
    <ol className="relative grid h-5 items-center" style={{ gridTemplateColumns: `repeat(${n}, minmax(0, 1fr))` }} aria-label="Progress, step by step">
      <span aria-hidden className="track-dots absolute top-1/2 h-1 -translate-y-1/2" style={{ left: inset, right: inset }} />
      {reached > 0 && <span aria-hidden className="racing-line absolute top-1/2 h-0.5 -translate-y-1/2 rounded-full" style={{ left: inset, width: `${(reached * 100) / n}%` }} />}
      {steps.map((s, i) => {
        const cell = cells[i] ?? ""
        const tone = cellMeta[cell].tone
        const here = i === reached && !finished
        const flag = finished && i === n - 1
        return (
          <Tip key={s} label={`${stepLabel(s)}: ${cellMeta[cell].label}`}>
            <li className="relative z-10 grid place-items-center">
              <span
                className={cn(
                  "block rounded-full",
                  flag ? "chequered bg-card border-foreground/50 size-3.5 rounded-[3px] border" : cell === "" ? "bg-card border-muted-foreground/40 size-2 border" : cn("size-2.5", toneClasses[tone].dot),
                  here && cn("ring-4", ring[tone]),
                )}
              />
              <span className="sr-only">
                {stepLabel(s)}: {cellMeta[cell].label}
              </span>
            </li>
          </Tip>
        )
      })}
    </ol>
  )
}

function Bullets({ label, items }: { label: string; items: string[] }) {
  if (items.length === 0) return null
  return (
    <div>
      <p className="text-foreground/80 text-xs font-medium">{label}</p>
      <ul className="mt-1 list-disc space-y-0.5 pl-5">
        {items.map((t) => (
          <li key={t} className="break-words">
            <ClampText text={t} title={label} lines={2} />
          </li>
        ))}
      </ul>
    </div>
  )
}

function StepLine({ s }: { s: StepSummary }) {
  return (
    <TraceCollapsible defaultOpen={s.verdict !== "pass"}>
      <TraceCollapsibleTrigger>
        <TraceLine status={s.verdict === "fail" ? "error" : undefined}>
          <TraceIcon>
            <VerdictIcon verdict={s.verdict} />
          </TraceIcon>
          <TraceTitle>
            <StepLabel id={s.step || s.role} className="text-foreground" />
            {s.stub && <span className="text-muted-foreground/70"> (stub)</span>}
          </TraceTitle>
          <TraceDescription>
            {formatDuration(s.seconds)}
            {s.findings.length > 0 && `, ${count(s.findings.length, "finding")}`}
          </TraceDescription>
        </TraceLine>
      </TraceCollapsibleTrigger>
      <TraceCollapsibleContent>
        <div className="space-y-3 text-sm">
          {s.did && <ClampText text={s.did} title={stepLabel(s.step || s.role)} lines={3} />}
          <Bullets label="Done" items={s.done} />
          <Bullets label="Not done" items={s.notDone} />
          {s.findings.length > 0 && (
            <ul className="space-y-2">
              {s.findings.map((f) => (
                <li key={f.id} className="rounded-md border p-2">
                  <p className="flex flex-wrap items-center gap-2 text-xs">
                    <Badge variant={f.severity === "blocking" ? "destructive" : "outline"}>{f.severity}</Badge>
                    <span className="font-mono">{f.rule}</span>
                    {f.path && (
                      <span className="text-muted-foreground font-mono break-all">
                        {f.path}
                        {f.line > 0 ? `:${f.line}` : ""}
                      </span>
                    )}
                  </p>
                  <ClampText text={f.message} title={f.rule || "Finding"} lines={2} className="mt-1" />
                </li>
              ))}
            </ul>
          )}
          {s.next && (
            <p className="text-xs">
              <span className="text-foreground/80 font-medium">Next:</span> {s.next}
            </p>
          )}
          <p className="text-muted-foreground text-xs tabular-nums">
            {formatNumber(s.tokens)} tokens, {formatUsd(s.usd)}
            {s.started > 0 && `, ${formatTime(s.started)}`}
          </p>
        </div>
      </TraceCollapsibleContent>
    </TraceCollapsible>
  )
}

const retriesOf = (l: LaneSummary | undefined): number => l?.sentBack.reduce((n, x) => n + x.count, 0) ?? 0

/** Where a part stopped, in words: the step that stopped it, or the reason it is waiting. */
function whyHere(lane: Lane, steps: string[]): string {
  const stopped = lane.cells.indexOf("stopped")
  if (stopped >= 0) return `Stopped at ${stepLabel(steps[stopped] ?? "")}.${lane.reason ? ` ${lane.reason}` : ""}`
  return lane.reason
}

function PartRun({
  lane,
  steps,
  summary,
  conversation,
  detailed,
  active,
}: {
  lane: Lane
  steps: string[]
  summary: LaneSummary | undefined
  conversation: string
  detailed: boolean
  active: boolean
}) {
  const [open, setOpen] = useState(active)
  const info = stateInfo(lane.state)
  const ready = info.tone === "success"
  const attention = info.tone === "danger" ? "failed" : info.tone === "warn" ? "needs-you" : undefined
  const retries = retriesOf(summary)
  const why = ready ? "" : whyHere(lane, steps)
  return (
    <Row
      id={`part-${lane.lane}`}
      active={active}
      edge={attention}
      icon={<info.icon className={cn("size-4", toneClasses[info.tone].text)} weight={ready ? "fill" : "bold"} aria-label={lane.state} />}
      trailing={
        <div className="flex items-center justify-end gap-3 @2xl/main:w-40">
          {retries > 0 && (
            <span className="text-warning inline-flex items-center gap-1 text-xs tabular-nums">
              <ArrowUUpLeft className="size-3.5" weight="bold" aria-hidden /> {count(retries, "retry", "retries")}
            </span>
          )}
          {detailed ? (
            <Button variant="ghost" size="sm" aria-expanded={open} onClick={() => setOpen((o) => !o)} className="text-muted-foreground">
              Steps {open ? <CaretUp aria-hidden /> : <CaretDown aria-hidden />}
            </Button>
          ) : (
            (attention || retries > 0) && <ProofLink to={proofPath(conversation, "factory", `part-${lane.lane}`)} />
          )}
        </div>
      }
    >
      <div className="grid gap-x-6 gap-y-2 md:grid-cols-[minmax(0,1fr)_16rem] md:items-center">
        <div className="min-w-0">
          <p className="text-sm leading-snug font-medium break-words">{lane.title}</p>
          {(why || detailed) && (
            <p className="text-muted-foreground mt-0.5 flex flex-wrap items-baseline gap-x-2 text-xs break-words">
              {why && <span className={attention ? toneClasses[info.tone].text : undefined}>{why}</span>}
              {detailed && (
                <Tip label="Part id">
                  <span className="font-mono">{lane.lane}</span>
                </Tip>
              )}
            </p>
          )}
        </div>
        <SectorTrack steps={steps} cells={lane.cells} />
      </div>
      {detailed && open && (
        <div className="mt-4 border-t pt-3">
          {summary && summary.steps.length > 0 ? (
            <Trace className="gap-2.5">
              {summary.steps.map((s, i) => (
                <StepLine key={`${s.role}-${s.step}-${i}`} s={s} />
              ))}
            </Trace>
          ) : (
            <p className="text-muted-foreground text-sm">No step has run on this part yet.</p>
          )}
          {summary && summary.sentBack.length > 0 && (
            <ul className="text-muted-foreground mt-3 space-y-0.5 text-xs">
              {summary.sentBack.map((x) => (
                <li key={`${x.from}-${x.kind}`}>
                  Sent back from <StepLabel id={x.from} /> ({x.kind}) {count(x.count, "time")}
                </li>
              ))}
            </ul>
          )}
          {summary && summary.cost.usd > 0 && (
            <p className="text-muted-foreground mt-3 text-xs tabular-nums">
              {formatUsd(summary.cost.usd)}, {formatNumber(summary.cost.tokens)} tokens, {formatDuration(summary.cost.seconds)}
            </p>
          )}
        </div>
      )}
    </Row>
  )
}

const timelineNote = "One bar per agent session, grouped by part and role. Hatched bars are time spent waiting on a person. Hover a bar for its tokens, cost and tool calls."

/** Every agent session as a bar on one clock. Fetched only when the detailed view is open. */
function TimelineSection({ conversation }: { conversation: string }) {
  const page = usePage<TimelinePage>(`/api/c/${conversation}/timeline`, 10_000)
  if (!page.data || page.data.spans.length === 0) return null
  return (
    <Section title="Timeline of agent sessions" count={page.data.spans.length}>
      <div className="bg-card space-y-3 rounded-xl border p-4">
        <p className="text-muted-foreground max-w-3xl text-xs text-pretty">{timelineNote}</p>
        <GanttChart page={page.data} />
      </div>
    </Section>
  )
}

export type FactoryData = { progress: ProgressPage; trace: LaneSummary[] | null }

export function FactoryView({
  conversation,
  detailed,
  data,
  active,
  onSeqAdvance,
}: {
  conversation: string
  detailed: boolean
  data: FactoryData
  active: string
  onSeqAdvance: () => void
}) {
  const { progress, trace } = data
  const summaries = new Map((trace ?? []).map((l) => [l.lane, l]))
  const lanes = progress.lanes.toSorted((a, b) => stateInfo(a.state).rank - stateInfo(b.state).rank)
  const stuck = lanes.filter((l) => stateInfo(l.state).tone === "danger").length
  const retries = (trace ?? []).reduce((n, l) => n + retriesOf(l), 0)
  const ran = progress.roles.some((r) => r.runs > 0)
  const head = factoryHeadline({ roles: progress.roles.filter((r) => r.runs > 0).length, retries, stuck, seconds: progress.spend.seconds, usd: progress.spend.usd, ran })
  const { visible, hidden, open, toggle } = useCapped(lanes, detailed ? lanes.length : 5)
  const finished = lanes.length > 0 && stuck === 0 && lanes.every((l) => stateInfo(l.state).tone === "success")
  return (
    <div className={"space-y-6"}>
      <EvidenceHeadline {...head} attention={head.attention === "none" && finished ? "finished" : head.attention} />
      {lanes.length > 0 && (
        <Section title="Parts" count={lanes.length}>
          <Rows label="Parts, step by step">
            {visible.map((l) => (
              <PartRun key={l.lane} lane={l} steps={progress.steps} summary={summaries.get(l.lane)} conversation={conversation} detailed={detailed} active={active === `part-${l.lane}`} />
            ))}
          </Rows>
          {!detailed && <MoreButton hidden={hidden} open={open} noun={hidden === 1 ? "part" : "parts"} onClick={toggle} />}
        </Section>
      )}
      {detailed && progress.roles.length > 0 && (
        <Section title="Who did the work" count={progress.roles.length}>
          <ModelUseTable roles={progress.roles} />
        </Section>
      )}
      {detailed && <TimelineSection conversation={conversation} />}
      {detailed && (
        <Section title="Pipeline map">
          <div className="bg-card rounded-xl border p-4">
            <FactoryDiagram id={conversation} detailed onSeqAdvance={onSeqAdvance} refreshKey={`${progress.busy}:${progress.building}`} />
          </div>
        </Section>
      )}
    </div>
  )
}
