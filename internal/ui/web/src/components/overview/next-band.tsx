import { ChatCircleText, CheckCircle, FlagCheckered, Hammer, Rocket, SealCheck, WarningOctagon, type Icon } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { OverviewPage } from "@/api/types"
import { CommandApprovals } from "@/components/command-approvals"
import { NeedsFrame, PartNeeds, useNeeds } from "@/components/needs-you"
import { Button } from "@/components/optics/button"
import { STUCK, type Need, type Reading } from "@/components/overview/stage"
import { toneClasses, type Tone } from "@/components/status"
import { classifyError, type ErrorPhase } from "@/lib/error-guidance"
import { formatDuration } from "@/lib/format"
import { conversationPath } from "@/lib/request-tabs"
import type { RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"

type Ctx = { id: string; d: OverviewPage; detailed: boolean; pending: boolean; run: RunAction; operator: boolean }

function plural(n: number, one: string, many: string) {
  return `${n} ${n === 1 ? one : many}`
}

const phases: ErrorPhase[] = ["ask", "confirm", "build", "build"]

function describe(need: Need, ctx: Ctx, here: number): { icon: Icon; tone: Tone; title: string; detail: string } {
  switch (need.kind) {
    case "ask":
      return {
        icon: ChatCircleText,
        tone: "neutral",
        title: need.questions && need.questions > 0 ? `Answer ${plural(need.questions, "question", "questions")}` : "Tell the factory what you want",
        detail: "Nothing is built until the plan is agreed.",
      }
    case "confirm":
      return { icon: SealCheck, tone: "neutral", title: "Check the plan and confirm it", detail: "Nothing is built until you confirm." }
    case "failed": {
      const guidance = classifyError(need.message, { phase: phases[Math.min(here, 3)], isOperator: ctx.operator })
      return { icon: WarningOctagon, tone: "danger", title: guidance.title, detail: guidance.summary }
    }
    case "build":
      return { icon: Hammer, tone: "neutral", title: "Ready to build", detail: "The plan is confirmed. The factory starts when you press Build it." }
    case "signoff":
      return {
        icon: Rocket,
        tone: "neutral",
        title: "Try it, then sign off",
        detail: need.reason || (ctx.d.release.standing ? `Release: ${ctx.d.release.standing}.` : "Every part is ready on the test site."),
      }
  }
}

function NeedAction({ need, id, detailed, pending, run }: Ctx & { need: Need }) {
  switch (need.kind) {
    case "ask":
      return (
        <Button render={<Link to={conversationPath(id, "", detailed)} />} nativeButton={false}>
          Answer the questions
        </Button>
      )
    case "confirm":
      return (
        <Button render={<Link to={conversationPath(id, "", detailed)} />} nativeButton={false}>
          Review the plan
        </Button>
      )
    case "failed":
      return need.retry ? (
        <Button disabled={pending} onClick={() => void run(`/api/c/${id}/build`, {}, "The factory is trying again.")}>
          <Hammer aria-hidden /> Try again
        </Button>
      ) : (
        <Button variant="outline" render={<Link to={conversationPath(id, "", detailed)} />} nativeButton={false}>
          Open the conversation
        </Button>
      )
    case "build":
      return (
        <Button disabled={pending} onClick={() => void run(`/api/c/${id}/build`, {}, "The build has started.")}>
          <Hammer aria-hidden /> Build it
        </Button>
      )
    case "signoff":
      return (
        <Button render={<Link to={conversationPath(id, "signoff", detailed)} />} nativeButton={false}>
          Review and sign off
        </Button>
      )
  }
}

function NeedRow({ need, here, ...ctx }: Ctx & { need: Need; here: number }) {
  const look = describe(need, ctx, here)
  return (
    <li className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
      <div className="flex min-w-0 flex-1 basis-72 items-start gap-3">
        <span className={cn("grid size-9 shrink-0 place-items-center rounded-full", look.tone === "neutral" ? "bg-primary/15 text-primary" : toneClasses[look.tone].chip)}>
          <look.icon className="size-5" weight="fill" aria-hidden />
        </span>
        <div className="min-w-0">
          <p className="text-base leading-snug font-medium text-balance">{look.title}</p>
          <p className="text-muted-foreground mt-0.5 line-clamp-3 text-sm text-pretty break-words">{look.detail}</p>
        </div>
      </div>
      <NeedAction need={need} {...ctx} />
    </li>
  )
}

const nextLine = ["Next: you confirm the plan.", "Next: the factory builds it.", "Next: every part is tested, then you try it on the test site.", "Next: it goes live once it is signed off.", ""]

/**
 * The one thing that needs a person now, with its button, or a calm line saying nothing does and what comes next.
 */
export function NextBand({ reading, eta, ...ctx }: Ctx & { reading: Reading; eta: number | null }) {
  const { id, d, pending, run } = ctx
  const { parts, commands } = useNeeds(id, d.lanes)
  const rows = reading.needs.length + parts.length + commands.length
  if (rows === 0) return <CalmBand reading={reading} eta={eta} d={d} id={id} detailed={ctx.detailed} />
  const danger = reading.needs.some((n) => n.kind === "failed") || parts.some((p) => p.state === STUCK)
  return (
    <NeedsFrame label="Needs you" danger={danger}>
      <ul className="grid gap-5 [&>li+li]:border-t [&>li+li]:pt-5">
        {reading.needs
          .filter((n) => n.kind === "failed")
          .map((n) => (
            <NeedRow key={n.kind} need={n} here={reading.here} {...ctx} />
          ))}
        <PartNeeds id={id} parts={parts} access={d.access} working={d.busy || d.building} pending={pending} run={run} />
        {commands.length > 0 && (
          <li className="grid gap-3">
            <p className="text-base font-medium">Commands waiting for an OK</p>
            <CommandApprovals items={commands} />
          </li>
        )}
        {reading.needs
          .filter((n) => n.kind !== "failed")
          .map((n) => (
            <NeedRow key={n.kind} need={n} here={reading.here} {...ctx} />
          ))}
      </ul>
    </NeedsFrame>
  )
}

const waitingCopy = [
  { title: "Waiting for answers", sub: "The factory is waiting for the person who opened this conversation." },
  { title: "Waiting for confirmation", sub: "The plan is ready. Only the person who accepts this conversation can confirm it." },
  { title: "Waiting for someone to start the build", sub: "Only the person who opened this conversation, or an Operator, can start it." },
  { title: "Waiting for sign-off", sub: "Only the person who opened this conversation can sign it off." },
]

function CalmBand({ reading, eta, d, id, detailed }: { reading: Reading; eta: number | null; d: OverviewPage; id: string; detailed: boolean }) {
  const done = reading.finished
  const Glyph = done ? FlagCheckered : CheckCircle
  const wait = reading.mood === "waiting" ? waitingCopy[reading.here] : undefined
  const title = done ? "Released. Nothing is left to do." : (wait?.title ?? "Nothing needed from you")
  const sub = done ? "" : (wait?.sub ?? d.now)
  const next = nextLine[reading.here] ?? ""
  return (
    <section aria-label="Needs you" className="bg-card relative flex flex-wrap items-center justify-between gap-x-6 gap-y-2 overflow-hidden rounded-xl border p-4 md:px-5">
      {done && <span aria-hidden className="chequered pointer-events-none absolute inset-y-0 right-0 w-40 [mask-image:linear-gradient(to_left,black,transparent)]" />}
      <div className="relative flex min-w-0 flex-1 basis-72 items-start gap-3">
        <span className={cn("grid size-9 shrink-0 place-items-center rounded-full", wait ? toneClasses.neutral.chip : toneClasses.success.chip)}>
          <Glyph className="size-5" weight="fill" aria-hidden />
        </span>
        <div className="min-w-0">
          <p className="text-base leading-snug font-medium">{title}</p>
          {sub && <p className="text-muted-foreground mt-0.5 text-sm text-pretty">{sub}</p>}
        </div>
      </div>
      {done ? (
        <Button variant="outline" size="sm" className="relative" render={<Link to={conversationPath(id, "signoff", detailed)} />} nativeButton={false}>
          Read the report
        </Button>
      ) : (
        next && (
          <p className="text-muted-foreground relative text-sm">
            {next}
            {eta !== null && <span className="text-foreground font-medium tabular-nums"> About {formatDuration(eta)} left.</span>}
          </p>
        )
      )}
    </section>
  )
}
