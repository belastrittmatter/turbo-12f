import { useEffect, useRef } from "react"

/**
 * Keeps the composer's right edge level with the chat blocks. The chat scrolls in its own viewport whose scrollbar
 * takes `offsetWidth - clientWidth` pixels on the right (0 for overlay scrollbars); the blocks sit a fixed gap left
 * of it. This puts that scrollbar width in `--chat-scrollbar` on the frame, for the composer to pad by.
 * Attach the returned ref to the element that contains the viewport and the composer.
 */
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
