import { Hammer, HandWaving } from "@phosphor-icons/react"
import { useId, useState, type ReactNode } from "react"

import { useApprovals } from "@/api/observer"
import type { Approval, ReqAccess, Task } from "@/api/types"
import { CommandApprovals } from "@/components/command-approvals"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { Label } from "@/components/optics/label"
import { Textarea } from "@/components/optics/textarea"
import { stateInfo, toneClasses } from "@/components/status"
import { STUCK, YOUR_OK } from "@/components/overview/stage"
import type { RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"

type Props = { id: string; lanes: Task[]; access: ReqAccess; working: boolean; pending: boolean; run: RunAction }

/** The parts and the commands that cannot go on without a person. */
export function useNeeds(id: string, lanes: Task[]): { parts: Task[]; commands: Approval[] } {
  const rawPending = useApprovals().data?.pending
  return {
    parts: lanes.filter((l) => l.state === STUCK || l.state === YOUR_OK),
    commands: Array.isArray(rawPending) ? rawPending.filter((a) => a.request === id) : [],
  }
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

function Actions({ id, lane, access, working, pending, run }: Omit<Props, "lanes"> & { lane: Task }) {
  if (lane.state === STUCK) {
    if (!lane.resumable) return <Hint>This part stopped after repeated tries. An Operator has to reset it at the command line.</Hint>
    if (!access.run) return <Hint>Only the person who opened this conversation, or an Operator, can try again.</Hint>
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

/** One row per part that waits for a person: what it is, why it waits, and what to do about it. */
export function PartNeeds({ parts, ...props }: Omit<Props, "lanes"> & { parts: Task[] }) {
  return (
    <>
      {parts.map((lane) => {
        const info = stateInfo(lane.state)
        return (
          <li key={lane.lane} className="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
            <div className="flex min-w-0 flex-1 basis-64 items-start gap-3">
              <span className={cn("mt-0.5 grid size-8 shrink-0 place-items-center rounded-full", toneClasses[info.tone].chip)}>
                <info.icon className="size-4.5" weight="bold" aria-hidden />
              </span>
              <div className="min-w-0">
                <p title={lane.title} className="line-clamp-2 text-sm leading-snug font-medium break-words">
                  {lane.title}
                </p>
                <p className={cn("text-xs font-medium", toneClasses[info.tone].text)}>{lane.state}</p>
                {lane.reason && (
                  <p title={lane.reason} className="text-muted-foreground mt-1 line-clamp-2 text-xs break-words">
                    {lane.reason}
                  </p>
                )}
              </div>
            </div>
            <Actions {...props} lane={lane} />
          </li>
        )
      })}
    </>
  )
}

/** A frame for what needs a person: a striped kerb on the left edge says "now", red when something failed. */
export function NeedsFrame({ label, danger = false, children }: { label: string; danger?: boolean; children: ReactNode }) {
  return (
    <section aria-label={label} className="bg-card relative overflow-hidden rounded-xl border shadow-xs">
      <span aria-hidden className={cn("absolute inset-y-0 left-0 w-1", danger ? "kerb-danger" : "kerb")} />
      <div className="grid gap-4 py-4 pr-4 pl-6">{children}</div>
    </section>
  )
}

/** The needs of a conversation as its own card, for pages that show nothing else about the work. */
export function NeedsYou(props: Props) {
  const { parts, commands } = useNeeds(props.id, props.lanes)
  if (parts.length === 0 && commands.length === 0) return null
  return (
    <div className="mb-4">
      <NeedsFrame label="We need you" danger={parts.some((p) => p.state === STUCK)}>
        <h2 className="flex items-center gap-2 text-base font-medium">
          <HandWaving className="size-5" aria-hidden /> We need you
        </h2>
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
