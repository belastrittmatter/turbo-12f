import { useEffect, useRef, useState, type FocusEvent, type ReactNode, type SyntheticEvent } from "react"

import { cn } from "@/lib/utils"

/** How long a panel takes to slide; the Observer drawer uses the same. */
const SLIDE_MS = 190

/** Going deeper is "forward" (the new panel arrives from the right); going up is "back" (the panel you leave goes right). */
export type Direction = "forward" | "back" | "none"

type Seen = { group: string; id: string; depth: number; node: ReactNode }
type Slide = { direction: Exclude<Direction, "none">; from: ReactNode }

/** Which way a step between two depths goes. Equal depths (another project at the same level) do not move. */
export function directionOf(from: number, to: number): Direction {
  return to > from ? "forward" : to < from ? "back" : "none"
}

const motion = "[animation-duration:190ms] [animation-timing-function:cubic-bezier(0,0,0.2,1)] [animation-fill-mode:both] motion-reduce:animate-none"

/**
 * Shows one panel of the sidebar and animates the step between two of them, transform and opacity only.
 * Forward: the new panel slides in from the right while the old one drifts left and fades. Back reverses it: the panel
 * you leave slides out to the right and its parent drifts in from the left. A change of `group` (collapsing the rail)
 * swaps without motion, and with reduced motion every swap is instant. Only this box moves: the header and footer of
 * the sidebar, and its width, stay put.
 *
 * Focus follows the step when it was in the sidebar: forward lands on the first row of the new panel (its back row),
 * back lands on the row that led into the panel you left, so one more Enter or Back repeats the move.
 */
export function PanelStage({ group, id, depth, children }: { group: string; id: string; depth: number; children: ReactNode }) {
  const [seen, setSeen] = useState<Seen>({ group, id, depth, node: children })
  const [slide, setSlide] = useState<Slide | null>(null)
  const [direction, setDirection] = useState<Direction>("none")
  const box = useRef<HTMLDivElement>(null)
  const focusInside = useRef(false)
  const lastDrill = useRef("")

  if (seen.group !== group || seen.id !== id) {
    // Derived during render, so the old panel is still on screen in the very frame the new one appears.
    const next = seen.group === group ? directionOf(seen.depth, depth) : "none"
    setDirection(next)
    setSlide(next === "none" ? null : { direction: next, from: seen.node })
    setSeen({ group, id, depth, node: children })
  }

  useEffect(() => {
    if (!slide) return
    const timer = setTimeout(() => setSlide(null), SLIDE_MS + 20)
    return () => clearTimeout(timer)
  }, [slide])

  // The row you pressed went with the old panel. When the keyboard or pointer was in the sidebar, keep it there.
  useEffect(() => {
    if (!slide || !focusInside.current) return
    const current = box.current?.querySelector<HTMLElement>(":scope > [data-current]")
    const label = lastDrill.current
    const target =
      slide.direction === "back"
        ? (label ? current?.querySelector<HTMLElement>(`[data-drill="${CSS.escape(label)}"]`) : null) ?? current?.querySelector<HTMLElement>('[data-drill][data-active="true"], a[aria-current="page"]')
        : null
    ;(target ?? current?.querySelector<HTMLElement>(":is(a[href], button):not([disabled])"))?.focus({ preventScroll: true })
  }, [slide])

  // A press anywhere else means the person is working elsewhere, so a swap caused by the page must not take their focus.
  useEffect(() => {
    const away = (e: Event) => {
      if (!box.current?.contains(e.target as Node)) focusInside.current = false
    }
    document.addEventListener("pointerdown", away, true)
    return () => document.removeEventListener("pointerdown", away, true)
  }, [])

  // Focus or a press inside the stage: remember it, and which row led in so Back can land on it.
  const enter = (e: SyntheticEvent<HTMLDivElement>) => {
    focusInside.current = true
    const row = (e.target as HTMLElement).closest<HTMLElement>("[data-drill]")
    if (row) lastDrill.current = row.dataset.drill ?? ""
  }
  // A removed row sends no blur that names a target, so only a move to somewhere else counts as leaving.
  const leave = (e: FocusEvent<HTMLDivElement>) => {
    if (e.relatedTarget && !box.current?.contains(e.relatedTarget as Node)) focusInside.current = false
  }

  const forward = slide?.direction === "forward"
  return (
    <div
      ref={box}
      data-panel-stage
      data-direction={direction}
      onFocusCapture={enter}
      onClickCapture={enter}
      onBlurCapture={leave}
      className="relative isolate min-h-0 flex-1 overflow-x-clip"
    >
      <div
        data-current
        className={cn(
          "bg-sidebar relative min-h-full",
          slide && (forward ? cn("animate-in slide-in-from-right-full z-10", motion) : cn("animate-in slide-in-from-left-1/4 fade-in-0 z-0", motion)),
        )}
      >
        {children}
      </div>
      {slide && (
        <div
          data-leaving
          inert
          aria-hidden
          className={cn(
            "bg-sidebar pointer-events-none absolute inset-0 motion-reduce:hidden",
            forward ? cn("animate-out slide-out-to-left-1/4 fade-out-0 z-0", motion) : cn("animate-out slide-out-to-right-full z-20", motion),
          )}
        >
          {slide.from}
        </div>
      )}
    </div>
  )
}
