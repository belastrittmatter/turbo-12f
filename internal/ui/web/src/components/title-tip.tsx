import { cloneElement, type ReactElement, type ReactNode } from "react"

import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { plainTitle } from "@/lib/text"
import { cn } from "@/lib/utils"

export function TitleTip({
  shown,
  full,
  render,
  focusable = true,
  className,
  children,
}: {
  shown: string
  full?: string
  render?: ReactElement<{ className?: string; children?: ReactNode }>
  focusable?: boolean
  className?: string
  children: ReactNode
}) {
  const same = !full || plainTitle(full) === plainTitle(shown)
  if (same) return render ? cloneElement(render, { className: cn(render.props.className, className) }, children) : <span className={className}>{children}</span>
  const trigger = render ? (
    cloneElement(render, { className: cn(render.props.className, className) })
  ) : (
    <span tabIndex={focusable ? 0 : undefined} className={cn("focus-visible:ring-ring/50 rounded outline-none focus-visible:ring-2", className)} />
  )
  return (
    <Tooltip>
      <TooltipTrigger render={trigger}>{children}</TooltipTrigger>
      <TooltipContent className="text-pretty">{full}</TooltipContent>
    </Tooltip>
  )
}
