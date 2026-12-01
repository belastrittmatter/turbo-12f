import { cleanup, render, screen, within } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, expect, test } from "vite-plus/test"

import type { TimelinePage, TimelineSpan } from "@/api/types"
import { ToolErrorsTile } from "@/components/overview/detail-tiles"

afterEach(cleanup)

const span = (id: string, role: string, toolCalls: number, toolFailures: number, extra: Partial<TimelineSpan> = {}): TimelineSpan => ({
  id,
  role,
  lane: "t1",
  mode: "turn",
  harness: "omp",
  model: "sonnet",
  run: "r",
  startMs: 1000,
  endMs: 2000,
  tokensIn: 1,
  tokensOut: 1,
  cacheRead: 0,
  cacheWrite: 0,
  costUsd: 0,
  costSource: "",
  toolCalls,
  toolFailures,
  exit: "accepted",
  error: "",
  ...extra,
})

function renderTile(spans: TimelineSpan[]) {
  const timeline: TimelinePage = {
    conversation: "r1",
    project: "",
    startMs: 1,
    endMs: 3000,
    asOfMs: 3000,
    running: false,
    spans,
    waits: [],
    totals: {
      spans: spans.length,
      conversations: 1,
      seconds: 1,
      waitSeconds: 0,
      tokensIn: 0,
      tokensOut: 0,
      cacheRead: 0,
      cacheWrite: 0,
      costUsd: 0,
      toolCalls: spans.reduce((n, s) => n + s.toolCalls, 0),
      toolFailures: spans.reduce((n, s) => n + s.toolFailures, 0),
    },
  }
  return render(
    <MemoryRouter>
      <ToolErrorsTile id="r1" detailed timeline={{ data: timeline, error: null, loading: false, refetch: () => {} }} />
    </MemoryRouter>,
  )
}

test("steps are ranked by failed calls, the failure rate is the figure and amber starts at one in ten", () => {
  renderTile([span("a", "engineer", 100, 12), span("b", "qa", 20, 4), span("c", "analyze", 50, 1), span("d", "static", 30, 0)])

  const rows = within(screen.getByRole("heading", { name: "By step" }).parentElement!).getAllByRole("listitem")
  expect(rows.map((r) => r.textContent)).toEqual([expect.stringMatching(/^Build12\/10012%$/), expect.stringMatching(/^Checks4\/2020%$/), expect.stringMatching(/^Plan1\/502%$/)])
  expect(within(rows[0]!).getByText("12%").className).toContain("text-warning")
  expect(within(rows[2]!).getByText("2%").className).not.toContain("text-warning")

  const totals = screen.getByRole("list", { name: "Tool errors" })
  expect(within(totals).getByText("17").className).not.toContain("text-warning")
  expect(within(totals).getByText("Build")).toBeTruthy()
})

test("the failure totals stay calm below one failed call in ten", () => {
  renderTile([span("a", "engineer", 100, 3)])
  const totals = screen.getByRole("list", { name: "Tool errors" })
  expect(within(totals).getByText("3").className).not.toContain("text-warning")
  expect(within(totals).getByText("3%").className).not.toContain("text-warning")
})

test("only the three worst runs are listed, a run that ended in an error first, and the rest is in Evidence", () => {
  renderTile([
    span("a", "engineer", 10, 5),
    span("b", "qa", 10, 3),
    span("c", "analyze", 10, 2),
    span("d", "static", 10, 1),
    span("e", "context-creator", 4, 0, { exit: "error", error: "rate limit exceeded" }),
  ])

  const runs = within(screen.getByRole("heading", { name: "Worst runs" }).parentElement!).getAllByRole("listitem")
  expect(runs).toHaveLength(3)
  expect(runs[0]!.textContent).toContain("rate limit exceeded")
  expect(runs[1]!.textContent).toContain("5/10")
  const more = screen.getByRole("link", { name: "2 more in Evidence" })
  expect(more.getAttribute("href")).toBe("/c/r1/evidence/factory?view=detailed")
})

test("when no call failed and no run ended in an error the tile says so and lists nothing", () => {
  renderTile([span("a", "engineer", 40, 0)])
  expect(screen.getByText("No tool call failed.")).toBeTruthy()
  expect(screen.queryByRole("heading", { name: "By step" })).toBeNull()
  expect(screen.queryByRole("heading", { name: "Worst runs" })).toBeNull()
})
