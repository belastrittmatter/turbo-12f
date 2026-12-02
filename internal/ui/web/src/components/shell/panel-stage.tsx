import { useEffect, useRef, useState, type FocusEvent, type ReactNode, type SyntheticEvent } from "react"

import { cn } from "@/lib/utils"

const SLIDE_MS = 190

export type Direction = "forward" | "back" | "none"

type Seen = { group: string; id: string; depth: number; node: ReactNode }
type Slide = { direction: Exclude<Direction, "none">; from: ReactNode }

export function directionOf(from: number, to: number): Direction {
  return to > from ? "forward" : to < from ? "back" : "none"
}

const FOCUSABLE = ":is(a[href], button):not([disabled])"
const ACTIVE_ROW = '[data-drill][data-active="true"], a[aria-current="page"]'

function landingTarget(current: HTMLElement | null | undefined, direction: Slide["direction"], drilledRow: string): HTMLElement | null {
  if (!current) return null
  const returnTarget =
    direction === "back"
      ? (drilledRow ? current.querySelector<HTMLElement>(`[data-drill="${CSS.escape(drilledRow)}"]`) : null) ?? current.querySelector<HTMLElement>(ACTIVE_ROW)
      : null
  return returnTarget ?? current.querySelector<HTMLElement>(FOCUSABLE)
}

const motion = "[animation-duration:190ms] [animation-timing-function:cubic-bezier(0,0,0.2,1)] [animation-fill-mode:both] motion-reduce:animate-none"

export function PanelStage({ group, id, depth, children }: { group: string; id: string; depth: number; children: ReactNode }) {
  const [seen, setSeen] = useState<Seen>({ group, id, depth, node: children })
  const [slide, setSlide] = useState<Slide | null>(null)
  const [direction, setDirection] = useState<Direction>("none")
  const box = useRef<HTMLDivElement>(null)
  const focusInStage = useRef(false)
  const lastDrilledRow = useRef("")

  if (seen.group !== group || seen.id !== id) {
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

  useEffect(() => {
    if (!slide || !focusInStage.current) return
    const current = box.current?.querySelector<HTMLElement>(":scope > [data-current]")
    landingTarget(current, slide.direction, lastDrilledRow.current)?.focus({ preventScroll: true })
  }, [slide])

  useEffect(() => {
    const forgetFocusOnOutsidePress = (e: Event) => {
      if (!box.current?.contains(e.target as Node)) focusInStage.current = false
    }
    document.addEventListener("pointerdown", forgetFocusOnOutsidePress, true)
    return () => document.removeEventListener("pointerdown", forgetFocusOnOutsidePress, true)
  }, [])

  const rememberFocus = (e: SyntheticEvent<HTMLDivElement>) => {
    focusInStage.current = true
    const row = (e.target as HTMLElement).closest<HTMLElement>("[data-drill]")
    if (row) lastDrilledRow.current = row.dataset.drill ?? ""
  }
  const forgetFocusWhenLeaving = (e: FocusEvent<HTMLDivElement>) => {
    if (e.relatedTarget && !box.current?.contains(e.relatedTarget as Node)) focusInStage.current = false
  }

  const forward = slide?.direction === "forward"
  return (
    <div
      ref={box}
      data-panel-stage
      data-direction={direction}
      onFocusCapture={rememberFocus}
      onClickCapture={rememberFocus}
      onBlurCapture={forgetFocusWhenLeaving}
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
