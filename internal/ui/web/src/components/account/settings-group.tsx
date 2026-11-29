import { CheckCircle, CircleDashed } from "@phosphor-icons/react"
import type { ReactNode } from "react"

import { cn } from "@/lib/utils"

/**
 * One group of settings: what the group is on the left, its rows on the right.
 * On a phone the title sits above the rows. Hairlines separate rows; there is no card around them.
 */
export function SettingsGroup({ id, title, description, children, className }: { id?: string; title: string; description?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section aria-labelledby={id ? `${id}-title` : undefined} id={id} className={cn("grid gap-x-12 gap-y-4 py-8 first:pt-0 lg:grid-cols-[15rem_minmax(0,1fr)]", className)}>
      <div className="max-w-sm">
        <h2 id={id ? `${id}-title` : undefined} className="text-base font-semibold">
          {title}
        </h2>
        {description && <p className="text-muted-foreground mt-1 text-sm text-pretty">{description}</p>}
      </div>
      <div className="min-w-0 max-w-2xl">{children}</div>
    </section>
  )
}

/** The rows of a group: hairlines between them, a hairline above and below. */
export function SettingsRows({ label, children }: { label: string; children: ReactNode }) {
  return (
    <ul aria-label={label} className="divide-y border-y">
      {children}
    </ul>
  )
}

/** One row: what it is and its state on the left, the one action it needs on the right. `below` holds a form that opens from the action. */
export function SettingsRow({ title, status, description, action, below }: { title: ReactNode; status?: ReactNode; description?: ReactNode; action?: ReactNode; below?: ReactNode }) {
  return (
    <li className="grid gap-3 py-4">
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
        <div className="min-w-0 flex-1 basis-60">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <h3 className="text-sm font-medium">{title}</h3>
            {status}
          </div>
          {description && <p className="text-muted-foreground mt-0.5 text-sm text-pretty">{description}</p>}
        </div>
        {action && <div className="flex shrink-0 flex-wrap items-center gap-2">{action}</div>}
      </div>
      {below}
    </li>
  )
}

/** A state in a word and an icon, so it never rests on colour alone. */
export function StateWord({ on, children }: { on: boolean; children: ReactNode }) {
  const Glyph = on ? CheckCircle : CircleDashed
  return (
    <span className={cn("inline-flex items-center gap-1 text-sm", on ? "text-success" : "text-muted-foreground")}>
      <Glyph className="size-4" weight={on ? "fill" : "regular"} aria-hidden />
      {children}
    </span>
  )
}
