import { CheckCircle, CircleDashed, CircleNotch, MinusCircle, WarningOctagon, type Icon } from "@phosphor-icons/react"

import type { OutcomeTone } from "@/components/project/outcome"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

const look: Record<OutcomeTone, { icon: Icon; text: string; spin?: boolean }> = {
  success: { icon: CheckCircle, text: "text-success" },
  danger: { icon: WarningOctagon, text: "text-danger" },
  warning: { icon: MinusCircle, text: "text-warning" },
  info: { icon: CircleNotch, text: "text-info", spin: true },
  neutral: { icon: CircleDashed, text: "text-muted-foreground" },
}

/** Where a card stands in a sentence that may run to two lines: colour, icon and words, never colour alone. */
export function StatusLine({ tone, children, className }: { tone: OutcomeTone; children: string; className?: string }) {
  const { icon: Glyph, text, spin } = look[tone]
  return (
    <Tip label={children}>
      <p className={cn("flex items-start gap-1.5 text-xs leading-snug font-medium", text, className)}>
        <Glyph className={cn("mt-px size-4 shrink-0", spin && "animate-spin motion-reduce:animate-none")} weight={tone === "neutral" ? "regular" : "fill"} aria-hidden />
        <span className="line-clamp-2 min-w-0 text-pretty">{children}</span>
      </p>
    </Tip>
  )
}
