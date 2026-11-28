import { ArrowUUpLeft, CheckCircle, Circle, CircleNotch, HandPalm, WarningOctagon } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { NodeStatus, StageNode, StepNode } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Drawer, DrawerClose, DrawerContent, DrawerDescription, DrawerFooter, DrawerHeader, DrawerTitle } from "@/components/optics/drawer"
import { VerdictBadge, toneClasses, type Tone } from "@/components/status"
import { StepLabel } from "@/components/step-name"
import { ClampText } from "@/components/ui-kit"
import type { DisplayStep, PositionedLane } from "@/lib/flow-layout"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import { requestPath, sectionPath } from "@/lib/request-tabs"
import { stepInfo } from "@/lib/steps"
import { cn } from "@/lib/utils"

export type SelectedNode =
  | { kind: "stage"; id: string }
  | { kind: "step"; laneId: string; stepKey: string }
  | null

export type ResolvedSelection =
  | { kind: "stage"; stage: StageNode }
  | { kind: "step"; lane: PositionedLane; step: DisplayStep }
  | null

export const statusMeta: Record<NodeStatus, { label: string; tone: Tone }> = {
  done: { label: "Done", tone: "success" },
  running: { label: "Working", tone: "info" },
  "sent-back": { label: "Sent back", tone: "warn" },
  parked: { label: "Needs you", tone: "warn" },
  stopped: { label: "Stopped", tone: "danger" },
  pending: { label: "Waiting", tone: "neutral" },
}

export function NodeGlyph({ status, className }: { status: NodeStatus; className?: string }) {
  const tone = toneClasses[statusMeta[status].tone].text
  const cls = cn("size-4 shrink-0", tone, className)
  switch (status) {
    case "done":
      return <CheckCircle className={cls} weight="fill" aria-hidden />
    case "running":
      return <CircleNotch className={cn(cls, "animate-spin motion-reduce:animate-none")} weight="bold" aria-hidden />
    case "sent-back":
      return <ArrowUUpLeft className={cls} weight="bold" aria-hidden />
    case "parked":
      return <HandPalm className={cls} weight="fill" aria-hidden />
    case "stopped":
      return <WarningOctagon className={cls} weight="fill" aria-hidden />
    default:
      return <Circle className={cn(cls, "opacity-45")} aria-hidden />
  }
}

function stageLink(id: string, stageId: string, detailed: boolean): { to: string; label: string } | null {
  switch (stageId) {
    case "human":
    case "context":
      return { to: requestPath(id, "", detailed), label: "Open Conversation" }
    case "strategist":
      return { to: requestPath(id, "report", detailed), label: "Open Report" }
    case "release":
    case "live":
      return { to: requestPath(id, "release", detailed), label: "Open Release" }
    case "bugbash":
      return { to: sectionPath(id, "release", "bugbash", detailed), label: "Open Bug bash" }
    default:
      return null
  }
}

function MetricGrid({ items }: { items: { label: string; value: string }[] }) {
  return (
    <div className={cn("grid gap-2", items.length === 3 ? "grid-cols-3" : "grid-cols-2 sm:grid-cols-4")}>
      {items.map((item) => (
        <div key={item.label} className="rounded-lg border p-2.5">
          <p className="text-muted-foreground text-xs">{item.label}</p>
          <p className="mt-0.5 font-medium tabular-nums">{item.value}</p>
        </div>
      ))}
    </div>
  )
}

function StepDetailBlock({ step }: { step: StepNode }) {
  return (
    <div className="space-y-3 rounded-lg border p-3 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <StepLabel id={step.id} className="font-medium" />
        <div className="flex items-center gap-2">
          {step.verdict && <VerdictBadge verdict={step.verdict} />}
          <Badge variant="outline" className="text-xs">
            {statusMeta[step.status].label}
          </Badge>
        </div>
      </div>
      {step.did && <ClampText text={step.did} title={step.id} lines={3} />}
      {step.done.length > 0 && (
        <div>
          <p className="text-foreground/80 text-xs font-medium">Done</p>
          <ul className="mt-1 list-disc space-y-0.5 pl-5 text-xs">
            {step.done.map((item) => (
              <li key={item}>{item}</li>
            ))}
          </ul>
        </div>
      )}
      {step.notDone.length > 0 && (
        <div>
          <p className="text-foreground/80 text-xs font-medium">Not done</p>
          <ul className="mt-1 list-disc space-y-0.5 pl-5 text-xs">
            {step.notDone.map((item) => (
              <li key={item}>{item}</li>
            ))}
          </ul>
        </div>
      )}
      {step.findings.length > 0 && (
        <ul className="space-y-2">
          {step.findings.map((f) => (
            <li key={f.id} className="bg-muted/40 rounded-md border p-2 text-xs">
              <div className="flex flex-wrap items-center gap-1.5">
                <Badge variant={f.severity === "blocking" ? "destructive" : "outline"}>{f.severity}</Badge>
                {f.rule && <span className="font-mono">{f.rule}</span>}
                {f.path && (
                  <span className="text-muted-foreground font-mono break-all">
                    {f.path}
                    {f.line > 0 ? `:${f.line}` : ""}
                  </span>
                )}
              </div>
              <ClampText text={f.message} title={f.rule || "Finding"} lines={3} className="mt-1" />
            </li>
          ))}
        </ul>
      )}
      {step.next && (
        <p className="text-muted-foreground text-xs">
          <span className="text-foreground/80 font-medium">Next:</span> {step.next}
        </p>
      )}
    </div>
  )
}

export function DiagramInspector({
  id,
  detailed,
  open,
  selection,
  onClose,
}: {
  id: string
  detailed: boolean
  open: boolean
  selection: ResolvedSelection
  onClose: () => void
}) {
  return (
    <Drawer direction="right" open={open} onOpenChange={(next) => !next && onClose()}>
      <DrawerContent className="sm:max-w-md">
        {selection?.kind === "stage" && (
          <>
            <DrawerHeader className="border-b">
              <div className="flex items-center justify-between gap-2">
                <DrawerTitle className="flex items-center gap-2 text-base">
                  <NodeGlyph status={selection.stage.status} />
                  {selection.stage.label}
                </DrawerTitle>
                <Badge variant="outline">{statusMeta[selection.stage.status].label}</Badge>
              </div>
              <DrawerDescription>{stepInfo(selection.stage.role || selection.stage.id).description}</DrawerDescription>
            </DrawerHeader>
            <div className="flex-1 space-y-4 overflow-y-auto p-4 text-sm">
              {selection.stage.detail && (
                <div className="bg-muted/40 rounded-lg border p-3">
                  <p className="text-muted-foreground text-xs font-medium">Current state</p>
                  <p className="mt-1">{selection.stage.detail}</p>
                </div>
              )}
              <MetricGrid
                items={[
                  { label: "Time", value: formatDuration(selection.stage.seconds) },
                  { label: "Tokens", value: formatNumber(selection.stage.tokens) },
                  { label: "Cost", value: formatUsd(selection.stage.usd) },
                ]}
              />
              {selection.stage.model && (
                <p className="text-muted-foreground text-xs">
                  Model: <span className="text-foreground font-mono">{selection.stage.model}</span>
                </p>
              )}
              {(() => {
                const link = stageLink(id, selection.stage.id, detailed)
                return link ? (
                  <Button render={<Link to={link.to} />} variant="outline" size="sm">
                    {link.label}
                  </Button>
                ) : null
              })()}
            </div>
            <DrawerFooter className="border-t">
              <DrawerClose render={<Button variant="outline" size="sm" />}>Close</DrawerClose>
            </DrawerFooter>
          </>
        )}

        {selection?.kind === "step" && (
          <>
            <DrawerHeader className="border-b">
              <div className="flex items-center justify-between gap-2">
                <DrawerTitle className="flex items-center gap-2 text-base">
                  <NodeGlyph status={selection.step.status} />
                  {selection.step.label}
                </DrawerTitle>
                <Badge variant="outline">{statusMeta[selection.step.status].label}</Badge>
              </div>
              <DrawerDescription>
                {selection.lane.lane.id} · {selection.lane.lane.title}
              </DrawerDescription>
            </DrawerHeader>
            <div className="flex-1 space-y-4 overflow-y-auto p-4 text-sm">
              <MetricGrid
                items={[
                  { label: "Attempts", value: formatNumber(selection.step.attempts) },
                  { label: "Time", value: formatDuration(selection.step.seconds) },
                  { label: "Tokens", value: formatNumber(selection.step.tokens) },
                  { label: "Cost", value: formatUsd(selection.step.usd) },
                ]}
              />
              {selection.step.model && (
                <p className="text-muted-foreground text-xs">
                  Model: <span className="text-foreground font-mono">{selection.step.model}</span>
                </p>
              )}
              {selection.lane.lane.reason && (
                <div className="rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs">{selection.lane.lane.reason}</div>
              )}
              {detailed && selection.step.rawSteps.length === 1 && selection.step.rawSteps[0] ? (
                <StepDetailBlock step={selection.step.rawSteps[0]} />
              ) : (
                <div className="space-y-2">
                  <p className="text-muted-foreground text-xs font-medium">Steps in this stage</p>
                  <ul className="space-y-1.5">
                    {selection.step.rawSteps.map((raw) => (
                      <li key={raw.id} className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs">
                        <div className="flex min-w-0 items-center gap-2">
                          <NodeGlyph status={raw.status} className="size-3.5" />
                          <StepLabel id={raw.id} />
                        </div>
                        <div className="flex shrink-0 items-center gap-2">
                          {raw.findingCount > 0 && <Badge variant="outline">{raw.findingCount} findings</Badge>}
                          <span className="text-muted-foreground tabular-nums">{statusMeta[raw.status].label}</span>
                        </div>
                      </li>
                    ))}
                  </ul>
                  {!detailed && (
                    <div className="pt-1">
                      <Button render={<Link to={requestPath(id, "progress", true)} />} variant="outline" size="sm">
                        Inspect full step details
                      </Button>
                    </div>
                  )}
                </div>
              )}
            </div>
            <DrawerFooter className="border-t">
              <DrawerClose render={<Button variant="outline" size="sm" />}>Close</DrawerClose>
            </DrawerFooter>
          </>
        )}
      </DrawerContent>
    </Drawer>
  )
}
