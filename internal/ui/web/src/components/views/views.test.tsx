import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { BoardPage, ProjectMetricsPage, ProjectPage, SloppinessPage } from "@/api/types"
import { AudienceSwitch } from "@/components/views/audience-switch"
import { forgetSavedViews } from "@/lib/audience"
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
    <MemoryRouter initialEntries={["/p/bakery-blog"]}>
      <AudienceSwitch />
      <Routes>
        <Route path="/p/:project" element={<ProjectOverviewPage />} />
      </Routes>
    </MemoryRouter>,
  )
}

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  localStorage.clear()
  forgetSavedViews()
})

afterEach(() => {
  teardownShellTestEnv()
  localStorage.clear()
  forgetSavedViews()
})

test("a project viewer opens the client view: a plain verdict, the journey, numbers, and decisions they can answer", async () => {
  resetAppStore(viewerUser)
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, level: "viewer", canStart: false }))
  const post = vi.spyOn(api, "post").mockResolvedValue({ notice: "Approved." })
  renderProject()

  expect(await screen.findByText("Needs you", {}, { timeout: 4000 })).toBeTruthy()
  expect(screen.getByText("Confirm release notes.")).toBeTruthy()
  expect(screen.getByRole("list", { name: "Stages from first conversation to going live" })).toBeTruthy()
  expect(screen.getByText("Planned work finished")).toBeTruthy()
  expect(screen.getByText("Next milestone")).toBeTruthy()
  expect(screen.getByText("Delivery over time")).toBeTruthy()
  expect(screen.queryByText("Harness and model health")).toBeNull()
  expect(screen.getByRole("button", { name: "Client view" }).getAttribute("aria-pressed")).toBe("true")

  fireEvent.click(screen.getByRole("button", { name: "Approve" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r-20261125-100000-aa01/approve", { lane: "L1" }), { timeout: 4000 })
})

test("an operator opens the factory view with harness health, cost, queue, failures and sloppiness alerts", async () => {
  resetAppStore(operatorUser)
  vi.spyOn(api, "get").mockImplementation(serve(healthyProjectPage))
  renderProject()

  expect(await screen.findByText("Harness and model health")).toBeTruthy()
  expect(await screen.findByText(/over their limit: Low contrast text|is over its limit: Low contrast text/)).toBeTruthy()
  expect(screen.getByRole("link", { name: "Open the sloppiness monitor" }).getAttribute("href")).toBe("/p/bakery-blog/analytics#sloppiness")
  expect(screen.getByText("Queue")).toBeTruthy()
  expect(screen.getByText("Failures")).toBeTruthy()
  expect(screen.queryByText("Plan drift")).toBeNull()
  expect(screen.getByRole("button", { name: "Factory view" }).getAttribute("aria-pressed")).toBe("true")
})

test("a project editor who is not an operator gets the lead layout: lanes, plan drift, decisions and the board", async () => {
  resetAppStore(viewerUser)
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, level: "editor" }))
  renderProject()

  expect(await screen.findByText("Plan drift")).toBeTruthy()
  expect(screen.getByText("Blockers")).toBeTruthy()
  expect(await screen.findByText("Implement")).toBeTruthy()
  expect(screen.queryByText("Harness and model health")).toBeNull()
  expect(screen.queryByText("Checks on the staged work")).toBeNull()
})

test("flipping the switch changes the layout and the choice survives a reload for that user", async () => {
  resetAppStore(viewerUser)
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, level: "viewer", canStart: false }))
  renderProject()

  expect(await screen.findByText("Where the work is")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Factory view" }))
  expect(await screen.findByText("Checks on the staged work")).toBeTruthy()
  expect(screen.getByText("Bugs found and missed")).toBeTruthy()
  expect(screen.queryByText("Where the work is")).toBeNull()
  expect(localStorage.getItem("t12-audience:viewer@example.com")).toBe("factory")

  cleanup()
  renderProject()
  expect(await screen.findByText("Checks on the staged work")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: "Client view" }))
  expect(await screen.findByText("Where the work is")).toBeTruthy()
  expect(localStorage.getItem("t12-audience:viewer@example.com")).toBe("client")
})

test("each user keeps their own choice", async () => {
  localStorage.setItem("t12-audience:lan@example.com", "client")
  resetAppStore(operatorUser)
  vi.spyOn(api, "get").mockImplementation(serve(healthyProjectPage))
  renderProject()
  expect(await screen.findByText("Where the work is")).toBeTruthy()
  expect(screen.queryByText("Harness and model health")).toBeNull()

  cleanup()
  resetAppStore(viewerUser)
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, level: "viewer", canStart: false }))
  renderProject()
  expect(await screen.findByText("Where the work is")).toBeTruthy()
  expect(screen.getByRole("button", { name: "Client view" }).getAttribute("aria-pressed")).toBe("true")
})

test("the switch is absent on pages that do not honour it", () => {
  resetAppStore(viewerUser)
  render(<AudienceSwitch />)
  expect(screen.queryByRole("button", { name: "Client view" })).toBeNull()
})

test("the view the server saved for the user wins over a stale one in this browser", async () => {
  localStorage.setItem("t12-audience:lan@example.com", "factory")
  resetAppStore({ ...operatorUser, audienceView: "client" })
  vi.spyOn(api, "get").mockImplementation(serve(healthyProjectPage))
  renderProject()

  expect(await screen.findByText("Where the work is")).toBeTruthy()
  expect(screen.queryByText("Harness and model health")).toBeNull()
  expect(localStorage.getItem("t12-audience:lan@example.com")).toBe("client")
})

test("choosing a view is saved on the server, and a failed save keeps the choice on this device", async () => {
  resetAppStore(viewerUser)
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, level: "viewer", canStart: false }))
  const post = vi.spyOn(api, "post").mockRejectedValue(new ApiError(500, "down"))
  renderProject()

  expect(await screen.findByText("Where the work is")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Factory view" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/account/audience", { view: "factory" }))
  expect(await screen.findByText("Checks on the staged work")).toBeTruthy()
  expect(localStorage.getItem("t12-audience:viewer@example.com")).toBe("factory")
})
