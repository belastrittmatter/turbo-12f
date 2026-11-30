import { expect, test } from "vite-plus/test"

import { fitView, keepInPane, MAX_SCALE, toImage, toPane, wheelFactor, zoomAt } from "./view"

test("fit centres the whole screenshot and never blows a small one up", () => {
  expect(fitView({ w: 1000, h: 500 }, { w: 400, h: 1000 })).toEqual({ s: 0.5, x: 400, y: 0 })
  expect(fitView({ w: 1000, h: 800 }, { w: 200, h: 100 })).toEqual({ s: 1, x: 400, y: 350 })
})

test("zooming about a point keeps the screenshot point under it where it was", () => {
  const v = { s: 1, x: 40, y: 10 }
  const zoomed = zoomAt(v, 2.5, 300, 200)
  expect(toImage(zoomed, 300, 200)).toEqual(toImage(v, 300, 200))
  expect(zoomAt(v, 100, 0, 0).s).toBe(MAX_SCALE)
})

test("a screenshot cannot be dragged out of the pane", () => {
  const pane = { w: 500, h: 400 }
  const content = { w: 1000, h: 2000 }
  const far = keepInPane({ s: 1, x: -99999, y: 99999 }, pane, content)
  expect(far.x).toBeLessThan(0)
  expect(far.x + content.w).toBeGreaterThan(0)
  expect(far.y).toBeLessThan(pane.h)
  const at = toPane(far, 0, 0)
  expect(at).toEqual({ x: far.x, y: far.y })
})

test("a trackpad pinch (small ctrl+wheel steps) zooms in when it spreads", () => {
  expect(wheelFactor(-10, 0)).toBeGreaterThan(1)
  expect(wheelFactor(10, 0)).toBeLessThan(1)
  expect(wheelFactor(-1, 1)).toBeGreaterThan(wheelFactor(-1, 0))
})
