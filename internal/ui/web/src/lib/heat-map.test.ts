import { expect, test } from "vite-plus/test"

import { actionsLabel, addDays, buildWeeks, kindCount, monthLabels, neighbour, weekdayOf } from "@/lib/heat-map"

const rolling = { start: "2025-12-07", end: "2026-11-30", days: [{ date: "2026-03-10", count: 7, level: 4 as const, kinds: { answer: 7 } }] }

test("the default view is 52 weeks of seven days, Sunday first, and the last week stops at today", () => {
  expect(weekdayOf(rolling.start)).toBe(0)
  const weeks = buildWeeks(rolling)
  expect(weeks).toHaveLength(52)
  expect(weeks.every((w) => w.length === 7)).toBe(true)
  const last = weeks[51]
  expect(last?.[0]?.date).toBe("2026-11-29")
  expect(last?.[1]?.date).toBe("2026-11-30")
  expect(last?.slice(2).every((c) => c === null)).toBe(true)
  const busy = weeks.flat().find((c) => c?.date === "2026-03-10")
  expect(busy).toMatchObject({ count: 7, level: 4 })
  expect(weeks.flat().filter((c) => c && c.count > 0)).toHaveLength(1)
})

test("a calendar year starts mid-week where January 1 falls and ends on December 31", () => {
  const weeks = buildWeeks({ start: "2026-01-01", end: "2026-12-31", days: [] })
  // 1 Jan 2026 is a Thursday: the first column has no Sunday to Wednesday.
  expect(weeks[0]?.map((c) => c?.date ?? null)).toEqual([null, null, null, null, "2026-01-01", "2026-01-02", "2026-01-03"])
  expect(weeks.at(-1)?.filter(Boolean).at(-1)?.date).toBe("2026-12-31")
  expect(weeks.flat().filter(Boolean)).toHaveLength(365)
})

test("a month is named once, where it begins, and a label that would crowd the next is dropped", () => {
  const labels = monthLabels(buildWeeks(rolling))
  const named = labels.filter(Boolean)
  expect(named).toEqual(["Dec", "Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov"])
  expect(labels[0]).toBe("Dec")
  expect(new Set(named).size).toBe(named.length)
  // March 29 is a Sunday: its week already holds April 1, so April is named and March is not.
  const crowded = monthLabels(buildWeeks({ start: "2026-03-29", end: "2026-06-30", days: [] }))
  expect(crowded.slice(0, 2)).toEqual(["", "Apr"])
})

test("arrow keys move a week sideways and a day up or down, and stop at the edges", () => {
  const range = { start: "2026-01-01", end: "2026-12-31" }
  expect(neighbour("2026-03-10", "ArrowRight", range)).toBe("2026-03-17")
  expect(neighbour("2026-03-10", "ArrowLeft", range)).toBe("2026-03-03")
  expect(neighbour("2026-03-10", "ArrowDown", range)).toBe("2026-03-11")
  expect(neighbour("2026-03-10", "ArrowUp", range)).toBe("2026-03-09")
  expect(neighbour("2026-01-01", "ArrowUp", range)).toBeNull()
  expect(neighbour("2026-12-31", "ArrowRight", range)).toBeNull()
  expect(neighbour("2026-03-10", "Home", range)).toBe("2026-01-06")
  expect(neighbour("2026-03-10", "End", range)).toBe("2026-12-29")
  expect(neighbour("2026-03-10", "a", range)).toBeNull()
})

test("counts read as plain sentences", () => {
  expect(actionsLabel(0)).toBe("No activity")
  expect(actionsLabel(1)).toBe("1 action")
  expect(actionsLabel(3)).toBe("3 actions")
  expect(kindCount("conversation", 2)).toBe("2 conversations started")
  expect(kindCount("signoff", 1)).toBe("1 sign-off")
  expect(addDays("2025-12-31", 1)).toBe("2026-01-01")
})
