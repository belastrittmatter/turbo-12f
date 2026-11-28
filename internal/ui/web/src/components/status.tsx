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
  neutral: { dot: "bg-zinc-400 dark:bg-zinc-500", chip: "bg-muted text-muted-foreground", bar: "bg-zinc-400 dark:bg-zinc-500", card: "border-border", text: "text-muted-foreground" },
  info: { dot: "bg-blue-500", chip: "bg-blue-500/10 text-blue-700 dark:text-blue-300", bar: "bg-blue-500", card: "border-blue-500/30", text: "text-blue-600 dark:text-blue-400" },
  warn: { dot: "bg-amber-500", chip: "bg-amber-500/15 text-amber-800 dark:text-amber-300", bar: "bg-amber-500", card: "border-amber-500/40", text: "text-amber-700 dark:text-amber-400" },
  danger: { dot: "bg-red-500", chip: "bg-red-500/10 text-red-700 dark:text-red-300", bar: "bg-red-500", card: "border-red-500/40", text: "text-danger" },
  success: { dot: "bg-emerald-500", chip: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300", bar: "bg-emerald-500", card: "border-emerald-500/30", text: "text-emerald-600 dark:text-emerald-400" },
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

export function CellIcon({ cell, className }: { cell: StepCell; className?: string }) {
  const tone = toneClasses[cellMeta[cell].tone].text
  const label = cellMeta[cell].label
  const common = cn("size-5", tone, className)
  switch (cell) {
    case "done":
      return <CheckCircle className={common} weight="fill" aria-label={label} />
    case "running":
      return <CircleNotch className={cn(common, "animate-spin motion-reduce:animate-none")} weight="bold" aria-label={label} />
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
