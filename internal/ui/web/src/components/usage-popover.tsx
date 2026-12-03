import { Gauge } from "@phosphor-icons/react"
import { lazy, Suspense, useState } from "react"

import { Button } from "@/components/optics/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/optics/popover"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { PageSkeleton } from "@/components/page"
import { cn } from "@/lib/utils"

export const USAGE_POPOVER_POLL_MS = 30_000

const UsagePopoverPanel = lazy(() =>
  import("@/components/usage-popover-panel").then((m) => ({ default: m.UsagePopoverPanel })),
)

export function UsagePopover() {
  const [open, setOpen] = useState(false)
  const [tipOpen, setTipOpen] = useState(false)
  const [days, setDays] = useState(30)

  const handleOpenChange = (next: boolean) => {
    setOpen(next)
    if (next) setTipOpen(false)
  }

  return (
    <Popover open={open} onOpenChange={handleOpenChange}>
      <Tooltip open={!open && tipOpen} onOpenChange={(next) => setTipOpen(!open && next)}>
        <TooltipTrigger
          render={
            <PopoverTrigger
              render={
                <Button
                  type="button"
                  variant="outline"
                  size="icon-sm"
                  aria-label="Usage"
                  className={cn(
                    "relative h-8 w-8 rounded-lg transition-colors",
                    open && "border-primary/40 bg-primary/15 text-primary hover:text-primary dark:bg-primary/20",
                  )}
                />
              }
            />
          }
        >
          <Gauge className="size-4" weight={open ? "fill" : "regular"} aria-hidden />
        </TooltipTrigger>
        <TooltipContent>Usage</TooltipContent>
      </Tooltip>
      <PopoverContent align="end" sideOffset={8} className="w-[27rem] max-w-[calc(100vw-1rem)] max-h-[calc(100dvh-4.5rem)] gap-0 overflow-y-auto rounded-xl p-0">
        {open && (
          <Suspense fallback={<div className="p-4"><PageSkeleton rows={2} /></div>}>
            <UsagePopoverPanel days={days} pollMs={USAGE_POPOVER_POLL_MS} onDaysChange={setDays} onClose={() => setOpen(false)} />
          </Suspense>
        )}
      </PopoverContent>
    </Popover>
  )
}
