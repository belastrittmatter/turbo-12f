import { CheckCircle, HandWaving } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { InboxItem } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { useActions } from "@/lib/use-actions"
import { plainTitle } from "@/lib/text"

/** The decisions a client can answer without leaving the page: approve a finished part, ask for a change, or sign off. */
export function DecisionList({ items, onAnswered }: { items: InboxItem[]; onAnswered: () => void }) {
  const { pending, run } = useActions(onAnswered)

  if (items.length === 0) {
    return (
      <p className="text-muted-foreground flex items-center gap-2 text-sm">
        <CheckCircle className="size-4 text-emerald-500" weight="fill" aria-hidden />
        Nothing is waiting for your decision.
      </p>
    )
  }

  return (
    <ul className="divide-y">
      {items.map((item) => (
        <li key={`${item.request}-${item.kind}-${item.lane}`} className="flex flex-wrap items-center justify-between gap-3 py-3 first:pt-0 last:pb-0">
          <div className="flex min-w-0 items-start gap-3">
            <span className="grid size-8 shrink-0 place-items-center rounded-full bg-amber-500/15 text-amber-700 dark:text-amber-300">
              <HandWaving className="size-4" weight="fill" aria-hidden />
            </span>
            <div className="min-w-0">
              <p className="text-sm font-medium text-pretty">{item.what}</p>
              <Link to={`/c/${item.request}`} className="text-muted-foreground hover:text-foreground block truncate text-xs underline-offset-2 hover:underline">
                {plainTitle(item.title)}
              </Link>
            </div>
          </div>
          {item.kind === "part" ? (
            <div className="flex flex-wrap items-center gap-2">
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
            <div className="flex flex-wrap items-center gap-2">
              <Button size="sm" disabled={pending} onClick={() => void run(`/api/c/${item.request}/signoff`, {}, "Signed off.")}>
                Sign off
              </Button>
              <Button size="sm" variant="outline" render={<Link to={`/c/${item.request}/signoff`} />} nativeButton={false}>
                Look first
              </Button>
            </div>
          )}
        </li>
      ))}
    </ul>
  )
}
