import type { ReactNode } from "react"

import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { stepInfo } from "@/lib/steps"
import { cn } from "@/lib/utils"

function StepTip({ id, children, className }: { id: string; children: ReactNode; className?: string }) {
  const s = stepInfo(id)
  return (
    <Tooltip>
      <TooltipTrigger render={<span tabIndex={0} className={cn("focus-visible:ring-ring/50 rounded outline-none focus-visible:ring-2", className)} />}>{children}</TooltipTrigger>
      <TooltipContent className="text-pretty">
        <span className="block font-medium">{s.label}</span>
        <span className="block">{s.description}</span>
        <span className="mt-1 block font-mono text-[0.6875rem] opacity-70">{id}</span>
      </TooltipContent>
    </Tooltip>
  )
}

export function StepLabel({ id, className }: { id: string; className?: string }) {
  const s = stepInfo(id)
  return (
    <StepTip id={id} className={cn("inline-flex items-center gap-1.5", className)}>
      <s.icon className="size-4 shrink-0" aria-hidden />
      <span>{s.label}</span>
    </StepTip>
  )
}

/** A step's column head; `owner` is the team member who does it when the conversation runs as a team. */
export function StepHead({ id, owner }: { id: string; owner?: string }) {
  const s = stepInfo(id)
  return (
    <StepTip id={id} className="inline-flex flex-col items-center gap-1 px-1 text-[0.6875rem] leading-none font-medium whitespace-nowrap">
      <s.icon className="size-4" aria-hidden />
      <span>{s.label}</span>
      {owner && <span className="text-muted-foreground font-normal">{owner}</span>}
    </StepTip>
  )
}
