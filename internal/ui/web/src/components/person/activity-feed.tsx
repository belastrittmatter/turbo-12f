import { ChatCenteredText, ChatCircleDots, ChatsCircle, ListChecks, RocketLaunch, SealCheck, Ticket, X } from "@phosphor-icons/react"
import type { ComponentType } from "react"
import { Link } from "react-router"

import type { ActivityItem, ActivityKind } from "@/api/types"
import { Button } from "@/components/optics/button"
import { formatMonth, formatShort } from "@/lib/heat-map"
import { plainTitle } from "@/lib/text"

const icons: Record<ActivityKind, ComponentType<{ className?: string; "aria-hidden"?: boolean }>> = {
  conversation: ChatsCircle,
  answer: ChatCenteredText,
  plan: ListChecks,
  signoff: SealCheck,
  release: RocketLaunch,
  ticket: Ticket,
  comment: ChatCircleDots,
}

/** "Answered in", "Replied 3 times in": what was done, up to the thing it was done to. */
function verb(kind: ActivityKind, n: number): string {
  switch (kind) {
    case "conversation":
      return "Started the conversation"
    case "answer":
      return n === 1 ? "Answered in" : `Answered ${n} times in`
    case "plan":
      return "Confirmed the plan of"
    case "signoff":
      return "Signed off"
    case "release":
      return "Released"
    case "ticket":
      return "Filed the ticket"
    case "comment":
      return n === 1 ? "Commented on" : `Commented ${n} times on`
  }
}

/** Where the thing lives in the app. */
function hrefOf(item: ActivityItem): string | null {
  switch (item.kind) {
    case "ticket":
    case "comment":
      return item.project ? `/p/${encodeURIComponent(item.project)}/board` : null
    case "signoff":
      return item.ref ? `/c/${encodeURIComponent(item.ref)}/signoff` : null
    default:
      return item.ref ? `/c/${encodeURIComponent(item.ref)}` : null
  }
}

function ItemRow({ item }: { item: ActivityItem }) {
  const Icon = icons[item.kind]
  const href = hrefOf(item)
  const title = plainTitle(item.title ?? "") || (item.kind === "ticket" || item.kind === "comment" ? "a ticket" : "a conversation")
  return (
    <li className="flex items-start gap-3 py-2.5">
      <Icon aria-hidden className="text-muted-foreground mt-0.5 size-4 shrink-0" />
      <p className="flex min-w-0 flex-1 items-baseline gap-1 text-sm">
        <span className="shrink-0">{verb(item.kind, item.count)}</span>
        {href ? (
          <Link to={href} className="min-w-0 truncate font-medium underline-offset-4 hover:underline">
            {title}
          </Link>
        ) : (
          <span className="min-w-0 truncate font-medium">{title}</span>
        )}
        {item.project && <span className="text-muted-foreground shrink-0">in {item.project}</span>}
      </p>
      <time dateTime={item.date} className="text-muted-foreground shrink-0 text-xs">
        {formatShort(item.date).replace(/^\w+, /, "")}
      </time>
    </li>
  )
}

/** What someone did, newest first, a heading per month like GitHub's. `day` narrows it to one day of the graph. */
export function ActivityFeed({ items, day, onClearDay, hasMore, empty }: { items: ActivityItem[]; day: string | null; onClearDay: () => void; hasMore: boolean; empty: string }) {
  const shown = day ? items.filter((i) => i.date === day) : items
  const months: { month: string; items: ActivityItem[] }[] = []
  for (const item of shown) {
    const month = formatMonth(item.date)
    const last = months.at(-1)
    if (last?.month === month) last.items.push(item)
    else months.push({ month, items: [item] })
  }
  return (
    <section aria-label="Recent activity" className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <div className="flex min-h-8 items-center justify-between gap-3">
        <h2 className="text-base font-semibold">{day ? `Activity on ${formatShort(day)}` : "Recent activity"}</h2>
        {day && (
          <Button type="button" variant="ghost" size="sm" onClick={onClearDay}>
            <X aria-hidden /> Show all
          </Button>
        )}
      </div>
      {months.length === 0 ? (
        <p className="text-muted-foreground text-sm">{empty}</p>
      ) : (
        months.map((m) => (
          <div key={m.month}>
            <h3 className="text-muted-foreground flex items-center gap-3 text-sm font-medium">
              <span>{m.month}</span>
              <span aria-hidden className="bg-border h-px flex-1" />
            </h3>
            <ul className="divide-border divide-y">
              {m.items.map((item) => (
                <ItemRow key={`${item.date}-${item.kind}-${item.ref}-${item.project}`} item={item} />
              ))}
            </ul>
          </div>
        ))
      )}
      {hasMore && !day && <p className="text-muted-foreground text-xs">Showing the latest {items.length}. Pick another year to see earlier work.</p>}
    </section>
  )
}
