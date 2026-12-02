import { expect, test } from "vite-plus/test"

import type { TimelineSpan, TimelineWait } from "@/api/types"
import { RUNNING_BAR_GROWTH_CAP_MS, clampWindow, endOf, failedExit, fitDomain, ganttLinks, ganttRows, laneSummaries, panWindow, snapshotNow, ticks, zoomWindow } from "@/lib/gantt"

const t0 = Date.parse("2026-11-20T10:00:00Z")

function span(over: Partial<TimelineSpan>): TimelineSpan {
  return {
    id: "s", role: "engineer", lane: "t1", mode: "", harness: "omp", model: "claude-sonnet-5-5", run: "", startMs: t0, endMs: t0 + 60_000,
    tokensIn: 0, tokensOut: 0, cacheRead: 0, cacheWrite: 0, costUsd: 0, costSource: "reported", toolCalls: 0, toolFailures: 0, exit: "accepted", error: "", ...over,
  }
}

function wait(over: Partial<TimelineWait>): TimelineWait {
  return { id: "w", kind: "question", waitingOn: "person", lane: "", startMs: t0, endMs: t0 + 30_000, ...over }
}

test("rows group by lane then role, in the order work started, with each lane's waits last", () => {
  const rows = ganttRows({
    spans: [
      span({ id: "e1", role: "engineer", lane: "t1", startMs: t0 + 300_000 }),
      span({ id: "a1", role: "analyzer", lane: "t1", startMs: t0 + 120_000 }),
      span({ id: "c1", role: "context-creator", lane: "", startMs: t0 }),
      span({ id: "e2", role: "engineer", lane: "t1", startMs: t0 + 400_000 }),
    ],
    waits: [wait({ id: "w1", lane: "t1", startMs: t0 + 200_000 }), wait({ id: "w0", lane: "", startMs: t0 + 10_000 })],
  })
  expect(rows.map((r) => r.key)).toEqual([
    "lane:",
    "spans::context-creator",
    "waits:",
    "lane:t1",
    "spans:t1:analyzer",
    "spans:t1:engineer",
    "waits:t1",
  ])
  const engineer = rows.find((r) => r.key === "spans:t1:engineer")
  expect(engineer?.kind === "spans" && engineer.spans.map((s) => s.id)).toEqual(["e1", "e2"])
})

test("a lane summary lists its sessions and waits in start order, runs to now while one is open, and orders lanes by first start", () => {
  const lanes = laneSummaries(
    {
      spans: [
        span({ id: "e1", lane: "t1", startMs: t0 + 120_000, endMs: null }),
        span({ id: "a1", lane: "t1", startMs: t0, endMs: t0 + 60_000 }),
        span({ id: "c1", lane: "", startMs: t0 - 5_000, endMs: t0 }),
      ],
      waits: [wait({ id: "w1", lane: "t1", startMs: t0 + 60_000, endMs: t0 + 120_000 })],
    },
    t0 + 300_000,
  )
  expect(lanes.map((l) => l.lane)).toEqual(["", "t1"])
  const t1 = lanes.find((l) => l.lane === "t1")
  expect(t1?.items.map((i) => i.key)).toEqual(["span:a1", "wait:w1", "span:e1"])
  expect(t1?.items.map((i) => i.seconds)).toEqual([60, 60, 180])
  expect(t1?.seconds).toBe(300)
  expect(t1?.running).toBe(true)
  expect(t1?.endMs).toBe(t0 + 300_000)
  expect(lanes.find((l) => l.lane === "")?.running).toBe(false)
})

test("the fitted domain covers every bar, reaches now while something runs, and is never empty", () => {
  const done = fitDomain({ spans: [span({})], waits: [], startMs: t0, endMs: t0 + 60_000 }, t0 + 999_999)
  expect(done.start).toBeLessThan(t0)
  expect(done.end).toBeGreaterThan(t0 + 60_000)
  expect(done.end).toBeLessThan(t0 + 70_000)

  const running = fitDomain({ spans: [span({ endMs: null })], waits: [], startMs: t0, endMs: t0 }, t0 + 120_000)
  expect(running.end).toBeGreaterThanOrEqual(t0 + 120_000)

  const empty = fitDomain({ spans: [], waits: [], startMs: null, endMs: null }, t0)
  expect(empty.end - empty.start).toBeGreaterThan(0)
})

test("a running bar ends where the timeline ends", () => {
  expect(endOf(span({ endMs: null }), 42)).toBe(42)
  expect(endOf(span({ endMs: 7 }), 42)).toBe(7)
})

test("a running bar is measured to the viewer's clock, but only a little past the moment the page was read", () => {
  const read = t0 + 120_000
  expect(snapshotNow(read, read + 4_000)).toBe(read + 4_000)
  expect(snapshotNow(read, read + RUNNING_BAR_GROWTH_CAP_MS)).toBe(read + RUNNING_BAR_GROWTH_CAP_MS)
  expect(snapshotNow(read, read + 9 * 60_000)).toBe(read + RUNNING_BAR_GROWTH_CAP_MS)
  expect(snapshotNow(read, read - 5_000)).toBe(read)
  expect(snapshotNow(undefined, 42)).toBe(42)
})

test("zoom keeps the point under the cursor still and stays inside the full domain", () => {
  const full = { start: 0, end: 100_000 }
  const zoomed = zoomWindow(full, full, 2, 0.25)
  expect(zoomed).toEqual({ start: 12_500, end: 62_500 })
  expect(zoomWindow(zoomed, full, 0.1, 0.5)).toEqual(full)
  const tight = zoomWindow({ start: 0, end: 1500 }, { start: 0, end: 1500 }, 1000)
  expect(tight.end - tight.start).toBe(1000)
})

test("panning stops at the edges", () => {
  const full = { start: 0, end: 1000 }
  const win = { start: 100, end: 300 }
  expect(panWindow(win, full, 0.5)).toEqual({ start: 200, end: 400 })
  expect(panWindow(win, full, -5)).toEqual({ start: 0, end: 200 })
  expect(panWindow(win, full, 50)).toEqual({ start: 800, end: 1000 })
  expect(clampWindow({ start: -50, end: 5000 }, full)).toEqual(full)
})

test("ticks fall on round times no closer than the minimum gap", () => {
  const win = { start: t0, end: t0 + 10 * 60_000 }
  const marks = ticks(win, 900, 90)
  expect(marks.length).toBeGreaterThan(2)
  for (let i = 1; i < marks.length; i++) expect((marks[i] ?? 0) - (marks[i - 1] ?? 0)).toBeGreaterThanOrEqual(60_000)
  for (const m of marks) expect(m).toBeGreaterThanOrEqual(win.start)
  expect(ticks({ start: 5, end: 5 }, 900)).toEqual([])
})

test("only a finished span that did not end cleanly counts as failed", () => {
  expect(failedExit(span({ exit: "rejected" }))).toBe(true)
  expect(failedExit(span({ exit: "accepted" }))).toBe(false)
  expect(failedExit(span({ exit: "", endMs: t0 + 1 }))).toBe(false)
  expect(failedExit(span({ exit: "timed-out", endMs: null }))).toBe(false)
})

test("each finished bar is joined to the first one that starts after it ends, across rows and waits", () => {
  const links = ganttLinks({
    spans: [
      span({ id: "c", role: "context-creator", lane: "", startMs: t0, endMs: t0 + 60_000 }),
      span({ id: "s", role: "strategist", lane: "", startMs: t0 + 90_000, endMs: t0 + 150_000 }),
      span({ id: "e", role: "engineer", lane: "t1", startMs: t0 + 200_000, endMs: null }),
    ],
    waits: [wait({ id: "w", startMs: t0 + 60_000, endMs: t0 + 90_000 })],
  })
  expect(links).toEqual([
    { from: "span:c", to: "wait:w" },
    { from: "wait:w", to: "span:s" },
    { from: "span:s", to: "span:e" },
  ])
})
