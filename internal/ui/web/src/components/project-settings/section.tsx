import type { ReactNode } from "react"

import type { ProjectSettingsSection } from "@/lib/request-tabs"
import { cn } from "@/lib/utils"

/** One page of a project's settings. The danger zone wears the danger tone. */
export function GarageSection({ id, title, tone = "default", children }: { id: ProjectSettingsSection; title: string; tone?: "default" | "danger"; children: ReactNode }) {
  return (
    <section id={id} aria-labelledby={`${id}-title`}>
      <h2 id={`${id}-title`} className={cn("text-xl font-semibold", tone === "danger" && "text-danger")}>
        {title}
      </h2>
      <div className="mt-5">{children}</div>
    </section>
  )
}
