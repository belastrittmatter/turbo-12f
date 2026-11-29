import { Link } from "react-router"

import { cn } from "@/lib/utils"

export const windows = [7, 30, 90]

export function windowLabel(days: number): string {
  return days === 7 ? "This week" : `Last ${days} days`
}

/** Pick how far back the numbers go. Each choice is a link, so the window is in the address. */
export function WindowSwitch({ base, days, detailed }: { base: string; days: number; detailed: boolean }) {
  return (
    <nav aria-label="Time window" className="bg-muted/60 inline-flex rounded-lg border p-0.5">
      {windows.map((w) => {
        const q = new URLSearchParams({ days: String(w) })
        if (detailed) q.set("view", "detailed")
        return (
          <Link
            key={w}
            to={`${base}?${q.toString()}`}
            replace
            aria-current={w === days ? "true" : undefined}
            className={cn(
              "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 rounded-md px-3 py-1 text-xs font-medium outline-none transition-colors focus-visible:ring-2",
              w === days && "bg-background text-foreground shadow-sm ring-1 ring-black/5 dark:ring-white/10",
            )}
          >
            {w} days
          </Link>
        )
      })}
    </nav>
  )
}
