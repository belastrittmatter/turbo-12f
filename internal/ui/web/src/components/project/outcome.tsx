import { CheckCircle, CircleDashed, CircleNotch, MinusCircle, WarningOctagon, type Icon } from "@phosphor-icons/react"

import { cn } from "@/lib/utils"

export type OutcomeTone = "success" | "danger" | "warning" | "info" | "neutral"

const look: Record<OutcomeTone, { icon: Icon; text: string; spin?: boolean }> = {
  success: { icon: CheckCircle, text: "text-success" },
  danger: { icon: WarningOctagon, text: "text-danger" },
  warning: { icon: MinusCircle, text: "text-warning" },
  info: { icon: CircleNotch, text: "text-info", spin: true },
  neutral: { icon: CircleDashed, text: "text-muted-foreground" },
}

/** How something ended, in colour, icon and word: never colour alone. */
export function Outcome({ tone, children, className }: { tone: OutcomeTone; children: string; className?: string }) {
  const { icon: Glyph, text, spin } = look[tone]
  return (
    <span className={cn("inline-flex items-center gap-1.5 text-sm font-medium", text, className)}>
      <Glyph className={cn("size-4 shrink-0", spin && "animate-spin motion-reduce:animate-none")} weight={tone === "neutral" ? "regular" : "fill"} aria-hidden />
      {children}
    </span>
  )
}
