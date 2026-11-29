import { CheckCircle, HandWaving, WarningOctagon, type Icon } from "@phosphor-icons/react"
import type { ReactNode } from "react"

import { toneClasses, type Tone } from "@/components/status"
import type { ClientStatus, StatusTone } from "@/lib/client-view"
import { cn } from "@/lib/utils"

const look: Record<StatusTone, { tone: Tone; icon: Icon; band: string }> = {
  ontrack: { tone: "success", icon: CheckCircle, band: "bg-emerald-500/[0.06] border-emerald-500/25" },
  needs: { tone: "warn", icon: HandWaving, band: "bg-amber-500/[0.08] border-amber-500/35" },
  blocked: { tone: "danger", icon: WarningOctagon, band: "bg-red-500/[0.06] border-red-500/30" },
}

/** The first thing a client reads: one plain verdict and the reason for it. */
export function StatusHero({ status, label, children }: { status: ClientStatus; label: string; children?: ReactNode }) {
  const l = look[status.tone]
  return (
    <section aria-label={label} className={cn("flex flex-wrap items-center justify-between gap-x-8 gap-y-4 rounded-2xl border p-5 md:p-6", l.band)}>
      <div className="flex min-w-0 items-start gap-4">
        <span className={cn("grid size-12 shrink-0 place-items-center rounded-full", toneClasses[l.tone].chip)}>
          <l.icon className="size-7" weight="fill" aria-hidden />
        </span>
        <div className="min-w-0">
          <p className="text-muted-foreground text-sm">{label}</p>
          <h2 className="font-serif text-4xl leading-none tracking-tight md:text-5xl">{status.title}</h2>
          <p className="mt-2 max-w-prose text-base text-pretty md:text-lg">{status.why}</p>
        </div>
      </div>
      {children && <div className="flex flex-wrap items-center gap-2">{children}</div>}
    </section>
  )
}
