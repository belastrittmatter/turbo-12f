import { useCallback, useEffect, useRef, useState } from "react"
import type { PointerEvent as ReactPointerEvent, RefObject } from "react"

import type { FocusBox, LayoutMode, LayoutResult } from "@/lib/flow-layout"

export type Transform = { x: number; y: number; scale: number }

const MIN_SCALE = 0.1
const MAX_SCALE = 1.75
const DRAG_THRESHOLD = 4

function clampScale(s: number): number {
  return Math.min(MAX_SCALE, Math.max(MIN_SCALE, s))
}

function computeFit(vpW: number, vpH: number, contentW: number, contentH: number): Transform {
  if (vpW <= 0 || vpH <= 0 || contentW <= 0 || contentH <= 0) return { x: 0, y: 0, scale: 1 }
  const scale = clampScale(Math.min(1.05, (vpW - 32) / contentW, (vpH - 32) / contentH))
  return {
    x: (vpW - contentW * scale) / 2,
    y: (vpH - contentH * scale) / 2,
    scale,
  }
}

function computeFocusTransform(vpW: number, vpH: number, focus: FocusBox): Transform {
  if (focus.kind === "all") return computeFit(vpW, vpH, focus.width, focus.height)
  if (vpW <= 0 || vpH <= 0 || focus.width <= 0 || focus.height <= 0) return { x: 0, y: 0, scale: 1 }
  const scale = clampScale(Math.min(1.0, (vpW - 48) / focus.width, (vpH - 48) / focus.height))
  const cx = focus.x + focus.width / 2
  const cy = focus.y + focus.height / 2
  return {
    x: vpW / 2 - cx * scale,
    y: vpH / 2 - cy * scale,
    scale,
  }
}

export function useDiagramCamera(opts: {
  id: string
  mode: LayoutMode
  fullscreen: boolean
  layout: LayoutResult | null
  focus: FocusBox | null
  viewportRef: RefObject<HTMLDivElement | null>
}) {
  const { id, mode, fullscreen, layout, focus, viewportRef } = opts
  const [dragging, setDragging] = useState(false)
  const [isManual, setIsManual] = useState(false)
  const [transform, setTransform] = useState<Transform>({ x: 0, y: 0, scale: 1 })

  const dragRef = useRef<{
    active: boolean
    moved: boolean
    pointerId: number
    startX: number
    startY: number
    originX: number
    originY: number
  }>({ active: false, moved: false, pointerId: -1, startX: 0, startY: 0, originX: 0, originY: 0 })
  const suppressClickRef = useRef(false)
  const baseSignatureRef = useRef("")
  const appliedFocusRef = useRef("")
  const cameraModeRef = useRef<"auto" | "manual">("auto")

  const setCameraMode = useCallback((nextMode: "auto" | "manual") => {
    cameraModeRef.current = nextMode
    setIsManual(nextMode === "manual")
  }, [])

  const fitToView = useCallback(() => {
    const vp = viewportRef.current
    if (!vp || !layout) return
    setCameraMode("manual")
    const rect = vp.getBoundingClientRect()
    setTransform(computeFit(rect.width, rect.height, layout.width, layout.height))
  }, [layout, setCameraMode, viewportRef])

  const focusOnWork = useCallback(() => {
    const vp = viewportRef.current
    if (!vp || !focus) return
    setCameraMode("auto")
    const rect = vp.getBoundingClientRect()
    const vpKey = `${Math.round(rect.width)}x${Math.round(rect.height)}`
    const boxKey = `${Math.round(focus.x)},${Math.round(focus.y)},${Math.round(focus.width)},${Math.round(focus.height)}`
    appliedFocusRef.current = `${id}|${mode}|${fullscreen}|${focus.targetKey}|${boxKey}|${vpKey}`
    setTransform(computeFocusTransform(rect.width, rect.height, focus))
  }, [focus, fullscreen, id, mode, setCameraMode, viewportRef])

  useEffect(() => {
    const vp = viewportRef.current
    if (!vp || !layout || !focus) return
    const baseSignature = `${id}|${mode}|${fullscreen}`
    const boxKey = `${Math.round(focus.x)},${Math.round(focus.y)},${Math.round(focus.width)},${Math.round(focus.height)}`
    const apply = () => {
      const rect = vp.getBoundingClientRect()
      if (rect.width <= 0 || rect.height <= 0) return
      const fullSignature = `${baseSignature}|${focus.targetKey}|${boxKey}|${Math.round(rect.width)}x${Math.round(rect.height)}`
      if (baseSignatureRef.current !== baseSignature) {
        baseSignatureRef.current = baseSignature
        setCameraMode("auto")
      }
      if (cameraModeRef.current === "auto" && appliedFocusRef.current !== fullSignature) {
        appliedFocusRef.current = fullSignature
        setTransform(computeFocusTransform(rect.width, rect.height, focus))
      }
    }
    const raf = requestAnimationFrame(apply)
    const observer = new ResizeObserver(apply)
    observer.observe(vp)
    return () => {
      cancelAnimationFrame(raf)
      observer.disconnect()
    }
  }, [focus, fullscreen, id, layout, mode, setCameraMode, viewportRef])

  const hasViewport = layout !== null
  useEffect(() => {
    const vp = viewportRef.current
    if (!vp || !hasViewport) return
    const onWheel = (e: WheelEvent) => {
      if (!fullscreen && !e.ctrlKey && !e.metaKey) return
      e.preventDefault()
      setCameraMode("manual")
      const rect = vp.getBoundingClientRect()
      const px = e.clientX - rect.left
      const py = e.clientY - rect.top
      const factor = Math.exp(-e.deltaY * 0.0015)
      setTransform((prev) => {
        const nextScale = clampScale(prev.scale * factor)
        const ratio = nextScale / prev.scale
        return {
          scale: nextScale,
          x: px - (px - prev.x) * ratio,
          y: py - (py - prev.y) * ratio,
        }
      })
    }
    vp.addEventListener("wheel", onWheel, { passive: false })
    return () => vp.removeEventListener("wheel", onWheel)
  }, [fullscreen, hasViewport, setCameraMode, viewportRef])

  const zoomBy = useCallback(
    (factor: number) => {
      const vp = viewportRef.current
      if (!vp) return
      setCameraMode("manual")
      const rect = vp.getBoundingClientRect()
      const cx = rect.width / 2
      const cy = rect.height / 2
      setTransform((prev) => {
        const nextScale = clampScale(prev.scale * factor)
        const ratio = nextScale / prev.scale
        return {
          scale: nextScale,
          x: cx - (cx - prev.x) * ratio,
          y: cy - (cy - prev.y) * ratio,
        }
      })
    },
    [setCameraMode, viewportRef],
  )

  const onPointerDown = (e: ReactPointerEvent<HTMLDivElement>) => {
    if (e.button !== 0) return
    if ((e.target as HTMLElement).closest("[data-flow-toolbar]")) return
    dragRef.current = {
      active: true,
      moved: false,
      pointerId: e.pointerId,
      startX: e.clientX,
      startY: e.clientY,
      originX: transform.x,
      originY: transform.y,
    }
  }

  const onPointerMove = (e: ReactPointerEvent<HTMLDivElement>) => {
    const d = dragRef.current
    if (!d.active) return
    const dx = e.clientX - d.startX
    const dy = e.clientY - d.startY
    if (!d.moved && Math.hypot(dx, dy) > DRAG_THRESHOLD) {
      d.moved = true
      setCameraMode("manual")
      setDragging(true)
      try {
        e.currentTarget.setPointerCapture(d.pointerId)
      } catch {
        d.pointerId = -1
      }
    }
    if (d.moved) {
      setTransform((prev) => ({ ...prev, x: d.originX + dx, y: d.originY + dy }))
    }
  }

  const endDrag = (e: ReactPointerEvent<HTMLDivElement>) => {
    const d = dragRef.current
    if (!d.active) return
    if (d.moved) {
      suppressClickRef.current = true
      setTimeout(() => {
        suppressClickRef.current = false
      }, 0)
      try {
        if (d.pointerId >= 0 && e.currentTarget.hasPointerCapture(d.pointerId)) {
          e.currentTarget.releasePointerCapture(d.pointerId)
        }
      } catch {
        d.pointerId = -1
      }
    }
    dragRef.current.active = false
    setDragging(false)
  }

  const consumeSuppressedClick = () => {
    if (!suppressClickRef.current) return false
    suppressClickRef.current = false
    return true
  }

  return {
    transform,
    dragging,
    isManual,
    fitToView,
    focusOnWork,
    zoomBy,
    onPointerDown,
    onPointerMove,
    endDrag,
    consumeSuppressedClick,
  }
}
