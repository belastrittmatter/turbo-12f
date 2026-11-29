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

test("the person who opened a personal conversation sees the client view with one-click answers", async () => {
  resetAppStore(viewerUser)
  const post = vi.spyOn(api, "post").mockResolvedValue({ notice: "Approved." })
  renderOverview()

  expect(await screen.findByText("Where this work stands")).toBeTruthy()
  expect(screen.getByText("Needs you")).toBeTruthy()
  expect(screen.getByRole("list", { name: "Stages from first conversation to going live" })).toBeTruthy()
  expect(screen.getByText("Progress over time")).toBeTruthy()
  expect(screen.getAllByText("Open the preview").length).toBeGreaterThan(0)
  expect(screen.queryByText("Harness and model health")).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Approve" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/approve", { lane: "L1" }), { timeout: 4000 })
})

test("an operator sees the factory view of the conversation with health, cost and failures from the recorded runs", async () => {
  resetAppStore(operatorUser)
  renderOverview({ ...overview, lanes: [lane("Being built")] })

  expect(await screen.findByText("Harness and model health")).toBeTruthy()
  expect(screen.queryByText("Cost burn")).toBeNull()
  expect(screen.queryByRole("heading", { name: /Waiting on people/ })).toBeNull()
  expect(await screen.findByText("2 of 4 tool calls failed.")).toBeTruthy()
  expect(screen.queryByText("Where this work stands")).toBeNull()
})

test("flipping to the client view hides the factory panels", async () => {
  resetAppStore(operatorUser)
  renderOverview({ ...overview, lanes: [lane("Being built")] })

  expect(await screen.findByText("Harness and model health")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Client view" }))
  expect(await screen.findByText("Where this work stands")).toBeTruthy()
  expect(screen.queryByText("Harness and model health")).toBeNull()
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
