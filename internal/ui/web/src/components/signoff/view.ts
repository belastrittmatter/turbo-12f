export type View = { s: number; x: number; y: number }
export type Size = { w: number; h: number }

export const MIN_SCALE = 0.05
export const MAX_SCALE = 8
export const ZOOM_STEP = 1.25
const KEEP = 64

const clampScale = (s: number) => Math.min(MAX_SCALE, Math.max(MIN_SCALE, s))

export function fitView(pane: Size, content: Size): View {
  if (content.w <= 0 || content.h <= 0) return { s: 1, x: 0, y: 0 }
  const s = clampScale(Math.min(1, pane.w / content.w, pane.h / content.h))
  return { s, x: (pane.w - content.w * s) / 2, y: (pane.h - content.h * s) / 2 }
}

export function zoomAt(v: View, scale: number, cx: number, cy: number): View {
  const s = clampScale(scale)
  const k = s / v.s
  return { s, x: cx - (cx - v.x) * k, y: cy - (cy - v.y) * k }
}

export function panBy(v: View, dx: number, dy: number): View {
  return { ...v, x: v.x + dx, y: v.y + dy }
}

export function keepInPane(v: View, pane: Size, content: Size): View {
  const w = content.w * v.s
  const h = content.h * v.s
  const keepX = Math.min(KEEP, w, pane.w)
  const keepY = Math.min(KEEP, h, pane.h)
  return { s: v.s, x: Math.min(pane.w - keepX, Math.max(keepX - w, v.x)), y: Math.min(pane.h - keepY, Math.max(keepY - h, v.y)) }
}

export const toImage = (v: View, px: number, py: number) => ({ x: (px - v.x) / v.s, y: (py - v.y) / v.s })
export const toPane = (v: View, ix: number, iy: number) => ({ x: v.x + ix * v.s, y: v.y + iy * v.s })

const DOM_DELTA_LINE = 1
const DOM_DELTA_PAGE = 2
const PX_PER_LINE = 16
const PX_PER_PAGE = 400
const ZOOM_PER_WHEEL_PX = 0.0025

const wheelDeltaPx = (deltaY: number, deltaMode: number): number =>
  deltaMode === DOM_DELTA_LINE ? deltaY * PX_PER_LINE : deltaMode === DOM_DELTA_PAGE ? deltaY * PX_PER_PAGE : deltaY

export const wheelFactor = (deltaY: number, deltaMode: number): number => Math.exp(-wheelDeltaPx(deltaY, deltaMode) * ZOOM_PER_WHEEL_PX)

export const percent = (s: number) => `${Math.round(s * 100)}%`
