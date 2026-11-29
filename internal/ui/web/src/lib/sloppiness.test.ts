import { expect, test } from "vite-plus/test"

import { breachedNow, compare, formatValue, trendGeometry } from "@/lib/sloppiness"

test("values read in their own unit", () => {
  expect(formatValue("count", 3)).toBe("3")
  expect(formatValue("count", 2.5)).toBe("2.5")
  expect(formatValue("ratio", 0.8)).toBe("80%")
  expect(formatValue("ratio", 0.0125)).toBe("1.3%")
  expect(formatValue("seconds", 7200)).toBe("2 h")
})

test("a lower number is better for a lower-is-better metric and worse for a higher-is-better one", () => {
  const lower = { unit: "count", direction: "lower" }
  expect(compare({ ...lower, latest: 2, previous: 5 })?.verdict).toBe("better")
  expect(compare({ ...lower, latest: 5, previous: 2 })?.verdict).toBe("worse")
  const higher = { unit: "ratio", direction: "higher" }
  expect(compare({ ...higher, latest: 0.6, previous: 0.9 })?.verdict).toBe("worse")
  expect(compare({ ...higher, latest: 0.9, previous: 0.6 })?.verdict).toBe("better")
  expect(compare({ ...higher, latest: 0.801, previous: 0.8 })?.verdict).toBe("same")
  expect(compare({ ...lower, latest: 2, previous: null })).toBeNull()
  expect(compare({ ...lower, latest: null, previous: 2 })).toBeNull()
})

test("the limit is breached on the bad side only", () => {
  expect(breachedNow({ latest: 0.5, direction: "higher", limit: 0.8 })).toBe(true)
  expect(breachedNow({ latest: 0.8, direction: "higher", limit: 0.8 })).toBe(false)
  expect(breachedNow({ latest: 4, direction: "lower", limit: 3 })).toBe(true)
  expect(breachedNow({ latest: 3, direction: "lower", limit: 3 })).toBe(false)
  expect(breachedNow({ latest: null, direction: "lower", limit: 3 })).toBe(false)
})

test("trend points are placed by day across the range and the bad side of the limit is tinted", () => {
  const from = Date.parse("2026-11-01T00:00:00Z")
  const to = Date.parse("2026-12-01T00:00:00Z")
  const points = [
    { day: "2026-11-02", value: 1, n: 1 },
    { day: "2026-11-20", value: 6, n: 2 },
  ]
  const g = trendGeometry({ points, limit: 3, direction: "lower" }, from, to, 260, 72)
  expect(g.dots).toHaveLength(2)
  const [a, b] = g.dots
  expect(a && b && a.x < b.x).toBe(true)
  expect(a && b && a.y > b.y).toBe(true)
  expect(g.badTo).toBe(g.limitY)
  expect(g.path.startsWith("M")).toBe(true)

  const higher = trendGeometry({ points, limit: 3, direction: "higher" }, from, to, 260, 72)
  expect(higher.badFrom).toBe(higher.limitY)

  const none = trendGeometry({ points: [], limit: 0, direction: "lower" }, from, to, 260, 72)
  expect(none.dots).toEqual([])
  expect(Number.isFinite(none.limitY)).toBe(true)
})
