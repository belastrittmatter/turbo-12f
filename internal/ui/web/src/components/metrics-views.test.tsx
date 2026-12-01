import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { SloppinessPage, TimelinePage, TimelineSpan } from "@/api/types"
import { GanttChart } from "@/components/gantt-chart"
import { SloppinessMonitor } from "@/components/sloppiness-monitor"
import { TimelineTile } from "@/components/timeline-tile"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"

const t0 = Date.parse("2026-11-20T10:00:00Z")

function span(over: Partial<TimelineSpan>): TimelineSpan {
  return {
    id: "s", role: "engineer", lane: "t1", mode: "", harness: "omp", model: "anthropic/claude-sonnet-5-5", run: "", startMs: t0, endMs: t0 + 8 * 60_000,
    tokensIn: 120_000, tokensOut: 8_000, cacheRead: 400_000, cacheWrite: 30_000, costUsd: 0.42, costSource: "estimated:2026-11-13", toolCalls: 12, toolFailures: 2,
    exit: "accepted", error: "", ...over,
  }
}

const timeline: TimelinePage = {
  conversation: "r-20261120-100000-aaaa",
  project: "bakery-blog",
  startMs: t0,
  endMs: t0 + 20 * 60_000,
  asOfMs: t0 + 20 * 60_000,
  running: false,
  spans: [
    span({ id: "c1", role: "context-creator", lane: "", startMs: t0, endMs: t0 + 40_000, toolCalls: 3, toolFailures: 0 }),
    span({ id: "a1", role: "analyzer", lane: "t1", mode: "analyze", harness: "agy", model: "gemini-4-carbon", startMs: t0 + 5 * 60_000, endMs: t0 + 6 * 60_000, costSource: "reported" }),
    span({ id: "e1", role: "engineer", lane: "t1", startMs: t0 + 6 * 60_000, endMs: t0 + 14 * 60_000, exit: "rejected" }),
  ],
  waits: [{ id: "w1", kind: "question", waitingOn: "person", lane: "", startMs: t0 + 40_000, endMs: t0 + 4 * 60_000 }],
  totals: { spans: 3, conversations: 1, seconds: 580, waitSeconds: 200, tokensIn: 360_000, tokensOut: 24_000, cacheRead: 1_200_000, cacheWrite: 90_000, costUsd: 1.26, toolCalls: 27, toolFailures: 4 },
}

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  cleanup()
  teardownShellTestEnv()
})

test("the Gantt chart draws a focusable bar per session and a hatched bar per wait, and says what each did", () => {
  render(<GanttChart page={timeline} now={t0 + 30 * 60_000} />)

  const bars = screen.getAllByRole("img").filter((el) => el.getAttribute("tabindex") === "0")
  expect(bars).toHaveLength(4)
  const engineer = bars.find((b) => b.getAttribute("aria-label")?.startsWith("Developer, Build"))
  expect(engineer?.getAttribute("aria-label")).toContain("Omp")
  expect(engineer?.getAttribute("aria-label")).toContain("Claude Sonnet 5 5")
  expect(engineer?.getAttribute("aria-label")).toContain("8 min")
  expect(engineer?.getAttribute("aria-label")).toContain("12 tool calls, 2 failed")
  expect(engineer?.getAttribute("aria-label")).toContain("ended rejected")
  expect(bars.some((b) => b.getAttribute("aria-label")?.startsWith("Waiting for an answer, 3 min"))).toBe(true)

  const chart = screen.getByRole("group", { name: /Agent timeline/ })
  expect(within(chart).getByText("Whole conversation")).toBeTruthy()
  expect(within(chart).getByText("Lane t1")).toBeTruthy()
  const legend = screen.getByRole("list", { name: "Legend" })
  expect(within(legend).getByText("Developer")).toBeTruthy()
  expect(within(legend).getByText("Waiting on a person")).toBeTruthy()
  expect(within(legend).getByText("Did not finish cleanly")).toBeTruthy()
})

test("thin decorative lines join each bar to the one that came next, and stay when zoomed", () => {
  render(<GanttChart page={timeline} now={t0 + 30 * 60_000} />)
  const chart = screen.getByRole("group", { name: /Agent timeline/ })
  const lines = () => chart.querySelectorAll("g[aria-hidden='true'].pointer-events-none path")
  expect(lines()).toHaveLength(3)

  fireEvent.click(screen.getByRole("button", { name: "Zoom in" }))
  expect(lines().length).toBeGreaterThan(0)
})

test("focusing a bar shows its tokens, cost and tool calls", () => {
  render(<GanttChart page={timeline} now={t0 + 30 * 60_000} />)
  const engineer = screen.getAllByRole("img").find((b) => b.getAttribute("aria-label")?.startsWith("Developer, Build"))
  if (!engineer) throw new Error("no engineer bar")
  fireEvent.focus(engineer)
  const tip = screen.getByRole("tooltip")
  expect(within(tip).getByText("Tokens in").nextSibling?.textContent).toBe("120,000")
  expect(within(tip).getByText("Cache read").nextSibling?.textContent).toBe("400,000")
  expect(within(tip).getByText("Cost").nextSibling?.textContent).toBe("$0.42")
  expect(within(tip).getByText("Failed calls").nextSibling?.textContent).toBe("2")
  expect(within(tip).getByText(/Cost estimated from tokens/)).toBeTruthy()
  fireEvent.blur(engineer)
  expect(screen.queryByRole("tooltip")).toBeNull()
})

test("the keyboard zooms and pans the chart, and zero fits everything again", () => {
  render(<GanttChart page={timeline} now={t0 + 30 * 60_000} />)
  const chart = screen.getByRole("group", { name: /Agent timeline/ })
  const fit = screen.getByRole("button", { name: "Fit all" }) as HTMLButtonElement
  const out = screen.getByRole("button", { name: "Zoom out" }) as HTMLButtonElement
  expect(fit.disabled).toBe(true)
  expect(out.disabled).toBe(true)

  fireEvent.keyDown(chart, { key: "+" })
  expect(fit.disabled).toBe(false)
  fireEvent.keyDown(chart, { key: "ArrowRight" })
  fireEvent.keyDown(chart, { key: "-" })
  fireEvent.keyDown(chart, { key: "0" })
  expect(fit.disabled).toBe(true)

  fireEvent.click(screen.getByRole("button", { name: "Zoom in" }))
  expect(fit.disabled).toBe(false)
  fireEvent.click(fit)
  expect(fit.disabled).toBe(true)
})

test("the same numbers are available as a table", () => {
  render(<GanttChart page={timeline} now={t0 + 30 * 60_000} />)
  const table = screen.getByRole("table")
  expect(within(table).getAllByRole("row")).toHaveLength(4)
  expect(within(table).getByText("Whole conversation")).toBeTruthy()
  expect(within(table).getAllByText("12 (2 failed)", { exact: false })).toHaveLength(2)
})

test("a running session is drawn to the end of the timeline and labelled as running", () => {
  const running: TimelinePage = { ...timeline, running: true, spans: [span({ id: "r1", endMs: null, exit: "" })], waits: [] }
  render(<GanttChart page={running} now={t0 + 10 * 60_000} />)
  const bar = screen.getAllByRole("img").find((b) => b.getAttribute("tabindex") === "0")
  expect(bar?.getAttribute("aria-label")).toContain("running since")
  expect(within(screen.getByRole("table")).getByText("running")).toBeTruthy()
})

test("a running bar is not stretched past what the snapshot knew when the page stopped updating", () => {
  // The page was read two minutes into the session; the viewer's clock says nine (a tab nobody touched, or a cache).
  vi.useFakeTimers({ toFake: ["Date"] })
  vi.setSystemTime(t0 + 9 * 60_000)
  const stale: TimelinePage = { ...timeline, running: true, asOfMs: t0 + 2 * 60_000, spans: [span({ id: "r1", lane: "t9", endMs: null, exit: "" })], waits: [] }
  render(<GanttChart page={stale} />)
  const lane = screen.getByText("Lane t9", { selector: "details span" }).closest("details")
  if (!lane) throw new Error("no lane t9 strip")
  expect(within(lane).getByText("3 min", { exact: false }).textContent).toContain("so far")
  vi.useRealTimers()
})

test("narrow pages get one stacked bar per lane: a segment per step, a hatched one per wait, and a step list with durations", () => {
  render(<GanttChart page={timeline} now={t0 + 30 * 60_000} />)
  const lane = screen.getByText("Lane t1", { selector: "details span" }).closest("details")
  if (!lane) throw new Error("no lane t1 strip")
  expect(within(lane).getByText("9 min · from", { exact: false })).toBeTruthy()
  const rows = within(lane).getAllByRole("listitem")
  expect(rows.map((r) => r.textContent)).toEqual([expect.stringContaining("1 min"), expect.stringContaining("8 min")])
  expect(rows[1]?.textContent).toContain("Ended rejected")

  const whole = screen.getByText("Whole conversation", { selector: "details span" }).closest("details")
  if (!whole) throw new Error("no whole conversation strip")
  expect(within(whole).getAllByRole("listitem").map((r) => r.textContent)).toEqual([expect.stringContaining("40 s"), expect.stringContaining("3 min")])
})

test("the overview tile loads the timeline of its conversation and shows totals over the chart", async () => {
  const get = vi.spyOn(api, "get").mockResolvedValue(timeline)
  render(
    <MemoryRouter>
      <TimelineTile id="r-20261120-100000-aaaa" />
    </MemoryRouter>,
  )
  expect(await screen.findByText("Agent time")).toBeTruthy()
  expect(get.mock.calls[0]?.[0]).toBe("/api/c/r-20261120-100000-aaaa/timeline")
  expect(screen.getByText("$1.26")).toBeTruthy()
  expect(screen.getByText("27")).toBeTruthy()
  expect(screen.getByText("4 failed")).toBeTruthy()
  expect(screen.getByRole("group", { name: /Agent timeline/ })).toBeTruthy()
})

test("a conversation with no finished session says so instead of drawing an empty chart", async () => {
  vi.spyOn(api, "get").mockResolvedValue({ ...timeline, spans: [], waits: [], startMs: null, endMs: null, totals: { ...timeline.totals, spans: 0, conversations: 0 } })
  render(
    <MemoryRouter>
      <TimelineTile id="r-1" />
    </MemoryRouter>,
  )
  expect(await screen.findByText(/No agent has started yet/)).toBeTruthy()
  expect(screen.queryByRole("group", { name: /Agent timeline/ })).toBeNull()
})

const sloppiness = (scope: string): SloppinessPage => ({
  scope,
  project: "",
  range: "30d",
  fromMs: Date.parse("2026-10-29T00:00:00Z"),
  toMs: Date.parse("2026-11-28T00:00:00Z"),
  samples: 5,
  metrics: [
    {
      scope: "code", metric: "code.mutation_score", title: "Mutation score", unit: "ratio", direction: "higher", limit: 0.8,
      definition: "Share of mutants of the changed lines that the tests kill.", latest: 0.5, previous: 0.7, samples: 3, breaches: 2,
      points: [
        { day: "2026-11-10", value: 0.7, n: 1 },
        { day: "2026-11-20", value: 0.5, n: 2 },
      ],
    },
    {
      scope: "code", metric: "code.repair_loops", title: "Repair loops", unit: "count", direction: "lower", limit: 3,
      definition: "Times a lane was sent back.", latest: 1, previous: 4, samples: 2, breaches: 0, points: [{ day: "2026-11-20", value: 1, n: 2 }],
    },
    {
      scope: "code", metric: "code.escaped_defects", title: "Escaped defects", unit: "count", direction: "lower", limit: 0,
      definition: "Bugs people reported.", latest: null, previous: null, samples: 0, breaches: 0, points: [],
    },
  ],
  offenders: [
    {
      conversation: "r-20261120-100000-aaaa", title: "Bakery blog: reader comments", project: "bakery-blog", observedMs: Date.parse("2026-11-20T10:00:00Z"), breaches: 2,
      offences: [{ scope: "code", metric: "code.mutation_score", title: "Mutation score", unit: "ratio", value: 0.4, limit: 0.8 }],
    },
  ],
})

test("the monitor shows each metric against its limit and links the worst conversations", async () => {
  const get = vi.spyOn(api, "get").mockImplementation((path: string) => Promise.resolve(sloppiness(new URLSearchParams(path.split("?")[1]).get("scope") ?? "")))
  render(
    <MemoryRouter>
      <SloppinessMonitor project="bakery-blog" />
    </MemoryRouter>,
  )
  expect(await screen.findByText("Mutation score")).toBeTruthy()
  expect(get.mock.calls[0]?.[0]).toBe("/api/metrics/sloppiness?scope=code&range=30d&project=bakery-blog")

  const cards = screen.getAllByRole("listitem").filter((li) => li.querySelector("h3"))
  expect(cards).toHaveLength(3)
  const mutation = cards.find((c) => within(c).queryByText("Mutation score")) as HTMLElement
  expect(within(mutation).getByText("50%")).toBeTruthy()
  expect(within(mutation).getByText("Past the limit")).toBeTruthy()
  expect(within(mutation).getByText("20% worse than before")).toBeTruthy()
  expect(within(mutation).getByRole("img", { name: /Mutation score over the last 30d: 2 days measured, latest 50%, limit 80%/ })).toBeTruthy()
  const loops = cards.find((c) => within(c).queryByText("Repair loops")) as HTMLElement
  expect(within(loops).getByText("Within the limit")).toBeTruthy()
  expect(within(loops).getByText("3 better than before")).toBeTruthy()
  const escaped = cards.find((c) => within(c).queryByText("Escaped defects")) as HTMLElement
  expect(within(escaped).getByText(/Nothing measured yet in this range\./)).toBeTruthy()

  const link = screen.getByRole("link", { name: "Bakery blog: reader comments" })
  expect(link.getAttribute("href")).toBe("/c/r-20261120-100000-aaaa/overview")
  expect(screen.getByText("2 past the limit", { selector: "span" })).toBeTruthy()
})

test("changing the scope or the range asks for that slice", async () => {
  const get = vi.spyOn(api, "get").mockImplementation((path: string) => Promise.resolve(sloppiness(new URLSearchParams(path.split("?")[1]).get("scope") ?? "")))
  render(
    <MemoryRouter>
      <SloppinessMonitor />
    </MemoryRouter>,
  )
  await screen.findByText("Mutation score")
  fireEvent.click(screen.getByRole("button", { name: "Questions" }))
  await waitFor(() => expect(get.mock.calls.map((c) => c[0])).toContain("/api/metrics/sloppiness?scope=questions&range=30d"))
  fireEvent.click(screen.getByRole("button", { name: "Last 7 days" }))
  await waitFor(() => expect(get.mock.calls.map((c) => c[0])).toContain("/api/metrics/sloppiness?scope=questions&range=7d"))
  expect(screen.getByText("Sloppiness across the factory")).toBeTruthy()
})

test("when nothing is past its limit the offenders list says so", async () => {
  vi.spyOn(api, "get").mockResolvedValue({ ...sloppiness("code"), offenders: [] })
  render(
    <MemoryRouter>
      <SloppinessMonitor />
    </MemoryRouter>,
  )
  expect(await screen.findByText("Nothing is past its limit in this range.")).toBeTruthy()
})
