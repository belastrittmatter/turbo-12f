import { useEffect, useRef, type CSSProperties, type ReactNode } from "react"

import { setObserverDrawerSlot, setObserverRoom, setObserverSlot, useObserverDock, useObserverDrawerOpen } from "@/components/conversation/observer-slot"
import { cn } from "@/lib/utils"

const ROOM_PX = 896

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
      style={{ "--observer-w": "clamp(22rem, 28cqw, 30rem)" } as CSSProperties}
      className={cn(
        "grid w-full min-w-0 grid-cols-1 @4xl:transition-[grid-template-columns] @4xl:duration-200 @4xl:ease-out motion-reduce:transition-none",
        beside ? "@4xl:grid-cols-[0px_calc(100%-var(--observer-w))_var(--observer-w)]" : "@4xl:grid-cols-[15%_70%_15%]",
        fill ? "min-h-0 flex-1 grid-rows-[auto_minmax(0,1fr)] @4xl:grid-rows-[minmax(0,1fr)]" : "@4xl:grid-rows-1",
      )}
    >
      <aside
        aria-label="Observer"
        className="flex justify-end pb-2 @4xl:col-start-3 @4xl:row-start-1 @4xl:min-h-0 @4xl:flex-col @4xl:items-stretch @4xl:overflow-x-clip @4xl:py-1 @4xl:pr-1 @4xl:pb-1 @4xl:pl-4"
      >
        <div ref={setObserverSlot} className="shrink-0 @4xl:sticky @4xl:top-3" />
        <div
          ref={setObserverDrawerSlot}
          className={cn(
            "ml-auto hidden w-[calc(var(--observer-w)-1.25rem)] flex-col @4xl:flex",
            fill ? "min-h-0 flex-1" : "sticky top-3 max-h-[calc(100dvh-8rem)]",
          )}
        />
      </aside>
      <div className={cn("min-w-0 @4xl:col-start-2 @4xl:row-start-1", fill && "flex min-h-0 flex-col")}>{children}</div>
    </div>
  )
}
