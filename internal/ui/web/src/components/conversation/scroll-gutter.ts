import { useEffect, useRef } from "react"

export function useChatScrollbar<T extends HTMLElement>(active: boolean) {
  const frame = useRef<T>(null)
  useEffect(() => {
    const el = frame.current
    const viewport = el?.querySelector<HTMLElement>('[data-slot="chat-viewport"]')
    if (!active || !el || !viewport) return
    const measure = () => el.style.setProperty("--chat-scrollbar", `${viewport.offsetWidth - viewport.clientWidth}px`)
    measure()
    if (typeof ResizeObserver === "undefined") return
    const watch = new ResizeObserver(measure)
    watch.observe(viewport)
    return () => watch.disconnect()
  }, [active])
  return frame
}
