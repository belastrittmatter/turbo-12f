import type { ReactNode } from "react"

import { cn } from "@/lib/utils"

export function ScrollRegion({ label, className, children }: { label: string; className?: string; children: ReactNode }) {
  return (
    <div role="region" aria-label={label} tabIndex={0} className={cn("focus-visible:ring-ring/50 overflow-x-auto outline-none focus-visible:ring-2", className)}>
      {children}
    </div>
  )
}
