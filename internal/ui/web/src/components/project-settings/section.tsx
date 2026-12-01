import type { ReactNode } from "react"

import { cn } from "@/lib/utils"

export type GarageSectionId = "about" | "settings" | "access" | "danger"

/** One group of the garage. The danger group wears the danger tone and sits last, apart from the rest. */
export function GarageSection({ id, title, tone = "default", children }: { id: GarageSectionId; title: string; tone?: "default" | "danger"; children: ReactNode }) {
  return (
    <section id={id} aria-labelledby={`${id}-title`} className={cn("scroll-mt-6 border-t pt-8 pb-10 first:border-t-0 first:pt-0", tone === "danger" && "border-danger/40")}>
      <h2 id={`${id}-title`} className={cn("text-xl font-semibold", tone === "danger" && "text-danger")}>
        {title}
      </h2>
      <div className="mt-5">{children}</div>
    </section>
  )
}

export function scrollToSection(id: GarageSectionId) {
  const el = document.getElementById(id)
  if (!el) return
  const calm = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ?? false
  el.scrollIntoView?.({ behavior: calm ? "auto" : "smooth", block: "start" })
}

/** Jump links to each group; on wide screens it stays beside the content. */
export function GarageNav({ sections }: { sections: { id: GarageSectionId; label: string }[] }) {
  return (
    <nav aria-label="Settings groups" className="flex flex-wrap gap-x-5 gap-y-1 @4xl/main:sticky @4xl/main:top-6 @4xl/main:flex-col @4xl/main:gap-y-0.5 @4xl/main:self-start">
      {sections.map((s) => (
        <button
          key={s.id}
          type="button"
          onClick={() => scrollToSection(s.id)}
          className={cn(
            "focus-visible:ring-ring/50 rounded-md py-1.5 text-left text-sm outline-none focus-visible:ring-2 @4xl/main:px-2",
            s.id === "danger" ? "text-danger" : "text-muted-foreground hover:text-foreground",
          )}
        >
          {s.label}
        </button>
      ))}
    </nav>
  )
}
