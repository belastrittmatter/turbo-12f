import { CaretUp, ChatCircleText, CheckCircle, FlagCheckered, Hammer, PauseCircle, Rocket, SealCheck, WarningOctagon, type Icon } from "@phosphor-icons/react"
import { useId, useState, type ReactNode } from "react"
import { Link } from "react-router"

import type { ConversationPage, OverviewPage } from "@/api/types"
import { CommandApprovals } from "@/components/command-approvals"
import { ConnectGate, useCan } from "@/components/connect-gate"
import { laneQuestion, NeedsFrame, PartNeeds, useLaneQuestions, useNeeds } from "@/components/needs-you"
import { Button } from "@/components/optics/button"
import { AskPanel } from "@/components/overview/actions/ask-panel"
import { ConfirmPanel, mockComesFirst } from "@/components/overview/actions/confirm-panel"
import { retryFailed } from "@/components/overview/actions/use-retry-failed"
import { STUCK, type Need, type Reading } from "@/components/overview/stage"
import { ReleaseButtons } from "@/components/signoff/verdict-card"
import { toneClasses, type Tone } from "@/components/status"
import { classifyError, type ErrorPhase } from "@/lib/error-guidance"
import { formatDuration } from "@/lib/format"
import { conversationPath } from "@/lib/request-tabs"
import type { RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"

type Ctx = {
  id: string
  d: OverviewPage
  detailed: boolean
  pending: boolean
  pendingPath: string | null
  run: RunAction
  operator: boolean
  /** What the conversation page knows and the overview does not; null until it has loaded. */
  conv: ConversationPage | null
  /** The project name being typed for the plan, shared by the plan form and "try again". */
  name: string
  setName: (v: string) => void
}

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
        detail: ctx.conv?.questions?.[0]?.text ?? "Nothing is built until the plan is agreed.",
      }
    case "confirm":
      return ctx.conv && mockComesFirst(ctx.conv, false)
        ? { icon: SealCheck, tone: "neutral", title: "Look at the mock, then confirm the plan", detail: "Approve the screens as drawn, or send what should change. Nothing is built until you confirm." }
        : { icon: SealCheck, tone: "neutral", title: "Check the plan and confirm it", detail: ctx.conv?.plan?.summary || "Nothing is built until you confirm." }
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

type Panel = { open: boolean; toggle: () => void; id: string }

function PanelButton({ panel, children, variant }: { panel: Panel; children: ReactNode; variant?: "outline" }) {
  return (
    <Button variant={variant} aria-expanded={panel.open} aria-controls={panel.id} onClick={panel.toggle}>
      {panel.open ? (
        <>
          <CaretUp aria-hidden /> Close
        </>
      ) : (
        children
      )}
    </Button>
  )
}

function NeedAction({ need, panel, ...ctx }: Ctx & { need: Need; panel: Panel; here: number }) {
  const { id, detailed, run, conv } = ctx
  // Building and retrying start the agent: without a connected AI the server refuses, so the button is off.
  const aiOff = !useCan().startConversation.allowed
  const pending = ctx.pending || aiOff
  const open = (label: string, variant?: "outline") => (
    <Button variant={variant} render={<Link to={conversationPath(id, "", detailed)} />} nativeButton={false}>
      {label}
    </Button>
  )
  switch (need.kind) {
    case "ask":
      return conv ? <PanelButton panel={panel}>{conv.questions && conv.questions.length > 0 ? "Answer here" : "Reply here"}</PanelButton> : open("Answer the questions")
    case "confirm":
      return conv ? <PanelButton panel={panel}>{mockComesFirst(conv, false) ? "Review the mock" : "Review the plan"}</PanelButton> : open("Review the plan")
    case "failed": {
      const early = ctx.here < 2 && conv ? retryFailed(conv, id, ctx.name, run) : null
      if (early)
        return (
          <Button disabled={pending} onClick={early.retry}>
            <Hammer aria-hidden /> {early.label}
          </Button>
        )
      return need.retry ? (
        <Button disabled={pending} onClick={() => void run(`/api/c/${id}/build`, {}, "The factory is trying again.")}>
          <Hammer aria-hidden /> Try again
        </Button>
      ) : (
        open("Open the conversation", "outline")
      )
    }
    case "build":
      return (
        <Button disabled={pending} onClick={() => void run(`/api/c/${id}/build`, {}, conv && conv.lanes.length > 0 ? "The build continues." : "The build has started.")}>
          <Hammer aria-hidden /> {conv && conv.lanes.length > 0 ? "Continue build" : "Build it"}
        </Button>
      )
    case "signoff": {
      const can = conv?.releaseActions
      const any = can && (can.canSignOff || can.canRelease || can.canHold)
      return (
        <div className="flex flex-wrap items-center gap-2">
          {any && <ReleaseButtons d={can} id={id} pending={pending} run={run} size="default" />}
          <Button variant={any ? "ghost" : "default"} render={<Link to={conversationPath(id, "signoff", detailed)} />} nativeButton={false}>
            {any ? "See what changed" : "Review and sign off"}
          </Button>
        </div>
      )
    }
  }
}

function NeedPanel({ need, ctx }: { need: Need; ctx: Ctx }): ReactNode {
  const { id, conv, pendingPath, run, name, setName } = ctx
  if (!conv) return null
  if (need.kind === "ask") return <AskPanel id={id} conv={conv} pendingPath={pendingPath} run={run} />
  if (need.kind === "confirm") return <ConfirmPanel id={id} conv={conv} pendingPath={pendingPath} run={run} name={name} onNameChange={setName} />
  return null
}

function NeedRow({ need, here, ...ctx }: Ctx & { need: Need; here: number }) {
  const look = describe(need, ctx, here)
  const can = useCan().startConversation
  const [open, setOpen] = useState(false)
  const panelId = useId()
  const panel: Panel = { open, toggle: () => setOpen((v) => !v), id: panelId }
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
      <NeedAction need={need} here={here} panel={panel} {...ctx} />
      {!can.allowed && (need.kind === "build" || need.kind === "failed") && (
        <ConnectGate reason={can.reason ?? "Connect agy or omp under Your connections to start a conversation."} action="Connect an AI" className="basis-full md:pl-12" />
      )}
      {open && (
        <div id={panelId} className="basis-full pt-1 md:pl-12">
          <NeedPanel need={need} ctx={ctx} />
        </div>
      )}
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
  const paused = d.waitPaused ? d.now : ""
  const questions = useLaneQuestions(id, paused !== "")
  const rows = reading.needs.length + parts.length + commands.length
  if (rows === 0) return <CalmBand reading={reading} eta={eta} d={d} id={id} detailed={ctx.detailed} />
  const danger = paused === "" && (reading.needs.some((n) => n.kind === "failed") || parts.some((p) => p.state === STUCK && !laneQuestion(questions, p.lane)))
  return (
    <NeedsFrame label={paused ? "Paused" : "Needs you"} danger={danger} quiet={paused !== ""}>
      {paused && (
        <div className="flex items-start gap-3">
          <span className={cn("grid size-8 shrink-0 place-items-center rounded-full", toneClasses.neutral.chip)}>
            <PauseCircle className="size-4.5" weight="bold" aria-hidden />
          </span>
          <div className="min-w-0">
            <p className="text-base leading-snug font-medium">Paused</p>
            <p className="text-muted-foreground mt-0.5 text-sm text-pretty">{paused}</p>
          </div>
        </div>
      )}
      <ul className="grid gap-5 [&>li+li]:border-t [&>li+li]:pt-5">
        {reading.needs
          .filter((n) => n.kind === "failed")
          .map((n) => (
            <NeedRow key={n.kind} need={n} here={reading.here} {...ctx} />
          ))}
        <PartNeeds id={id} parts={parts} access={d.access} working={d.busy || d.building} pending={pending} run={run} paused={paused} />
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
  const Glyph = done ? FlagCheckered : d.waitPaused ? PauseCircle : CheckCircle
  const wait = reading.mood === "waiting" ? waitingCopy[reading.here] : undefined
  const title = done ? "Released. Nothing is left to do." : d.waitPaused ? "Paused" : (wait?.title ?? "Nothing needed from you")
  const sub = done ? "" : d.waitPaused ? d.now : (wait?.sub ?? d.now)
  const next = nextLine[reading.here] ?? ""
  return (
    <section aria-label="Needs you" className="bg-card relative flex flex-wrap items-center justify-between gap-x-6 gap-y-2 overflow-hidden rounded-xl border p-4 md:px-5">
      {done && <span aria-hidden className="chequered pointer-events-none absolute inset-y-0 right-0 w-40 [mask-image:linear-gradient(to_left,black,transparent)]" />}
      <div className="relative flex min-w-0 flex-1 basis-72 items-start gap-3">
        <span className={cn("grid size-9 shrink-0 place-items-center rounded-full", wait || d.waitPaused ? toneClasses.neutral.chip : toneClasses.success.chip)}>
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
