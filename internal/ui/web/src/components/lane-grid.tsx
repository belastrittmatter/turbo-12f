import { CheckCircle, WarningCircle } from "@phosphor-icons/react"

import type { Lane, ModelUse, OpenFinding, RoleCost, Spend, StepCell } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { CellIcon, StateChip, cellMeta, stateInfo, toneClasses } from "@/components/status"
import { ClampText, Meter, StatTile } from "@/components/ui-kit"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import { formatReasoning } from "@/lib/reasoning"
import { cn } from "@/lib/utils"
import { stat } from "@/lib/tips"
import { StepHead, StepLabel } from "@/components/step-name"
import { stepLabel } from "@/lib/steps"

const legend: StepCell[] = ["done", "running", "sent-back", "stopped", ""]

export function CellLegend() {
  return (
    <ul className="text-muted-foreground flex flex-wrap gap-x-5 gap-y-1 text-xs" aria-label="Legend">
      {legend.map((c) => (
        <li key={c || "none"} className="inline-flex items-center gap-1.5">
          <CellIcon cell={c} className="size-4" />
          {cellMeta[c].label}
        </li>
      ))}
    </ul>
  )
}

export function LaneGrid({ steps, lanes }: { steps: string[]; lanes: Lane[] }) {
  if (lanes.length === 0) return <p className="text-muted-foreground text-sm">No parts yet.</p>
  return (
    <div className="space-y-3">
      <div role="region" aria-label="Parts by step" tabIndex={0} className="focus-visible:ring-ring/50 overflow-x-auto rounded-lg border outline-none focus-visible:ring-2">
        <table className="w-full border-collapse text-sm">
          <thead>
            <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
              <th scope="col" className="px-3 py-2 font-medium">
                Part
              </th>
              {steps.map((s) => (
                <th key={s} scope="col" className="px-2 py-2 text-center font-medium">
                  <StepHead id={s} />
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {lanes.map((l) => (
              <tr key={l.lane} className="border-t">
                <th scope="row" className="min-w-52 px-3 py-2.5 text-left font-normal">
                  <span className="block font-medium text-balance">{l.title}</span>
                  <span className="text-muted-foreground flex items-center gap-2 text-xs">
                    <span className="font-mono">{l.lane}</span>
                    <StateChip state={l.state} className="px-1.5 py-0 text-[0.6875rem]" />
                  </span>
                </th>
                {steps.map((s, i) => {
                  const cell = l.cells[i] ?? ""
                  return (
                    <td key={s} className="px-2 py-2 text-center">
                      <Tooltip>
                        <TooltipTrigger render={<span className="inline-grid size-7 place-items-center rounded-md" tabIndex={0} />}>
                          <CellIcon cell={cell} />
                        </TooltipTrigger>
                        <TooltipContent>
                          {stepLabel(s)}: {cellMeta[cell].label}
                        </TooltipContent>
                      </Tooltip>
                    </td>
                  )
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <CellLegend />
    </div>
  )
}

export function SpendTiles({ spend, extraTries }: { spend: Spend; extraTries?: number }) {
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      <StatTile label="Tokens used" info={stat["Tokens used"]} value={spend.tokens} />
      <StatTile label="Cost" info={stat["Cost"]} value={spend.usd} kind="usd" />
      <StatTile label="Work time" info={stat["Work time"]} seconds={spend.seconds} />
      {extraTries !== undefined && <StatTile label="Extra tries used" info={stat["Extra tries used"]} value={extraTries} />}
    </div>
  )
}

export function modelName(u: ModelUse): string {
  if (u.model) return u.model
  return u.harness ? `${u.harness} default model` : "Script (no model)"
}

export function reasoningName(u: ModelUse): string {
  if (!u.model && !u.harness) return "None: a script"
  if (u.thinking) return formatReasoning(u.thinking)
  return u.harness ? `${u.harness} default effort` : "Model default effort"
}

export function ModelUseTable({ roles, label = "Models and reasoning" }: { roles: RoleCost[]; label?: string }) {
  const rows = roles.flatMap((r) => r.models.map((m, i) => ({ role: r.role, first: i === 0, span: r.models.length, use: m })))
  const max = Math.max(1, ...rows.map((r) => r.use.usd))
  if (rows.length === 0) return <p className="text-muted-foreground text-sm">No spend yet.</p>
  return (
    <div role="region" aria-label={label} tabIndex={0} className="focus-visible:ring-ring/50 overflow-x-auto rounded-lg border outline-none focus-visible:ring-2">
      <table className="w-full text-sm tabular-nums">
        <thead>
          <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
            <th scope="col" className="px-3 py-2 font-medium">Role</th>
            <th scope="col" className="px-3 py-2 font-medium">Model</th>
            <th scope="col" className="px-3 py-2 font-medium">Reasoning</th>
            <th scope="col" className="px-3 py-2 text-right font-medium">Runs</th>
            <th scope="col" className="px-3 py-2 text-right font-medium">Tokens</th>
            <th scope="col" className="px-3 py-2 text-right font-medium">Time</th>
            <th scope="col" className="w-48 px-3 py-2 font-medium">Cost</th>
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={`${r.role}|${r.use.harness}|${r.use.model}|${r.use.thinking}`} className={cn(r.first && "border-t")}>
              <th scope="row" className="px-3 py-2 text-left font-normal">{r.first && <StepLabel id={r.role} />}</th>
              <td className={cn("px-3 py-2 break-all", !r.use.model && "text-muted-foreground")}>{modelName(r.use)}</td>
              <td className={cn("px-3 py-2 whitespace-nowrap", (!r.use.model || !r.use.thinking) && "text-muted-foreground")}>{reasoningName(r.use)}</td>
              <td className="px-3 py-2 text-right">{formatNumber(r.use.runs)}</td>
              <td className="px-3 py-2 text-right">{formatNumber(r.use.tokens)}</td>
              <td className="px-3 py-2 text-right whitespace-nowrap">{formatDuration(r.use.seconds)}</td>
              <td className="px-3 py-2">
                {r.use.usd <= 0 && r.use.tokens > 0 ? (
                  <span className="text-muted-foreground text-xs">Cost not reported</span>
                ) : (
                  <div className="flex items-center gap-2">
                    <Meter value={r.use.usd} max={max} tone="bg-blue-500" className="flex-1" />
                    <span className="w-16 text-right">{formatUsd(r.use.usd)}</span>
                  </div>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function FindingsList({ findings, empty = "No open findings." }: { findings: OpenFinding[]; empty?: string }) {
  if (findings.length === 0)
    return (
      <p className="text-muted-foreground flex items-center gap-2 text-sm">
        <CheckCircle className="size-4 text-emerald-600" weight="fill" aria-hidden /> {empty}
      </p>
    )
  return (
    <ul className="divide-y">
      {findings.map((f, i) => (
        <li key={`${f.lane}-${f.role}-${i}`} className="flex gap-3 py-2.5 first:pt-0 last:pb-0">
          <WarningCircle className={cn("mt-0.5 size-4 shrink-0", f.severity === "blocking" ? "text-danger" : "text-amber-600")} weight="fill" aria-hidden />
          <div className="min-w-0 text-sm">
            <ClampText text={f.message} title="Finding" lines={3} />
            <p className="text-muted-foreground mt-0.5 flex flex-wrap items-center gap-x-2 text-xs">
              <Badge variant="outline" className="h-4 px-1.5 text-[0.625rem]">{f.severity}</Badge>
              <span>{f.laneTitle || f.lane}</span>
              <StepLabel id={f.step || f.role} />
            </p>
          </div>
        </li>
      ))}
    </ul>
  )
}

export function PipelineSummary({ lanes }: { lanes: Lane[] }) {
  const by = new Map<string, number>()
  for (const l of lanes) by.set(l.state, (by.get(l.state) ?? 0) + 1)
  const groups = [...by.entries()].sort((a, b) => stateInfo(a[0]).rank - stateInfo(b[0]).rank)
  const total = lanes.length
  if (total === 0) return <p className="text-muted-foreground text-sm">The plan has no parts yet.</p>
  return (
    <div className="space-y-3">
      <div role="img" aria-label={groups.map(([s, n]) => `${n} ${s}`).join(", ")} className="bg-muted flex h-3 w-full overflow-hidden rounded-full">
        {groups.map(([s, n]) => (
          <div key={s} className={cn("border-background h-full border-r last:border-r-0", toneClasses[stateInfo(s).tone].bar)} style={{ width: `${(n / total) * 100}%` }} />
        ))}
      </div>
      <ul className="grid gap-1.5 text-sm">
        {groups.map(([s, n]) => {
          const info = stateInfo(s)
          return (
            <li key={s} className="flex items-center gap-2">
              <info.icon className={cn("size-4", toneClasses[info.tone].text)} weight="bold" aria-hidden />
              <span className="flex-1">{s}</span>
              <span className="font-medium tabular-nums">{formatNumber(n)}</span>
            </li>
          )
        })}
      </ul>
    </div>
  )
}
