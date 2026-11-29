import type { ReactNode } from "react"

import { cn } from "@/lib/utils"

/**
 * One measurement: what it is and its one-sentence answer in the left rail, the chart or list beside it.
 * Sections divide with a hairline, not a box, so a page of telemetry reads top to bottom as a list of answers.
 */
export function TelemetrySection({ id, title, answer, action, children }: { id: string; title: string; answer: ReactNode; action?: ReactNode; children: ReactNode }) {
  const heading = `${id}-title`
  return (
    <section aria-labelledby={heading} className="grid gap-4 border-t py-7 first:border-t-0 first:pt-0 lg:grid-cols-[17rem_minmax(0,1fr)] lg:gap-12">
      <div className="min-w-0 space-y-2">
        <h2 id={heading} className="text-muted-foreground text-sm font-medium">
          {title}
        </h2>
        <p className="text-xl leading-snug font-semibold text-balance tabular-nums">{answer}</p>
        {action}
      </div>
      <div className="min-w-0">{children}</div>
    </section>
  )
}

/** The sentence at the top of a telemetry page: the numbers in the foreground, the words around them muted. */
export function Headline({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <p className={cn("text-muted-foreground mb-8 max-w-4xl text-2xl leading-snug text-balance tabular-nums md:text-3xl [&_strong]:text-foreground [&_strong]:font-semibold", className)}>{children}</p>
  )
}

export function plural(n: number, one: string, many = `${one}s`): string {
  return `${n.toLocaleString("en-US")} ${n === 1 ? one : many}`
}
