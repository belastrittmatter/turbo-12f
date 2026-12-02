import type { BoardPartState, BoardRun } from "@/api/types"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

export type PipState = "idle" | "here" | "run" | "pass" | "needs" | "fail"

export const sectorNames = ["Ask", "Confirm", "Run", "Release"] as const

const word: Record<PipState, string> = { idle: "not reached", here: "waiting", run: "working", pass: "done", needs: "needs you", fail: "stopped" }

export function sectorPips(run: Pick<BoardRun, "stage" | "running" | "needs" | "stuck">): PipState[] {
  return sectorNames.map((_, i) => {
    if (run.stage >= 4 || i < run.stage) return "pass"
    if (i > run.stage) return "idle"
    if (run.stuck && !run.running) return "fail"
    if (run.needs) return "needs"
    return run.running ? "run" : "here"
  })
}

const clip = "[clip-path:polygon(0.5rem_0,100%_0,calc(100%-0.5rem)_100%,0_100%)]"

const look: Record<PipState, { edge: string; fill: string; ink: string }> = {
  idle: { edge: "bg-border", fill: "bg-card", ink: "text-muted-foreground" },
  here: { edge: "bg-foreground/40", fill: "bg-card", ink: "text-foreground" },
  run: { edge: "bg-info", fill: "bg-[color-mix(in_oklab,var(--info)_20%,var(--card))]", ink: "text-foreground" },
  pass: { edge: "bg-success/75", fill: "bg-[color-mix(in_oklab,var(--success)_16%,var(--card))]", ink: "text-foreground" },
  needs: { edge: "bg-primary", fill: "bg-[color-mix(in_oklab,var(--primary)_20%,var(--card))]", ink: "text-foreground" },
  fail: { edge: "bg-danger", fill: "bg-[color-mix(in_oklab,var(--danger)_22%,var(--card))]", ink: "text-foreground" },
}

function Pip({ state, children, tip }: { state: PipState; children: string; tip?: string }) {
  const c = look[state]
  return (
    <Tip label={tip}>
      <li data-pip={state} className={cn("relative flex h-[1.375rem] min-w-0 flex-1 items-center justify-center px-1 text-[0.625rem] leading-none font-medium whitespace-nowrap", clip, c.edge)}>
        <span aria-hidden className={cn("absolute inset-px", clip, c.fill, state === "run" && "animate-pulse motion-reduce:animate-none")} />
        <span className={cn("relative truncate", c.ink)}>{children}</span>
        <span className="sr-only">: {word[state]}</span>
      </li>
    </Tip>
  )
}

export function RolePips({ run, className }: { run: Pick<BoardRun, "stage" | "running" | "needs" | "stuck">; className?: string }) {
  const states = sectorPips(run)
  return (
    <ol aria-label="Steps of this run" className={cn("flex gap-[3px]", className)}>
      {sectorNames.map((name, i) => (
        <Pip key={name} state={states[i]!} tip={`${name}: ${word[states[i]!]}`}>
          {name}
        </Pip>
      ))}
    </ol>
  )
}

const partLook: Record<BoardPartState, string> = {
  idle: "bg-border",
  run: "bg-info animate-pulse motion-reduce:animate-none",
  pass: "bg-success/75",
  ok: "bg-primary",
  fail: "bg-danger",
}

const partWord: Record<BoardPartState, string> = { idle: "waiting", run: "working", pass: "ready", ok: "waiting for an OK", fail: "stopped" }

export function PartPips({ parts, className }: { parts: BoardPartState[]; className?: string }) {
  if (parts.length === 0) return null
  const done = parts.filter((p) => p === "pass").length
  return (
    <ol aria-label={`${done} of ${parts.length} parts ready`} className={cn("flex flex-wrap gap-[3px]", className)}>
      {parts.map((p, i) => (
        <Tip key={i} label={`Part ${i + 1}: ${partWord[p]}`}>
          <li data-part={p} className={cn("h-2 w-4 [clip-path:polygon(0.25rem_0,100%_0,calc(100%-0.25rem)_100%,0_100%)]", partLook[p])}>
            <span className="sr-only">
              Part {i + 1}: {partWord[p]}
            </span>
          </li>
        </Tip>
      ))}
    </ol>
  )
}
