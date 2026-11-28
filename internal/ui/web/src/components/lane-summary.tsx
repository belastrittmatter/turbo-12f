import { ArrowUUpLeft } from "@phosphor-icons/react"

import type { LaneSummary, StepSummary } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Trace, TraceCollapsible, TraceCollapsibleContent, TraceCollapsibleTrigger, TraceDescription, TraceIcon, TraceLine, TraceTitle } from "@/components/optics/trace"
import { StateChip, VerdictIcon } from "@/components/status"
import { ClampText } from "@/components/ui-kit"
import { formatDuration, formatNumber, formatTime, formatUsd } from "@/lib/format"
import { StepLabel } from "@/components/step-name"
import { stepLabel } from "@/lib/steps"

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
    <TraceCollapsible>
      <TraceCollapsibleTrigger>
        <TraceLine status={s.verdict === "fail" ? "error" : undefined}>
          <TraceIcon>
            <VerdictIcon verdict={s.verdict} />
          </TraceIcon>
          <TraceTitle>
            <StepLabel id={s.step || s.role} className="text-foreground" /> <span className="text-muted-foreground/70 font-mono text-[0.6875rem]">{s.role}/{s.step}</span>
            {s.stub && <span className="text-muted-foreground/70"> (stub)</span>}
          </TraceTitle>
          <TraceDescription>
            {formatDuration(s.seconds)}
            {s.findings.length > 0 && ` · ${formatNumber(s.findings.length)} ${s.findings.length === 1 ? "finding" : "findings"}`}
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
            {s.started > 0 && ` · ${formatTime(s.started)}`}
          </p>
        </div>
      </TraceCollapsibleContent>
    </TraceCollapsible>
  )
}

export function LaneSummaryCard({ lane, defaultOpen = false }: { lane: LaneSummary; defaultOpen?: boolean }) {
  const passed = lane.steps.filter((s) => s.verdict === "pass").length
  const sentBack = lane.sentBack.reduce((n, x) => n + x.count, 0)
  return (
    <div className="bg-card rounded-xl border p-4">
      <TraceCollapsible defaultOpen={defaultOpen}>
        <TraceCollapsibleTrigger className="w-full text-foreground">
          <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1 py-1">
            <span className="min-w-0 text-left text-sm font-medium text-balance">{lane.title}</span>
            <StateChip state={lane.state} />
            <span className="text-muted-foreground text-xs tabular-nums">
              {formatNumber(passed)} of {formatNumber(lane.steps.length)} steps passed
            </span>
            {sentBack > 0 && (
              <span className="inline-flex items-center gap-1 text-xs text-amber-700 tabular-nums dark:text-amber-400">
                <ArrowUUpLeft className="size-3.5" weight="bold" aria-hidden /> sent back {formatNumber(sentBack)}×
              </span>
            )}
            <span className="text-muted-foreground text-xs tabular-nums">{formatUsd(lane.cost.usd)}</span>
          </span>
        </TraceCollapsibleTrigger>
        <TraceCollapsibleContent>
          {lane.reason && <p className="mb-3 text-sm text-pretty break-words">{lane.reason}</p>}
          <Trace className="gap-2.5">
            {lane.steps.map((s, i) => (
              <StepLine key={`${s.role}-${s.step}-${i}`} s={s} />
            ))}
          </Trace>
          {lane.steps.length === 0 && <p className="text-sm">No steps have run yet.</p>}
          {lane.sentBack.length > 0 && (
            <ul className="text-muted-foreground mt-3 space-y-0.5 text-xs">
              {lane.sentBack.map((x) => (
                <li key={`${x.from}-${x.kind}`}>
                  Sent back from <StepLabel id={x.from} /> ({x.kind}) {formatNumber(x.count)}×
                </li>
              ))}
            </ul>
          )}
        </TraceCollapsibleContent>
      </TraceCollapsible>
    </div>
  )
}
