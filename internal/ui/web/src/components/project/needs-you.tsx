import { CheckCircle } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { Approval, InboxItem, ProjectPage } from "@/api/types"
import { CommandApprovals } from "@/components/command-approvals"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { projectNeeds, type Need } from "@/components/project/needs"
import { EmptyLine } from "@/components/project/standing"
import { useLanding } from "@/lib/landing"
import { plainTitle } from "@/lib/text"
import { useActions } from "@/lib/use-actions"
import { cn } from "@/lib/utils"

const rowClass = "relative flex flex-wrap items-center justify-between gap-x-6 gap-y-2 py-3 pr-4 pl-5"

function Edge({ danger, warn }: { danger?: boolean; warn?: boolean }) {
  return <span aria-hidden className={cn("absolute inset-y-0 left-0 w-1", danger ? "kerb-danger" : warn ? "bg-warning" : "kerb")} />
}

function KeyRow({ item }: { item: InboxItem }) {
  return (
    <li className={rowClass}>
      <Edge warn />
      <div className="min-w-0 flex-1 basis-64">
        <p className="truncate font-medium">{item.what}</p>
        <p className="text-muted-foreground font-mono text-xs break-all">{(item.vars ?? []).join(", ")}</p>
      </div>
      <Button size="sm" render={<Link to={item.link ?? "/"} />} nativeButton={false}>
        Add key
      </Button>
    </li>
  )
}

function DecisionRow({ need, run, pending }: { need: Extract<Need, { kind: "decision" }>; run: ReturnType<typeof useActions>["run"]; pending: boolean }) {
  const { item } = need
  const landing = useLanding()
  return (
    <li className={rowClass}>
      <Edge />
      <div className="min-w-0 flex-1 basis-64">
        <Link to={landing(item.request)} className="block truncate font-medium underline-offset-4 hover:underline">
          {plainTitle(item.title)}
        </Link>
        <p className="text-muted-foreground truncate text-sm">{item.kind === "part" ? item.what : "Ready to sign off"}</p>
      </div>
      {item.kind === "part" ? (
        <div className="flex items-center gap-2">
          <Button size="sm" disabled={pending} onClick={() => void run(`/api/c/${item.request}/approve`, { lane: item.lane }, "Approved.")}>
            Approve
          </Button>
          <Confirm
            trigger={
              <Button size="sm" variant="outline" disabled={pending}>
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
        <Button size="sm" render={<Link to={`/c/${item.request}/signoff`} />} nativeButton={false}>
          Review
        </Button>
      )}
    </li>
  )
}

function StoppedRow({ need }: { need: Extract<Need, { kind: "stopped" }> }) {
  const r = need.request
  const landing = useLanding()
  return (
    <li className={rowClass}>
      <Edge danger />
      <div className="min-w-0 flex-1 basis-64">
        <p className="truncate font-medium">{plainTitle(r.title)}</p>
        <p className="text-muted-foreground line-clamp-1 text-sm text-pretty">{r.now}</p>
      </div>
      <Button size="sm" variant="outline" render={<Link to={landing(r.id)} />} nativeButton={false}>
        See what stopped
      </Button>
    </li>
  )
}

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
    const none = d.requests.length === 0 && canStart
    return (
      <section aria-labelledby="needs-you" className="space-y-2">
        <h2 id="needs-you" className="text-sm font-medium">
          Needs you
        </h2>
        <EmptyLine icon={CheckCircle} tone="success">
          {none ? "Nothing yet" : "Nothing is waiting for you"}
        </EmptyLine>
      </section>
    )
  }

  return (
    <section aria-labelledby="needs-you" className="bg-card overflow-hidden rounded-xl border shadow-xs">
      <h2 id="needs-you" className="flex items-baseline gap-2 px-5 pt-4 pb-2 text-sm font-medium">
        Needs you
        <span className="text-muted-foreground text-xs font-normal tabular-nums">{total}</span>
      </h2>
      <ul className="divide-y border-t">
        {needs.map((need) => {
          if (need.kind === "stopped") return <StoppedRow key={need.key} need={need} />
          if (need.item.kind === "key") return <KeyRow key={need.key} item={need.item} />
          return <DecisionRow key={need.key} need={need} run={run} pending={pending} />
        })}
      </ul>
      {approvals.length > 0 && (
        <div className={cn("relative px-5 py-3", needs.length > 0 && "border-t")}>
          <h3 className="mb-2 flex items-baseline gap-2 text-sm font-medium">
            Commands
            <span className="text-muted-foreground text-xs font-normal tabular-nums">{approvals.length}</span>
          </h3>
          <CommandApprovals items={approvals} showRequest edge />
        </div>
      )}
    </section>
  )
}
