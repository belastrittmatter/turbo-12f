import { Factory, UserCircle, type Icon } from "@phosphor-icons/react"

import { saveView, usePersonaSlot, useSavedView } from "@/lib/audience"
import { resolveView, type AudienceView } from "@/lib/persona"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

const options: { view: AudienceView; label: string; icon: Icon }[] = [
  { view: "client", label: "Client view", icon: UserCircle },
  { view: "factory", label: "Factory view", icon: Factory },
]

/** Top-bar switch between the client view and the factory view. It shows only on pages that honour it. */
export function AudienceSwitch() {
  const persona = usePersonaSlot((s) => s.persona)
  const saved = useSavedView()
  const email = useApp((s) => (s.session?.signedIn === true ? s.session.email : ""))
  if (!persona || !email) return null
  const current = resolveView(persona, saved)
  return (
    <div role="group" aria-label="Who this page is for" className="bg-muted/60 inline-flex shrink-0 rounded-lg border p-0.5">
      {options.map((o) => {
        const on = o.view === current
        return (
          <button
            key={o.view}
            type="button"
            aria-label={o.label}
            aria-pressed={on}
            onClick={() => saveView(email, o.view)}
            className={cn(
              "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 inline-flex h-7 items-center gap-1.5 rounded-md px-2 text-xs font-medium whitespace-nowrap outline-none transition-colors focus-visible:ring-2 md:px-2.5",
              on && "bg-background text-foreground shadow-sm ring-1 ring-black/5 dark:ring-white/10",
            )}
          >
            <o.icon className="size-3.5" weight={on ? "fill" : "regular"} aria-hidden />
            <span className="hidden md:inline">{o.label}</span>
          </button>
        )
      })}
    </div>
  )
}
