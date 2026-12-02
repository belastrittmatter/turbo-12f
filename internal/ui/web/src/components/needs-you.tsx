import { Check, Hammer, HandWaving, PauseCircle } from "@phosphor-icons/react"
import { useId, useState, type ReactNode } from "react"

import { refreshLive, useLive } from "@/api/live"
import { useApprovals } from "@/api/observer"
import type { Approval, QuestionEntry, QuestionsPage, ReqAccess, Task } from "@/api/types"
import { CommandApprovals } from "@/components/command-approvals"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { Badge } from "@/components/optics/badge"
import { Label } from "@/components/optics/label"
import { Textarea } from "@/components/optics/textarea"
import { optionLetter } from "@/components/qa-history"
import { stateInfo, toneClasses } from "@/components/status"
import { STUCK, YOUR_OK } from "@/components/overview/stage"
import type { RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

/** `paused` is the line a paused conversation says ("" when it is not): its questions are read once, not polled, and nothing about it is red. */
type Props = { id: string; lanes: Task[]; access: ReqAccess; working: boolean; pending: boolean; run: RunAction; paused: string }

/** The parts and the commands that cannot go on without a person. */
export function useNeeds(id: string, lanes: Task[]): { parts: Task[]; commands: Approval[] } {
  const rawPending = useApprovals().data?.pending
  return {
    parts: lanes.filter((l) => l.state === STUCK || l.state === YOUR_OK),
    commands: Array.isArray(rawPending) ? rawPending.filter((a) => a.request === id) : [],
  }
}

const questionsPath = (id: string) => `/api/c/${id}/questions`

/** The questions a part has asked a person and nobody has answered yet. A paused conversation's are read once: only an event changes them. */
export function useLaneQuestions(id: string, paused: boolean): QuestionEntry[] {
  const rows = useLive<QuestionsPage>(questionsPath(id), paused ? 0 : 5000).data?.questions
  return Array.isArray(rows) ? rows.filter((q) => Boolean(q.lane) && q.status === "open" && Array.isArray(q.options)) : []
}

export function laneQuestion(questions: QuestionEntry[], lane: string): QuestionEntry | undefined {
  return questions.filter((q) => q.lane === lane).at(-1)
}

function Hint({ children }: { children: string }) {
  return <p className="text-muted-foreground max-w-xs text-xs text-pretty">{children}</p>
}

function TryAgain({ id, disabled, run }: { id: string; disabled: boolean; run: RunAction }) {
  const [note, setNote] = useState(false)
  const [text, setText] = useState("")
  const fieldId = useId()
  return (
    <div className="grid w-full gap-2 sm:w-auto sm:justify-items-end">
      {note && (
        <div className="grid w-full gap-1.5 sm:w-72">
          <Label htmlFor={fieldId}>Tell the factory something that helps</Label>
          <Textarea id={fieldId} value={text} onChange={(e) => setText(e.target.value)} rows={3} autoFocus />
        </div>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {!note && (
          <Button variant="ghost" size="sm" onClick={() => setNote(true)}>
            Add a note
          </Button>
        )}
        <Button
          size="sm"
          disabled={disabled}
          onClick={() =>
            void run(`/api/c/${id}/build`, { text }, "The factory is trying again.").then((ok) => {
              if (ok) {
                setText("")
                setNote(false)
              }
            })
          }
        >
          <Hammer aria-hidden /> Try again
        </Button>
      </div>
    </div>
  )
}

/** The answer restarts the part, which waits until the parts being built stop; the person can write it meanwhile. */
function LaneQuestion({ id, question, working, pending, run }: { id: string; question: QuestionEntry; working: boolean; pending: boolean; run: RunAction }) {
  const [picked, setPicked] = useState("")
  const [text, setText] = useState("")
  const fieldId = useId()
  const answer = text.trim() || picked
  const hasOptions = question.options.length > 0
  return (
    <div className="grid w-full min-w-0 gap-3">
      <p className="text-sm font-medium text-pretty break-words">{question.text}</p>
      {hasOptions && (
        <div role="group" aria-label="Options" className="grid gap-2 sm:grid-cols-2">
          {question.options.map((option, i) => {
            const chosen = picked === option.label && !text.trim()
            return (
              <button
                key={`${i}-${option.label}`}
                type="button"
                disabled={pending}
                aria-pressed={chosen}
                onClick={() => {
                  setPicked(option.label)
                  setText("")
                }}
                className={cn(
                  "focus-visible:ring-ring/50 flex items-start gap-2.5 rounded-xl border p-3 text-left outline-none transition-colors focus-visible:ring-2 disabled:opacity-60",
                  chosen ? "border-foreground/60 bg-secondary" : "bg-muted/25 hover:bg-accent/60 hover:border-foreground/30",
                )}
              >
                <span className={cn("grid size-6 shrink-0 place-items-center rounded-md text-xs font-semibold", chosen ? "bg-foreground text-background" : "bg-muted text-muted-foreground")}>
                  {chosen ? <Check className="size-3.5" weight="bold" aria-hidden /> : optionLetter(i)}
                </span>
                <span className="grid min-w-0 flex-1 gap-1">
                  <span className="flex flex-wrap items-center gap-1.5">
                    <span className="text-sm font-semibold break-words">{option.label}</span>
                    {option.recommended && (
                      <Badge variant="secondary" className="text-[0.625rem]">
                        Recommended
                      </Badge>
                    )}
                  </span>
                  {option.description && <small className="text-muted-foreground text-xs text-pretty break-words">{option.description}</small>}
                </span>
              </button>
            )
          })}
        </div>
      )}
      <div className="grid gap-1.5">
        <Label htmlFor={fieldId}>{hasOptions ? "Or answer in your own words" : "Your answer"}</Label>
        <Textarea id={fieldId} value={text} onChange={(e) => setText(e.target.value)} rows={3} disabled={pending} />
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          size="sm"
          disabled={working || pending || !answer}
          onClick={() =>
            void run(`/api/c/${id}/build`, { text: answer }, "Answer sent. The factory is going on.").then((ok) => {
              if (ok) {
                setPicked("")
                setText("")
                refreshLive(questionsPath(id))
              }
            })
          }
        >
          <Hammer aria-hidden /> Send answer and go on
        </Button>
        {working && <Hint>You can send it once the parts being built stop.</Hint>}
      </div>
    </div>
  )
}

function Actions({ id, lane, question, access, working, pending, run }: Omit<Props, "lanes"> & { lane: Task; question?: QuestionEntry }) {
  if (lane.state === STUCK) {
    if (!lane.resumable) return <Hint>This part waits for the factory. Try again from the conversation when it stops.</Hint>
    if (!access.run) return <Hint>Only the person who opened this conversation, or an Operator, can try again.</Hint>
    if (question) return <LaneQuestion id={id} question={question} working={working} pending={pending} run={run} />
    return <TryAgain id={id} disabled={working || pending} run={run} />
  }
  if (!access.acceptor) return <Hint>Only the person who opened this conversation can give this OK.</Hint>
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Confirm
        trigger={
          <Button variant="outline" size="sm" disabled={pending}>
            Send back
          </Button>
        }
        title={`Send back “${lane.title}”`}
        description="This part goes back for another try with your note."
        confirmLabel="Send back"
        field={{ label: "What should change?" }}
        onConfirm={(note) => run(`/api/c/${id}/approve`, { lane: lane.lane, sendBack: note }, "Sent back with your note. Press Build it to continue.")}
      />
      <Button size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/approve`, { lane: lane.lane }, "Approved. Press Build it to continue.")}>
        Approve
      </Button>
    </div>
  )
}

function PartNeed({ lane, ...props }: Omit<Props, "lanes"> & { lane: Task }) {
  const questions = useLaneQuestions(props.id, props.paused !== "")
  const question = lane.state === STUCK && props.access.run && lane.resumable ? laneQuestion(questions, lane.lane) : undefined
  const paused = props.paused !== ""
  const info = paused ? { tone: "neutral" as const, icon: PauseCircle } : stateInfo(question ? YOUR_OK : lane.state)
  const asking = question !== undefined
  return (
    <li className={cn(asking ? "grid gap-3" : "flex flex-wrap items-start justify-between gap-x-6 gap-y-3")}>
      <div className="flex min-w-0 flex-1 basis-64 items-start gap-3">
        <span className={cn("mt-0.5 grid size-8 shrink-0 place-items-center rounded-full", toneClasses[info.tone].chip)}>
          <info.icon className="size-4.5" weight="bold" aria-hidden />
        </span>
        <div className="min-w-0">
          <Tip label={lane.title}>
            <p className="line-clamp-2 text-sm leading-snug font-medium break-words">{lane.title}</p>
          </Tip>
          <p className={cn("text-xs font-medium", toneClasses[info.tone].text)}>{asking ? "Waiting for your answer" : paused ? "Paused" : lane.state}</p>
          {lane.reason && !asking && (
            <Tip label={lane.reason}>
              <p className="text-muted-foreground mt-1 line-clamp-2 text-xs break-words">{lane.reason}</p>
            </Tip>
          )}
        </div>
      </div>
      <div className={cn(asking && "min-w-0 sm:pl-11")}>
        <Actions {...props} lane={lane} question={question} />
      </div>
    </li>
  )
}

/** One row per part that waits for a person: what it is, why it waits, and what to do about it. */
export function PartNeeds({ parts, ...props }: Omit<Props, "lanes"> & { parts: Task[] }) {
  return (
    <>
      {parts.map((lane) => (
        <PartNeed key={lane.lane} lane={lane} {...props} />
      ))}
    </>
  )
}

/** A frame for what needs a person: a striped kerb on the left edge says "now", red when something failed; a paused conversation's has none. */
export function NeedsFrame({ label, danger = false, quiet = false, children }: { label: string; danger?: boolean; quiet?: boolean; children: ReactNode }) {
  return (
    <section aria-label={label} className="bg-card relative overflow-hidden rounded-xl border shadow-xs">
      {!quiet && <span aria-hidden className={cn("absolute inset-y-0 left-0 w-1", danger ? "kerb-danger" : "kerb")} />}
      <div className="grid gap-4 py-4 pr-4 pl-6">{children}</div>
    </section>
  )
}

/** The needs of a conversation as its own card, for pages that show nothing else about the work. */
export function NeedsYou(props: Props) {
  const { parts, commands } = useNeeds(props.id, props.lanes)
  const questions = useLaneQuestions(props.id, props.paused !== "")
  if (parts.length === 0 && commands.length === 0) return null
  const failing = props.paused === "" && parts.some((p) => p.state === STUCK && !laneQuestion(questions, p.lane))
  const label = props.paused ? "Paused" : "We need you"
  return (
    <div className="mb-4">
      <NeedsFrame label={label} danger={failing} quiet={props.paused !== ""}>
        <h2 className="flex items-center gap-2 text-base font-medium">
          {props.paused ? <PauseCircle className="size-5" aria-hidden /> : <HandWaving className="size-5" aria-hidden />} {label}
        </h2>
        {props.paused && <p className="text-muted-foreground -mt-2 text-sm text-pretty">{props.paused}</p>}
        {commands.length > 0 && (
          <section aria-labelledby="needs-you-commands" className="grid gap-3">
            <h3 id="needs-you-commands" className="text-sm font-medium">
              Commands waiting for an OK
            </h3>
            <CommandApprovals items={commands} />
          </section>
        )}
        {parts.length > 0 && (
          <ul className={cn("grid gap-4", commands.length > 0 && "border-t pt-4")}>
            <PartNeeds {...props} parts={parts} />
          </ul>
        )}
      </NeedsFrame>
    </div>
  )
}
