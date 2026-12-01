import { useRef, useState } from "react"

import type { ActivityKind, ActivityPage } from "@/api/types"
import { Skeleton } from "@/components/optics/skeleton"
import { ActivityFeed } from "@/components/person/activity-feed"
import { HeatLegend, HeatMap } from "@/components/person/heat-map"
import { MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { formatNumber } from "@/lib/format"
import { kindOrder } from "@/lib/heat-map"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"

const kindLabels: Record<ActivityKind, string> = {
  conversation: "Conversations",
  answer: "Answers",
  plan: "Plans",
  signoff: "Sign-offs",
  release: "Releases",
  ticket: "Tickets",
  comment: "Comments",
}

function YearSwitcher({ years, year, onYear }: { years: number[]; year: number; onYear: (year: number) => void }) {
  const options = [{ value: 0, label: "Last 52 weeks" }, ...years.map((y) => ({ value: y, label: String(y) }))]
  return (
    <nav aria-label="Year" className="-mx-1 flex max-w-full gap-1 overflow-x-auto px-1">
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-current={o.value === year ? "true" : undefined}
          onClick={() => onYear(o.value)}
          className={cn(
            "focus-visible:ring-ring/50 shrink-0 rounded-md px-2.5 py-1 text-left text-xs whitespace-nowrap outline-none focus-visible:ring-2",
            o.value === year ? "bg-primary text-primary-foreground font-medium" : "text-muted-foreground hover:bg-accent hover:text-foreground",
          )}
        >
          {o.label}
        </button>
      ))}
    </nav>
  )
}

/**
 * The heat map with its year switcher and, for a person, the feed below it. `path` is the activity endpoint; what it
 * returns is already limited to what the viewer may see.
 */
export function ActivitySection({ path, label, feed = true }: { path: string; label: string; feed?: boolean }) {
  const [year, setYear] = useState(0)
  const [day, setDay] = useState<string | null>(null)
  const page = usePage<ActivityPage>(`${path}?year=${year}`, 0)
  // Keep the last answer on screen while the next year loads, so the graph does not blink out.
  const last = useRef<ActivityPage | null>(null)
  if (page.data) last.current = page.data
  const data = page.data ?? last.current

  if (!data) {
    return page.error ? null : <Skeleton className="h-44 w-full" />
  }
  const kinds = kindOrder.filter((k) => data.kinds[k])
  const change = (y: number) => {
    setYear(y)
    setDay(null)
  }

  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
      <Tile id="activity" title="Activity" action={<YearSwitcher years={data.years} year={data.year} onYear={change} />}>
        <MetricRow label="Counts" className="[&>*]:border-b-0 sm:auto-cols-fr sm:grid-flow-col sm:grid-cols-none">
          <MetricCell label="Actions" value={formatNumber(data.total)} />
          {kinds.map((k) => (
            <MetricCell key={k} label={kindLabels[k]} value={formatNumber(data.kinds[k] ?? 0)} />
          ))}
        </MetricRow>
        <div>
          <HeatMap page={data} selected={day} onSelect={feed ? setDay : undefined} label={label} />
          <HeatLegend className="mt-1 justify-end" />
        </div>
      </Tile>
      {feed && <ActivityFeed items={data.feed} day={day} onClearDay={() => setDay(null)} hasMore={data.feedHasMore} />}
    </div>
  )
}
