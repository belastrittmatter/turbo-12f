import { useEffect, useRef, type ReactNode } from "react"

import { setObserverDrawerSlot, setObserverRoom, setObserverSlot, useObserverDock, useObserverDrawerOpen } from "@/components/conversation/observer-slot"
import { cn } from "@/lib/utils"

/** The container width (56rem, Tailwind's `@4xl`) from which the drawer fits beside the conversation. */
const ROOM_PX = 896

/**
 * The conversation's frame. Closed: the chat is 70% of the width, centred, and its Observer eye button docks to the top of the
 * right side. Open: the chat moves fully left and shrinks, and the Observer drawer takes the right side; nothing is covered.
 * Below the width where both fit, the button is a small chip above the chat and the Observer opens as a sheet.
 * The parent must be an `@container`.
 */
export function ConversationColumns({ fill = false, children }: { fill?: boolean; children: ReactNode }) {
  const frame = useRef<HTMLDivElement>(null)
  const open = useObserverDrawerOpen()
  const { room } = useObserverDock()
  const beside = open && room

  useEffect(() => {
    const el = frame.current
    if (!el) return
    const measure = () => setObserverRoom(el.clientWidth >= ROOM_PX)
    measure()
    if (typeof ResizeObserver === "undefined") return () => setObserverRoom(false)
    const watch = new ResizeObserver(measure)
    watch.observe(el)
    return () => {
      watch.disconnect()
      setObserverRoom(false)
    }
  }, [])

  return (
    <div
      ref={frame}
      className={cn(
        "grid w-full min-w-0 grid-cols-1 gap-x-4",
        beside ? "grid-cols-[minmax(0,1fr)_clamp(22rem,28%,30rem)]" : "@4xl:grid-cols-[minmax(0,15%)_minmax(0,70%)_minmax(0,15%)]",
        fill ? (beside ? "min-h-0 flex-1 grid-rows-[minmax(0,1fr)]" : "min-h-0 flex-1 grid-rows-[auto_minmax(0,1fr)] @4xl:grid-rows-[minmax(0,1fr)]") : "@4xl:grid-rows-1",
      )}
    >
      <aside
        aria-label="Observer"
        className={cn(
          beside ? "col-start-2 row-start-1 min-h-0" : "flex justify-end pb-2 @4xl:col-start-3 @4xl:row-start-1 @4xl:block @4xl:pb-0",
        )}
      >
        <div ref={setObserverSlot} className={cn(beside ? "hidden" : "@4xl:sticky @4xl:top-3")} />
        <div
          ref={setObserverDrawerSlot}
          className={cn(!beside && "hidden", beside && (fill ? "flex h-full min-h-0 flex-col" : "sticky top-3 flex max-h-[calc(100dvh-8rem)] flex-col"))}
        />
      </aside>
      <div className={cn("min-w-0", beside ? "col-start-1 row-start-1" : "@4xl:col-start-2 @4xl:row-start-1", fill && "flex min-h-0 flex-col")}>{children}</div>
    </div>
  )
}
