import { CheckCircle, HandWaving, WarningOctagon } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { Approval, ProjectPage } from "@/api/types"
import { CommandApprovals } from "@/components/command-approvals"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { projectNeeds, type Need } from "@/components/project/needs"
import { plainTitle } from "@/lib/text"
import { useActions } from "@/lib/use-actions"
import { cn } from "@/lib/utils"

function Edge({ danger }: { danger?: boolean }) {
  return <span aria-hidden className={cn("absolute inset-y-0 left-0 w-1", danger ? "kerb-danger" : "kerb")} />
}

function DecisionRow({ need, run, pending }: { need: Extract<Need, { kind: "decision" }>; run: ReturnType<typeof useActions>["run"]; pending: boolean }) {
  const { item } = need
  return (
    <li className="relative flex flex-wrap items-center justify-between gap-x-6 gap-y-3 py-4 pr-4 pl-5">
      <Edge />
      <div className="flex min-w-0 flex-1 basis-72 items-start gap-3">
        <HandWaving className="text-primary mt-0.5 size-5 shrink-0" weight="fill" aria-hidden />
        <div className="min-w-0">
          <p className="text-base leading-snug font-medium text-pretty">{item.what}</p>
          <Link to={`/c/${item.request}`} className="text-muted-foreground hover:text-foreground block truncate text-sm underline-offset-2 hover:underline">
            {plainTitle(item.title)}
          </Link>
        </div>
      </div>
      {item.kind === "part" ? (
        <div className="flex flex-wrap items-center gap-2">
          <Button disabled={pending} onClick={() => void run(`/api/c/${item.request}/approve`, { lane: item.lane }, "Approved.")}>
            Approve
          </Button>
          <Confirm
            trigger={
              <Button variant="outline" disabled={pending}>
                Ask for a change
              </Button>
            }
            title="Ask for a change"
            description="This part goes back for another try with your note."
            confirmLabel="Send back"
            field={{ label: "What should change?" }}
            onConfirm={(note) => run(`/api/c/${item.request}/approve`, { lane: item.lane, sendBack: note }, "Sent back with your note.")}
          />
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-2">
          <Button disabled={pending} onClick={() => void run(`/api/c/${item.request}/signoff`, {}, "Signed off.")}>
            Sign off
          </Button>
          <Button variant="outline" render={<Link to={`/c/${item.request}/signoff`} />} nativeButton={false}>
            Look first
          </Button>
        </div>
      )}
    </li>
  )
}

function StoppedRow({ need }: { need: Extract<Need, { kind: "stopped" }> }) {
  const r = need.request
  return (
    <li className="relative flex flex-wrap items-center justify-between gap-x-6 gap-y-3 py-4 pr-4 pl-5">
      <Edge danger />
      <div className="flex min-w-0 flex-1 basis-72 items-start gap-3">
        <WarningOctagon className="text-danger mt-0.5 size-5 shrink-0" weight="fill" aria-hidden />
        <div className="min-w-0">
          <p className="text-base leading-snug font-medium text-pretty">{plainTitle(r.title)}</p>
          <p className="text-muted-foreground line-clamp-2 text-sm text-pretty">
            {r.now}
          </p>
        </div>
      </div>
      <Button variant="outline" render={<Link to={`/c/${r.id}`} />} nativeButton={false}>
        See what stopped
      </Button>
    </li>
  )
}

/**
 * The first thing on the project: what only a person can do now. Decisions and stopped conversations each come with
 * their action; commands waiting for approval join them for people who run the factory.
 */
export function NeedsYou({
  d,
  approvals,
  canStart,
  onChanged,
}: {
  d: Pick<ProjectPage, "inbox" | "requests">
  approvals: Approval[]
  canStart: boolean
  onChanged: () => void
}) {
  const { pending, run } = useActions(onChanged)
  const needs = projectNeeds(d)
  const total = needs.length + approvals.length

  if (total === 0) {
    const open = d.requests.some((r) => !r.state.startsWith("done"))
    return (
      <section aria-labelledby="needs-you">
        <h2 id="needs-you" className="text-lg font-semibold">
          Needs you
        </h2>
        <p className="text-muted-foreground mt-2 flex items-start gap-2 text-sm text-pretty">
          <CheckCircle className="text-success mt-0.5 size-4 shrink-0" weight="fill" aria-hidden />
          {open ? "Nothing is waiting for you. The factory is working, and this is where a decision shows up." : d.requests.length > 0 ? "Nothing is waiting for you and nothing is in progress." : canStart ? "Nothing yet. Start a conversation to begin." : "Nothing is waiting for you."}
        </p>
      </section>
    )
  }

  return (
    <section aria-labelledby="needs-you" className="bg-card overflow-hidden rounded-xl border shadow-xs">
      <h2 id="needs-you" className="flex items-baseline gap-2 px-5 pt-4 pb-1 text-lg font-semibold">
        Needs you
        <span className="text-muted-foreground text-sm font-normal tabular-nums">{total}</span>
      </h2>
      <ul className="divide-y">
        {needs.map((need) => (need.kind === "decision" ? <DecisionRow key={need.key} need={need} run={run} pending={pending} /> : <StoppedRow key={need.key} need={need} />))}
      </ul>
      {approvals.length > 0 && (
        <div className={cn("relative px-5 py-4", needs.length > 0 && "border-t")}>
          <h3 className="mb-3 text-sm font-medium">{approvals.length === 1 ? "A command is waiting for your approval" : `${approvals.length} commands are waiting for your approval`}</h3>
          <CommandApprovals items={approvals} showRequest edge />
        </div>
      )}
    </section>
  )
}
