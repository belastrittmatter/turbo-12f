import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { BoardPage, ProjectMetricsPage, ProjectPage, SloppinessPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser } from "@/lib/test-utils"
import { ProjectOverviewPage } from "@/pages/project/overview"
import { healthyProjectPage } from "@/pages/project/test-fixtures"

const metrics: ProjectMetricsPage = {
  project: "bakery-blog",
  range: "30d",
  fromMs: 0,
  toMs: 1,
  totals: { spans: 4, conversations: 2, seconds: 120, waitSeconds: 30, tokensIn: 1, tokensOut: 1, cacheRead: 0, cacheWrite: 0, costUsd: 0.67, toolCalls: 20, toolFailures: 1 },
  byRole: [{ key: "engineer", spans: 3, seconds: 90, tokens: 1200, costUsd: 0.5, toolCalls: 15, toolFailures: 1 }],
  byHarness: [{ key: "omp", spans: 4, seconds: 120, tokens: 1500, costUsd: 0.67, toolCalls: 20, toolFailures: 1 }],
  byModel: [{ key: "claude-sonnet-5-5", spans: 4, seconds: 120, tokens: 1500, costUsd: 0.67, toolCalls: 20, toolFailures: 1 }],
  byMode: [],
  phases: [{ phase: "build", seconds: 90, spans: 3 }],
  sloppiness: [
    { scope: "ui", metric: "contrast", title: "Low contrast text", unit: "count", direction: "lower", limit: 2, definition: "Text below the contrast limit", latest: 5, previous: 3, samples: 4, breaches: 2, points: [] },
  ],
}

const board: BoardPage = {
  project: "bakery-blog",
  repository: "acme/bakery-blog",
  repositoryUrl: "https://github.com/acme/bakery-blog",
  canEdit: true,
  viewer: "alice@example.com",
  total: 2,
  columns: [
    { id: "backlog", name: "Backlog", automations: [], cards: [{ id: "i1", number: 1, title: "Cart", excerpt: "", column: "backlog", confidence: 0, assignee: "", labels: [], createdAt: 0, updatedAt: 0 }] },
    { id: "implement", name: "Implement", automations: [], cards: [{ id: "i2", number: 2, title: "Menu", excerpt: "", column: "implement", confidence: 1, assignee: "bot", labels: [], createdAt: 0, updatedAt: 0 }] },
    { id: "verify", name: "Verify", automations: [], cards: [] },
    { id: "done", name: "Done", automations: [], cards: [] },
  ],
  assignees: [],
  labels: [],
  sync: { enabled: true },
  confidenceFormula: "",
}

const sloppiness: SloppinessPage = { scope: "code", project: "bakery-blog", range: "30d", fromMs: 0, toMs: 1, samples: 1, metrics: [], offenders: [] }

function serve(page: ProjectPage) {
  return ((path: string) => {
    if (path.startsWith("/api/p/bakery-blog/metrics")) return Promise.resolve(metrics)
    if (path.startsWith("/api/p/bakery-blog/board")) return Promise.resolve(board)
    if (path.startsWith("/api/metrics/sloppiness")) return Promise.resolve(sloppiness)
    if (path === "/api/p/bakery-blog") return Promise.resolve(page)
    return Promise.reject(new ApiError(404, "not found"))
  }) as typeof api.get
}

function renderProject() {
  return render(
    <MemoryRouter initialEntries={["/p/bakery-blog?view=detailed"]}>
      <Routes>
        <Route path="/p/:project" element={<ProjectOverviewPage />} />
      </Routes>
    </MemoryRouter>,
  )
}

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
})

afterEach(() => {
  teardownShellTestEnv()
})

test("a client of the owning team reads the client view: the decisions they can answer, then plain numbers and charts in Detailed", async () => {
  resetAppStore(viewerUser)
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, level: "client", role: "client", canStart: true }))
  const post = vi.spyOn(api, "post").mockResolvedValue({ notice: "Approved." })
  renderProject()

  expect(await screen.findByRole("heading", { name: /Needs you/ }, { timeout: 4000 })).toBeTruthy()
  expect(screen.getByText("Confirm release notes")).toBeTruthy()
  expect(screen.getByText("Planned work finished")).toBeTruthy()
  expect(screen.getByText("Next milestone")).toBeTruthy()
  expect(screen.getByText("Delivery over time")).toBeTruthy()
  expect(screen.queryByText("Harness and model health")).toBeNull()
  expect(screen.queryByText("Checks on the staged work")).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Approve" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r-20261125-100000-aa01/approve", { lane: "L1" }), { timeout: 4000 })
})

test("an operator opens the factory view with harness health, cost, queue, failures and sloppiness alerts", async () => {
  resetAppStore(operatorUser)
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, role: "operator" }))
  renderProject()

  expect(await screen.findByText("Harness and model health")).toBeTruthy()
  expect(await screen.findByText(/over their limit: Low contrast text|is over its limit: Low contrast text/)).toBeTruthy()
  expect(screen.getByRole("link", { name: "Open the sloppiness monitor" }).getAttribute("href")).toBe("/p/bakery-blog/analytics#sloppiness")
  expect(screen.getByText("Queue")).toBeTruthy()
  expect(screen.getByText("Failures")).toBeTruthy()
  expect(screen.queryByText("Plan drift")).toBeNull()
})

test("a member of the owning team who is not an operator gets the lead layout: lanes, plan drift, decisions and the board", async () => {
  resetAppStore(viewerUser)
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, level: "editor", role: "member" }))
  renderProject()

  expect(await screen.findByText("Plan drift")).toBeTruthy()
  expect(screen.getByText("Blockers")).toBeTruthy()
  expect(await screen.findByText("Implement")).toBeTruthy()
  expect(screen.queryByText("Harness and model health")).toBeNull()
  expect(screen.queryByText("Checks on the staged work")).toBeNull()
})

test("a viewer of the owning team reads the factory's checks, read-only", async () => {
  resetAppStore(viewerUser)
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, level: "viewer", role: "viewer", canStart: false }))
  renderProject()

  expect(await screen.findByText("Checks on the staged work")).toBeTruthy()
  expect(screen.getByText("Bugs found and missed")).toBeTruthy()
  expect(screen.queryByText("Delivery over time")).toBeNull()
})

test("the view follows the role, not a switch: the same person is a client of one team and a member of another", async () => {
  resetAppStore(viewerUser)
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, level: "client", role: "client", canStart: true }))
  renderProject()
  expect(await screen.findByText("Delivery over time")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Factory view" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Client view" })).toBeNull()

  cleanup()
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, level: "editor", role: "owner" }))
  renderProject()
  expect(await screen.findByText("Plan drift")).toBeTruthy()
  expect(screen.queryByText("Delivery over time")).toBeNull()
})
