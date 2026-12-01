import {
  ArrowUUpLeft,
  CheckCircle,
  Circle,
  CircleDashed,
  CircleNotch,
  Clock,
  Flask,
  HandPalm,
  Hammer,
  MagnifyingGlass,
  Pause,
  ProhibitInset,
  Rocket,
  WarningOctagon,
  Wrench,
  XCircle,
  type Icon,
} from "@phosphor-icons/react"

import type { StepCell } from "@/api/types"
import { cn } from "@/lib/utils"

export type Tone = "neutral" | "info" | "warn" | "danger" | "success"

export const toneClasses: Record<Tone, { dot: string; chip: string; bar: string; card: string; text: string }> = {
  neutral: { dot: "bg-muted-foreground", chip: "bg-muted text-muted-foreground", bar: "bg-muted-foreground", card: "border-border", text: "text-muted-foreground" },
  info: { dot: "bg-info", chip: "bg-info/10 text-info", bar: "bg-info", card: "border-info/30", text: "text-info" },
  warn: { dot: "bg-warning", chip: "bg-warning/15 text-warning", bar: "bg-warning", card: "border-warning/40", text: "text-warning" },
  danger: { dot: "bg-danger", chip: "bg-danger/10 text-danger", bar: "bg-danger", card: "border-danger/40", text: "text-danger" },
  success: { dot: "bg-success", chip: "bg-success/10 text-success", bar: "bg-success", card: "border-success/30", text: "text-success" },
}

export type StateInfo = { tone: Tone; icon: Icon; rank: number }

const states: Record<string, StateInfo> = {
  "Stuck: needs you": { tone: "danger", icon: WarningOctagon, rank: 0 },
  "Waiting for your OK": { tone: "warn", icon: HandPalm, rank: 1 },
  "Fixing a problem we found": { tone: "warn", icon: Wrench, rank: 2 },
  "Fixing a problem on the live site": { tone: "warn", icon: Wrench, rank: 3 },
  "Being checked": { tone: "info", icon: MagnifyingGlass, rank: 4 },
  "Being built": { tone: "info", icon: Hammer, rank: 5 },
  "Waiting its turn": { tone: "neutral", icon: Clock, rank: 6 },
  "Ready to try on the test site": { tone: "success", icon: Flask, rank: 7 },
  Live: { tone: "success", icon: Rocket, rank: 8 },
  "Live but undone while we fix a problem": { tone: "warn", icon: ArrowUUpLeft, rank: 9 },
  "Held back": { tone: "neutral", icon: Pause, rank: 10 },
}

const unknownState: StateInfo = { tone: "neutral", icon: CircleDashed, rank: 11 }

export const stateInfo = (state: string): StateInfo => states[state] ?? unknownState

export function nowTone(now: string): Tone {
  const s = now.toLowerCase()
  if (s.includes("stuck")) return "danger"
  if (s.includes("waits for your ok") || s.includes("fixing")) return "warn"
  if (s.includes("checking") || s.includes("building")) return "info"
  if (s.includes("ready to try") || s.includes("released") || s.includes("live")) return "success"
  return "neutral"
}

export function StatusDot({ now, tone }: { now?: string; tone?: Tone }) {
  return <span aria-hidden className={cn("inline-block size-2 shrink-0 rounded-full", toneClasses[tone ?? nowTone(now ?? "")].dot)} />
}

export function StateChip({ state, className }: { state: string; className?: string }) {
  const info = stateInfo(state)
  return (
    <span className={cn("inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium", toneClasses[info.tone].chip, className)}>
      <info.icon className="size-3.5" weight="bold" aria-hidden />
      {state}
    </span>
  )
}

export const cellMeta: Record<StepCell, { label: string; tone: Tone }> = {
  done: { label: "Done", tone: "success" },
  running: { label: "Running", tone: "info" },
  "sent-back": { label: "Sent back", tone: "warn" },
  stopped: { label: "Stopped", tone: "danger" },
  "": { label: "Not reached", tone: "neutral" },
}

/** The running look, shared by the Progress track and every step cell: a filled dot with a turning notch and a soft
 * pulse, still when the person asks for reduced motion. */
export function RunningMark({ className, label = "Running" }: { className?: string; label?: string }) {
  return (
    <span role="img" aria-label={label} className={cn("relative inline-grid size-5 shrink-0 place-items-center", className)}>
      <span aria-hidden className="bg-info/40 absolute inset-0 animate-ping rounded-full motion-reduce:hidden" />
      <span aria-hidden className="bg-info text-background relative grid size-full place-items-center rounded-full">
        <CircleNotch className="size-[70%] animate-spin motion-reduce:animate-none" weight="bold" />
      </span>
    </span>
  )
}

export function CellIcon({ cell, className }: { cell: StepCell; className?: string }) {
  const tone = toneClasses[cellMeta[cell].tone].text
  const label = cellMeta[cell].label
  const common = cn("size-5", tone, className)
  switch (cell) {
    case "done":
      return <CheckCircle className={common} weight="fill" aria-label={label} />
    case "running":
      return <RunningMark className={cn("size-5", className)} label={label} />
    case "sent-back":
      return <ArrowUUpLeft className={common} weight="bold" aria-label={label} />
    case "stopped":
      return <WarningOctagon className={common} weight="fill" aria-label={label} />
    default:
      return <Circle className={cn(common, "opacity-40")} aria-label={label} />
  }
}

export type Verdict = "pass" | "fail" | "blocked"
const verdictTone: Record<string, Tone> = { pass: "success", fail: "danger", blocked: "warn" }

export function VerdictIcon({ verdict, className }: { verdict: string; className?: string }) {
  const c = cn("size-4 shrink-0", toneClasses[verdictTone[verdict] ?? "neutral"].text, className)
  if (verdict === "pass") return <CheckCircle className={c} weight="fill" aria-label="Passed" />
  if (verdict === "fail") return <XCircle className={c} weight="fill" aria-label="Failed" />
  if (verdict === "blocked") return <ProhibitInset className={c} weight="bold" aria-label="Blocked" />
  return <CircleDashed className={c} aria-label={verdict} />
}

export function VerdictBadge({ verdict }: { verdict: string }) {
  return (
    <span className={cn("inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium capitalize", toneClasses[verdictTone[verdict] ?? "neutral"].chip)}>
      <VerdictIcon verdict={verdict} className="size-3.5" />
      {verdict}
    </span>
  )
}
