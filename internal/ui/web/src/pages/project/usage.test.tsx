import { render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { ScorecardPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
import { ProjectUsagePage } from "@/pages/project/usage"

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

const usage: ScorecardPage = {
  days: 7,
  detailed: false,
  from: 1700000000,
  to: 1700600000,
  requests: 3,
  released: 2,
  merged: 2,
  questions: 0,
  criteriaMet: 4,
  criteriaTotal: 5,
  foundDefects: 2,
  escapedDefects: 0,
  catchRate: 1,
  advisorySlop: 0,
  tokens: 5000,
  usd: 3.1,
  seconds: 600,
  totalRuns: 42,
  models: [{ harness: "omp", model: "claude-sonnet-5-5", thinking: "medium", runs: 42, tokens: 5000, usd: 3.1, seconds: 600 }],
  roles: [{ role: "engineer", runs: 42, passed: 40, failed: 2, blocked: 0, findings: 1, tokens: 5000, seconds: 600 }],
  teamRoles: [],
  contributors: [],
  escalated: [],
  outcomes: [],
  proposals: [],
  proposalErrors: [],
  byDay: [
    { date: "2026-11-20", requests: 1, tokens: 1000, usd: 0.5 },
    { date: "2026-11-21", requests: 2, tokens: 4000, usd: 2.6 },
  ],
}

function renderPage(url: string) {
  return render(
    <MemoryRouter initialEntries={[url]}>
      <Routes>
        <Route path="/p/:project/usage" element={<ProjectUsagePage />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("ProjectUsagePage leads with one sentence: runs, spend and failures for the window", async () => {
  const get = vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(usage)) as typeof api.get)
  renderPage("/p/shop/usage?days=7")

  expect(await screen.findByText("42 runs")).toBeTruthy()
  expect(screen.getByText("$3.10")).toBeTruthy()
  expect(screen.getByText("2 failures")).toBeTruthy()
  expect(screen.getByText(/Busiest day: 21 Nov, 4k tokens\./)).toBeTruthy()
  expect(screen.getByText(/did all of the work\./)).toBeTruthy()
  expect(get).toHaveBeenCalledWith("/api/p/shop/usage?days=7", expect.any(AbortSignal))
  expect(screen.queryByText("Every step")).toBeNull()
})

test("ProjectUsagePage puts the tables in Detailed", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(usage)) as typeof api.get)
  renderPage("/p/shop/usage?days=7&view=detailed")

  expect(await screen.findByText("Every step")).toBeTruthy()
  expect(screen.getByRole("region", { name: "Every step, in full" })).toBeTruthy()
  expect(screen.getByText("Every model")).toBeTruthy()
})
