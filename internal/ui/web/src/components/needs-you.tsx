import { Hammer, HandWaving } from "@phosphor-icons/react"
import { useId, useState } from "react"

import { useApprovals } from "@/api/observer"
import type { ReqAccess, Task } from "@/api/types"
import { CommandApprovals } from "@/components/command-approvals"
import { Button } from "@/components/optics/button"
import { Label } from "@/components/optics/label"
import { Textarea } from "@/components/optics/textarea"
import { Confirm } from "@/components/confirm"
import { StateChip } from "@/components/status"
import { Tile } from "@/components/ui-kit"
import type { RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"

const STUCK = "Stuck: needs you"
const YOUR_OK = "Waiting for your OK"

const tip = "The parts and commands the factory cannot finish without a person. What you can do depends on your role."

type Props = { id: string; lanes: Task[]; access: ReqAccess; working: boolean; pending: boolean; run: RunAction }

function needsYou(lanes: Task[]): Task[] {
  return lanes.filter((l) => l.state === STUCK || l.state === YOUR_OK)
}

function Reason({ text }: { text: string }) {
  if (!text) return null
  return (
    <p title={text} className="text-muted-foreground line-clamp-3 text-sm break-words">
      {text}
    </p>
  )
}

function Hint({ children }: { children: string }) {
  return <p className="text-muted-foreground text-sm text-pretty">{children}</p>
}

function TryAgain({ id, disabled, run }: { id: string; disabled: boolean; run: RunAction }) {
  const [text, setText] = useState("")
  const fieldId = useId()
  return (
    <div className="grid gap-2">
      <Label htmlFor={fieldId}>Tell the factory something that helps (optional)</Label>
      <Textarea id={fieldId} value={text} onChange={(e) => setText(e.target.value)} rows={3} />
      <Button
        className="w-fit"
        disabled={disabled}
        onClick={() =>
          void run(`/api/c/${id}/build`, { text }, "The factory is trying again.").then((ok) => {
            if (ok) setText("")
          })
        }
      >
        <Hammer aria-hidden /> Try again
      </Button>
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
      <Button disabled={pending} onClick={() => void run(`/api/c/${id}/approve`, { lane: lane.lane }, "Approved. Press Build it to continue.")}>
        Approve
      </Button>
      <Confirm
        trigger={
          <Button variant="outline" disabled={pending}>
            Send back
          </Button>
        }
        title={`Send back “${lane.title}”`}
        description="This part goes back for another try with your note."
        confirmLabel="Send back"
        field={{ label: "What should change?" }}
        onConfirm={(note) => run(`/api/c/${id}/approve`, { lane: lane.lane, sendBack: note }, "Sent back with your note. Press Build it to continue.")}
      />
    </div>
  )
}

export function NeedsYou(props: Props) {
  const items = needsYou(props.lanes)
  const rawPending = useApprovals().data?.pending
  const commands = Array.isArray(rawPending) ? rawPending.filter((a) => a.request === props.id) : []
  if (items.length === 0 && commands.length === 0) return null
  return (
    <div className="mb-4">
      <Tile id="needs-you" info={tip} title="We need you" icon={<HandWaving aria-hidden />}>
        {commands.length > 0 && (
          <section aria-labelledby="needs-you-commands" className="grid gap-3">
            <h3 id="needs-you-commands" className="text-sm font-medium">
              Commands waiting for an OK
            </h3>
            <CommandApprovals items={commands} />
          </section>
        )}
        {items.length > 0 && (
          <ul className={cn("grid gap-4 divide-y", commands.length > 0 && "border-t pt-4")}>
            {items.map((lane) => (
              <li key={lane.lane} className="grid gap-2 pt-4 first:pt-0">
                <div className="flex items-start justify-between gap-3">
                  <p title={lane.title} className="line-clamp-2 text-sm leading-snug font-medium break-words">
                    {lane.title}
                  </p>
                  <StateChip state={lane.state} className="shrink-0" />
                </div>
                <Reason text={lane.reason} />
                <Actions {...props} lane={lane} />
              </li>
            ))}
          </ul>
        )}
      </Tile>
    </div>
  )
}
