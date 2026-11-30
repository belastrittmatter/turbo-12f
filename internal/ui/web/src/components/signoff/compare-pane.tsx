import { useCallback, useEffect, useRef, useState, type CSSProperties, type PointerEvent, type ReactNode } from "react"

import { cn } from "@/lib/utils"
import type { Pin } from "./pins"
import { ShotMissing, type ShotState } from "./shot"
import { toPane, wheelFactor, type View } from "./view"

/** What a pane tells its owner: the view moves, zooms about a point, or a still click lands. */
export type Gesture = {
  pan: (dx: number, dy: number) => void
  zoom: (factor: number, cx: number, cy: number) => void
  click: (px: number, py: number, paneWidth: number) => void
}

/** Moves more than this and a press is a drag, not a click. */
const DRAG_SLOP = 4

/**
 * A window onto the screenshots. Dragging pans; ctrl or cmd with the wheel, and a trackpad pinch, zoom about the pointer;
 * the plain wheel and a trackpad swipe pan; two fingers pinch and pan. A press that does not move is a click.
 */
export function Pane({
  paneRef,
  gesture,
  cursor,
  label,
  children,
  overlay,
  className,
}: {
  paneRef?: (el: HTMLDivElement | null) => void
  gesture: Gesture
  cursor: "grab" | "crosshair"
  label?: ReactNode
  children: ReactNode
  overlay?: ReactNode
  className?: string
}) {
  const el = useRef<HTMLDivElement | null>(null)
  const pointers = useRef(new Map<number, { x: number; y: number }>())
  const press = useRef<{ x: number; y: number; moved: boolean } | null>(null)
  const [grabbing, setGrabbing] = useState(false)
  const latest = useRef(gesture)
  useEffect(() => {
    latest.current = gesture
  })

  const ref = useCallback(
    (node: HTMLDivElement | null) => {
      el.current = node
      paneRef?.(node)
    },
    [paneRef],
  )

  useEffect(() => {
    const node = el.current
    if (!node) return
    const onWheel = (e: WheelEvent) => {
      e.preventDefault()
      const r = node.getBoundingClientRect()
      if (e.ctrlKey || e.metaKey) {
        latest.current.zoom(wheelFactor(e.deltaY, e.deltaMode), e.clientX - r.left, e.clientY - r.top)
        return
      }
      const unit = e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? 400 : 1
      const [dx, dy] = e.shiftKey && e.deltaX === 0 ? [e.deltaY, 0] : [e.deltaX, e.deltaY]
      latest.current.pan(-dx * unit, -dy * unit)
    }
    node.addEventListener("wheel", onWheel, { passive: false })
    return () => node.removeEventListener("wheel", onWheel)
  }, [])

  const point = (e: PointerEvent<HTMLDivElement>) => {
    const r = e.currentTarget.getBoundingClientRect()
    return { x: e.clientX - r.left, y: e.clientY - r.top }
  }

  const down = (e: PointerEvent<HTMLDivElement>) => {
    if (e.pointerType === "mouse" && e.button !== 0) return
    e.currentTarget.setPointerCapture(e.pointerId)
    const p = point(e)
    pointers.current.set(e.pointerId, p)
    press.current = pointers.current.size === 1 ? { ...p, moved: false } : null
    setGrabbing(true)
  }
  const move = (e: PointerEvent<HTMLDivElement>) => {
    const was = pointers.current.get(e.pointerId)
    if (!was) return
    const now = point(e)
    const g = latest.current
    if (pointers.current.size === 2) {
      const other = [...pointers.current.entries()].find(([id]) => id !== e.pointerId)![1]
      const before = Math.hypot(was.x - other.x, was.y - other.y)
      const after = Math.hypot(now.x - other.x, now.y - other.y)
      const from = { x: (was.x + other.x) / 2, y: (was.y + other.y) / 2 }
      const to = { x: (now.x + other.x) / 2, y: (now.y + other.y) / 2 }
      if (before > 0) g.zoom(after / before, from.x, from.y)
      g.pan(to.x - from.x, to.y - from.y)
    } else if (press.current) {
      if (!press.current.moved && Math.hypot(now.x - press.current.x, now.y - press.current.y) > DRAG_SLOP) press.current.moved = true
      if (press.current.moved) g.pan(now.x - was.x, now.y - was.y)
    }
    pointers.current.set(e.pointerId, now)
  }
  const up = (e: PointerEvent<HTMLDivElement>) => {
    const was = pointers.current.get(e.pointerId)
    if (!was) return
    if (e.type === "pointerup" && pointers.current.size === 1 && press.current && !press.current.moved) latest.current.click(was.x, was.y, e.currentTarget.clientWidth)
    pointers.current.delete(e.pointerId)
    press.current = null
    if (pointers.current.size === 0) setGrabbing(false)
  }

  return (
    <div
      ref={ref}
      onPointerDown={down}
      onPointerMove={move}
      onPointerUp={up}
      onPointerCancel={up}
      className={cn("bg-muted/40 relative min-h-0 min-w-0 touch-none overflow-hidden select-none", cursor === "crosshair" ? "cursor-crosshair" : grabbing ? "cursor-grabbing" : "cursor-grab", className)}
    >
      {label}
      {children}
      {overlay}
    </div>
  )
}

/** One screenshot at the pane's view. A screenshot that is not there shows its stand-in, not scaled. */
export function Layer({ shot, alt, view, style }: { shot: ShotState; alt: string; view: View; style?: CSSProperties }) {
  if (shot.failed) return <ShotMissing reason={shot.reason} alt={alt} className="absolute inset-0" />
  return (
    <div className="absolute top-0 left-0 origin-top-left" style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.s})`, ...style }}>
      <img
        {...shot.imgProps}
        alt={alt}
        draggable={false}
        className="block max-w-none bg-white"
        style={{ width: shot.size?.w, height: shot.size?.h, imageRendering: view.s >= 2 ? "pixelated" : "auto" }}
      />
    </div>
  )
}

/** A corner label saying which screenshot a pane shows. */
export function PaneLabel({ children, className }: { children: ReactNode; className?: string }) {
  return <span className={cn("bg-foreground/80 text-background pointer-events-none absolute top-2 z-10 rounded-full px-2.5 py-0.5 text-xs font-medium shadow-sm", className ?? "left-2")}>{children}</span>
}

/** The pins that belong on a pane, kept one size however far the view is zoomed. */
export function PinMarkers({ pins, view, activeId, draft, onPick }: { pins: Pin[]; view: View; activeId: string; draft: { x: number; y: number } | null; onPick: (pin: Pin) => void }) {
  const mark = "absolute z-10 grid size-6 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full border-2 border-background text-[0.65rem] font-bold shadow-md outline-none focus-visible:ring-2 focus-visible:ring-ring"
  return (
    <>
      {pins.map((c) => {
        const at = toPane(view, c.x, c.y)
        return (
          <button
            key={c.id}
            type="button"
            aria-label={`Comment ${c.n}: ${c.note}`}
            aria-current={activeId === c.id || undefined}
            onPointerDown={(e) => e.stopPropagation()}
            onClick={() => onPick(c)}
            className={cn(mark, "bg-primary text-background", activeId === c.id && "ring-ring ring-2 ring-offset-2 ring-offset-transparent")}
            style={{ left: at.x, top: at.y }}
          >
            {c.n}
          </button>
        )
      })}
      {draft && (
        <span aria-hidden className={cn(mark, "bg-foreground text-background pointer-events-none")} style={{ left: toPane(view, draft.x, draft.y).x, top: toPane(view, draft.x, draft.y).y }}>
          +
        </span>
      )}
    </>
  )
}
