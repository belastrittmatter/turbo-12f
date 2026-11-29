import type { ReactNode } from "react"

import { setObserverSlot } from "@/components/conversation/observer-slot"
import { cn } from "@/lib/utils"

/**
 * The conversation's frame: the chat is 70% of the width, centred, and the side space is given to the Observer.
 * Its eye button docks to the top of the right side, where it stays while the chat scrolls. Below the container
 * width where the sides would be too thin to use, the button becomes a small chip above the chat.
 * The parent must be an `@container`.
 */
export function ConversationColumns({ fill = false, children }: { fill?: boolean; children: ReactNode }) {
  return (
    <div
      className={cn(
        "grid w-full min-w-0 grid-cols-1 gap-x-4 @4xl:grid-cols-[minmax(0,15%)_minmax(0,70%)_minmax(0,15%)]",
        fill ? "min-h-0 flex-1 grid-rows-[auto_minmax(0,1fr)] @4xl:grid-rows-[minmax(0,1fr)]" : "@4xl:grid-rows-1",
      )}
    >
      <aside aria-label="Observer" className="flex justify-end pb-2 @4xl:col-start-3 @4xl:row-start-1 @4xl:block @4xl:pb-0">
        <div ref={setObserverSlot} className="@4xl:sticky @4xl:top-3" />
      </aside>
      <div className={cn("min-w-0 @4xl:col-start-2 @4xl:row-start-1", fill && "flex min-h-0 flex-col")}>{children}</div>
    </div>
  )
}
