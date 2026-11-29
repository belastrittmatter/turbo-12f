import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { OverviewPage, TimelinePage } from "@/api/types"
import { AudienceSwitch } from "@/components/views/audience-switch"
import { forgetSavedViews } from "@/lib/audience"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser } from "@/lib/test-utils"
import { OverviewTab } from "@/pages/overview"

const lane = (state: string) => ({ lane: "L1", title: "Menu filter", state, reason: "", resumable: true, cells: [] })

const overview = {
  id: "r1",
  project: "",
  access: { editor: true, acceptor: true, run: true },
  detailed: false,
  title: "Add a basket",
  fullTitle: "Add a basket",
  now: "Building the basket",
  state: "Being built",
  busy: false,
  failed: "",
  steps: [],
  lanes: [lane("Waiting for your OK")],
  spend: { tokens: 1000, usd: 1, seconds: 120 },
  roles: [],
  models: [],
  extraTries: 0,
  openFindings: [],
  recent: [],
  bugbash: null,
  release: { state: "none", standing: "", reasons: [] },
  decisions: { total: 0, chosen: 0 },
  quality: { catchRate: 0.8, found: 4, escaped: 1, questions: 0 },
  outcomes: { tasksReady: 1, tasksTotal: 4, criteriaMet: 2, criteriaTotal: 6, foundDefects: 4, escapedDefects: 1, catchRate: 0.8, questions: 0, pendingOks: 1, decidedForYou: 0, extraTries: 0, advisorySlopCount: 0 },
  authorship: "",
  warnings: [],
  advisorySlop: [],
  bound: true,
  building: false,
  preview: { running: true, url: "http://127.0.0.1:8800", other: "", failed: "" },
  costSource: "priced",
} satisfies OverviewPage

const timeline: TimelinePage = {
  conversation: "r1",
  project: "",
  startMs: 1,
  endMs: null,
  running: false,
  spans: [
    { id: "s1", role: "engineer", lane: "L1", mode: "build", harness: "omp", model: "sonnet", run: "r", startMs: 1000, endMs: 2000, tokensIn: 1, tokensOut: 1, cacheRead: 0, cacheWrite: 0, costUsd: 0.5, costSource: "", toolCalls: 4, toolFailures: 2, exit: "", error: "" },
  ],
  waits: [],
  totals: { spans: 1, conversations: 1, seconds: 1, waitSeconds: 0, tokensIn: 1, tokensOut: 1, cacheRead: 0, cacheWrite: 0, costUsd: 0.5, toolCalls: 4, toolFailures: 2 },
}

function renderOverview(page: OverviewPage = overview) {
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path.startsWith("/api/c/r1/overview")) return Promise.resolve(page)
    if (path.startsWith("/api/c/r1/timeline")) return Promise.resolve(timeline)
    return Promise.reject(new ApiError(404, "not found"))
  }) as typeof api.get)
  return render(
    <MemoryRouter initialEntries={["/c/r1/overview"]}>
      <AudienceSwitch />
      <Routes>
        <Route path="/c/:id/overview" element={<OverviewTab />} />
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
  cleanup()
  teardownShellTestEnv()
  localStorage.clear()
  forgetSavedViews()
})

function renderAt(page: OverviewPage, path: string) {
  vi.spyOn(api, "get").mockImplementation(((p: string) => {
    if (p.startsWith("/api/c/r1/overview")) return Promise.resolve(page)
    if (p.startsWith("/api/c/r1/timeline")) return Promise.resolve(timeline)
    return Promise.reject(new ApiError(404, "not found"))
  }) as typeof api.get)
  return render(
    <MemoryRouter initialEntries={[path]}>
      <AudienceSwitch />
      <Routes>
        <Route path="/c/:id/overview" element={<OverviewTab />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("the track comes first, then the one part that waits for you with its buttons", async () => {
  resetAppStore(viewerUser)
  const post = vi.spyOn(api, "post").mockResolvedValue({ notice: "Approved." })
  renderOverview()

  const track = await screen.findByRole("list", { name: "Progress" })
  expect(track.textContent).toContain("Run")
  expect(screen.getByText("Waiting for you")).toBeTruthy()
  const needs = screen.getByRole("region", { name: "Needs you" })
  expect(needs.compareDocumentPosition(track) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy()
  expect(screen.queryByText("Harness and model health")).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Approve" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/approve", { lane: "L1" }), { timeout: 4000 })
})

test("when nothing waits for a person the page says so and what comes next", async () => {
  resetAppStore(viewerUser)
  renderOverview({ ...overview, lanes: [lane("Being built")] })

  expect(await screen.findByText("Nothing needed from you")).toBeTruthy()
  expect(screen.getByText(/Next: every part is tested/)).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Approve" })).toBeNull()
})

test("a stuck part is named with its reason and a Try again button", async () => {
  resetAppStore(viewerUser)
  const post = vi.spyOn(api, "post").mockResolvedValue({ notice: "ok" })
  renderOverview({ ...overview, lanes: [{ ...lane("Stuck: needs you"), reason: "tests keep failing" }] })

  expect(await screen.findByText("tests keep failing")).toBeTruthy()
  expect(screen.getByText(/Stuck · 1 part/)).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: /Try again/ }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/build", { text: "" }), { timeout: 4000 })
})

test("a released conversation ends the track with the flag and nothing left to do", async () => {
  resetAppStore(viewerUser)
  renderOverview({ ...overview, lanes: [lane("Live")], release: { state: "delivered", standing: "", reasons: [] } })

  expect(await screen.findByText("Released. Nothing is left to do.")).toBeTruthy()
  expect(screen.getAllByLabelText("Released").length).toBeGreaterThan(0)
})

test("the simple view leaves the health, models and per-step grid to the detailed view", async () => {
  resetAppStore(operatorUser)
  renderOverview({ ...overview, lanes: [lane("Being built")] })
  expect(await screen.findByRole("list", { name: "Progress" })).toBeTruthy()
  expect(screen.queryByText("Harness and model health")).toBeNull()
  expect(screen.queryByText("Parts by step")).toBeNull()
  cleanup()

  renderAt({ ...overview, lanes: [lane("Being built")] }, "/c/r1/overview?view=detailed")
  expect(await screen.findByText("Harness and model health")).toBeTruthy()
  expect(await screen.findByText("2 of 4 tool calls failed.")).toBeTruthy()
  expect(screen.getByText("Parts by step")).toBeTruthy()
})

test("flipping to the client view drops the factory panels", async () => {
  resetAppStore(operatorUser)
  renderAt({ ...overview, lanes: [lane("Being built")] }, "/c/r1/overview?view=detailed")

  expect(await screen.findByText("Harness and model health")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Client view" }))
  await vi.waitFor(() => expect(screen.queryByText("Harness and model health")).toBeNull())
  expect(localStorage.getItem("t12-audience:lan@example.com")).toBe("client")
})

test("a conversation whose tools never reported cost says so instead of showing $0.00 and has no forecast", async () => {
  resetAppStore(viewerUser)
  renderOverview({ ...overview, costSource: "unreported", spend: { tokens: 3_000_000, usd: 0, seconds: 120 } })

  expect(await screen.findByText("Not reported")).toBeTruthy()
  expect(screen.getByText(/do not report what it cost/)).toBeTruthy()
  expect(screen.queryByText("$0.00")).toBeNull()
  expect(screen.queryByText(/of about/)).toBeNull()
})

test("the priced total from the recorded spans is the figure shown", async () => {
  resetAppStore(viewerUser)
  renderOverview({ ...overview, costSource: "priced", spend: { tokens: 3_000_000, usd: 28.65, seconds: 120 } })

  expect(await screen.findByText(/\$28\.65/)).toBeTruthy()
  expect(screen.queryByText("Not reported")).toBeNull()
})
