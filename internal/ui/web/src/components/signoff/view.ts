/** Where a screenshot sits in its pane: its scale, and where its top-left corner is, in pane pixels. */
export type View = { s: number; x: number; y: number }
export type Size = { w: number; h: number }

export const MIN_SCALE = 0.05
export const MAX_SCALE = 8
export const ZOOM_STEP = 1.25
/** How much of a screenshot stays in the pane however far it is dragged. */
const KEEP = 64

const clampScale = (s: number) => Math.min(MAX_SCALE, Math.max(MIN_SCALE, s))

/** The whole screenshot in the pane, centred; a small one is not blown up. */
export function fitView(pane: Size, content: Size): View {
  if (content.w <= 0 || content.h <= 0) return { s: 1, x: 0, y: 0 }
  const s = clampScale(Math.min(1, pane.w / content.w, pane.h / content.h))
  return { s, x: (pane.w - content.w * s) / 2, y: (pane.h - content.h * s) / 2 }
}

/** Zooms to `scale` keeping the image point under (cx, cy) where it is. */
export function zoomAt(v: View, scale: number, cx: number, cy: number): View {
  const s = clampScale(scale)
  const k = s / v.s
  return { s, x: cx - (cx - v.x) * k, y: cy - (cy - v.y) * k }
}

export function panBy(v: View, dx: number, dy: number): View {
  return { ...v, x: v.x + dx, y: v.y + dy }
}

/** Keeps a corner of the screenshot in the pane, so it cannot be dragged out of reach. */
export function keepInPane(v: View, pane: Size, content: Size): View {
  const w = content.w * v.s
  const h = content.h * v.s
  const keepX = Math.min(KEEP, w, pane.w)
  const keepY = Math.min(KEEP, h, pane.h)
  return { s: v.s, x: Math.min(pane.w - keepX, Math.max(keepX - w, v.x)), y: Math.min(pane.h - keepY, Math.max(keepY - h, v.y)) }
}

/** A pane point as a point of the screenshot, and back. */
export const toImage = (v: View, px: number, py: number) => ({ x: (px - v.x) / v.s, y: (py - v.y) / v.s })
export const toPane = (v: View, ix: number, iy: number) => ({ x: v.x + ix * v.s, y: v.y + iy * v.s })

/** How much one wheel event zooms by. Trackpad pinch arrives as small ctrl+wheel steps; a mouse wheel as whole lines. */
export function wheelFactor(deltaY: number, deltaMode: number): number {
  const px = deltaMode === 1 ? deltaY * 16 : deltaMode === 2 ? deltaY * 400 : deltaY
  return Math.exp(-px * 0.0025)
}

export const percent = (s: number) => `${Math.round(s * 100)}%`
