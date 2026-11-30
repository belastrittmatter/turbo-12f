import { useRef, useState } from "react"

import type { ActivityPage } from "@/api/types"
import { Skeleton } from "@/components/optics/skeleton"
import { ActivityFeed } from "@/components/person/activity-feed"
import { HeatLegend, HeatMap } from "@/components/person/heat-map"
import { kindCount, kindOrder } from "@/lib/heat-map"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"

function YearSwitcher({ years, year, onYear }: { years: number[]; year: number; onYear: (year: number) => void }) {
  const options = [{ value: 0, label: "Last 52 weeks" }, ...years.map((y) => ({ value: y, label: String(y) }))]
  return (
    <nav aria-label="Year" className="-mx-1 flex max-w-full gap-1 overflow-x-auto px-1 py-1">
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-current={o.value === year ? "true" : undefined}
          onClick={() => onYear(o.value)}
          className={cn(
            "focus-visible:ring-ring/50 shrink-0 cursor-pointer rounded-md px-3 py-1.5 text-left text-sm whitespace-nowrap outline-none focus-visible:ring-2",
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
export function ActivitySection({ path, label, feed = true, emptyFeed }: { path: string; label: string; feed?: boolean; emptyFeed?: string }) {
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
  const span = data.year === 0 ? "in the last 52 weeks" : `in ${data.year}`
  const counts = kindOrder.flatMap((k) => (data.kinds[k] ? [kindCount(k, data.kinds[k] ?? 0)] : []))
  const change = (y: number) => {
    setYear(y)
    setDay(null)
  }

  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-6">
      <section aria-label={label} className="grid grid-cols-[minmax(0,1fr)] gap-3">
        <div className="flex flex-wrap items-start justify-between gap-x-6 gap-y-2">
          <div className="min-w-0">
            <h2 className="text-base font-semibold">
              <span className="tabular-nums">{data.total}</span> {data.total === 1 ? "action" : "actions"} {span}
            </h2>
            {counts.length > 0 && <p className="text-muted-foreground mt-0.5 text-sm text-pretty">{counts.join(" · ")}</p>}
          </div>
          <YearSwitcher years={data.years} year={data.year} onYear={change} />
        </div>
        <div className="rounded-lg border p-3">
          <HeatMap page={data} selected={day} onSelect={feed ? setDay : undefined} label={label} />
          <HeatLegend className="mt-1 justify-end" />
        </div>
      </section>
      {feed && <ActivityFeed items={data.feed} day={day} onClearDay={() => setDay(null)} hasMore={data.feedHasMore} empty={emptyFeed ?? "Nothing to show here yet."} />}
    </div>
  )
}
