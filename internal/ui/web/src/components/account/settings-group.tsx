import type { ReactNode } from "react"

import { Tip } from "@/components/optics/tooltip"
import { StatusDot } from "@/components/status"
import { cn } from "@/lib/utils"

export function SettingsGroup({ id, title, tone = "default", children }: { id: string; title: string; tone?: "default" | "danger"; children: ReactNode }) {
  return (
    <section id={id} aria-labelledby={`${id}-title`} className={cn("border-t pt-8 pb-10 first:border-t-0 first:pt-0", tone === "danger" && "border-danger/40")}>
      <h2 id={`${id}-title`} className={cn("text-xl font-semibold", tone === "danger" && "text-danger")}>
        {title}
      </h2>
      <div className="mt-5 min-w-0">{children}</div>
    </section>
  )
}

export function SettingsRows({ label, children }: { label: string; children: ReactNode }) {
  return (
    <ul aria-label={label} className="divide-y border-y">
      {children}
    </ul>
  )
}

export function SettingsRow({ title, status, detail, hint, action, below }: { title: ReactNode; status?: ReactNode; detail?: ReactNode; hint?: ReactNode; action?: ReactNode; below?: ReactNode }) {
  const name = <h3 className="text-sm font-medium">{title}</h3>
  return (
    <li className="grid gap-3 py-4">
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
        <div className="min-w-0 flex-1 basis-60">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            {hint ? (
              <Tip label={hint}>
                <h3 tabIndex={0} className="focus-visible:ring-ring/50 rounded text-sm font-medium outline-none focus-visible:ring-2">
                  {title}
                </h3>
              </Tip>
            ) : (
              name
            )}
            {status}
          </div>
          {detail && <p className="text-muted-foreground mt-0.5 text-sm">{detail}</p>}
        </div>
        {action && <div className="flex shrink-0 flex-wrap items-center gap-2">{action}</div>}
      </div>
      {below}
    </li>
  )
}

export function StateWord({ on, children }: { on: boolean; children: ReactNode }) {
  return (
    <span className="text-muted-foreground inline-flex items-center gap-1.5 text-xs">
      <StatusDot tone={on ? "success" : "neutral"} />
      {children}
    </span>
  )
}
