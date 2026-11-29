import { act, cleanup, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { ScorecardPage } from "@/api/types"
import { useApp } from "@/lib/store"
import { ScorecardPageView } from "@/pages/scorecard"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  useApp.setState({ session: null })
})

test("ScorecardPageView surfaces rule suggestions and handles warnings and zero baselines cleanly", async () => {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  const scorecardData: ScorecardPage = {
    days: 30,
    detailed: false,
    from: 1700000000,
    to: 1702592000,
    requests: 3,
    released: 2,
    merged: 3,
    questions: 1,
    criteriaMet: 5,
    criteriaTotal: 6,
    foundDefects: 3,
    escapedDefects: 1,
    catchRate: 0.75,
    advisorySlop: 0,
    tokens: 50000,
    usd: 0.25,
    seconds: 120,
    roles: [],
    teamRoles: [],
    contributors: [],
    escalated: [],
    outcomes: [],
    proposals: [
      {
        kind: "guardrail-slop",
        window: "2026-11-26",
        count: 3,
        bad: 4,
        ratio: 1,
        propose: "Promote DS-A3-swallowed-error across 3 runs",
        status: "proposed",
        name: "guardrail-recurring-ds-a3-swallowed-error.json",
        rule: "DS-A3-swallowed-error",
        manifesto: ["#21", "#6"],
      },
      {
        kind: "guardrail-escaped-defect",
        window: "2026-11-26",
        count: 2,
        bad: 2,
        ratio: 1,
        propose: 'Add a pre-merge guardrail for escaped defect class "missing-validation" (2 bug(s))',
        status: "proposed",
        name: "guardrail-escaped-missing-validation.json",
        rule: "escaped:missing-validation",
        manifesto: ["#21", "#6"],
        preview: true,
      },
    ],
    proposalErrors: ["parse guardrail-broken.json: unexpected EOF"],
    byDay: [],
  }
  vi.spyOn(api, "get").mockImplementation((path: string) => (path.startsWith("/api/metrics/sloppiness") ? Promise.reject(new ApiError(404, "not found")) : Promise.resolve(scorecardData as never)))
  render(
    <MemoryRouter initialEntries={["/scorecard"]}>
      <ScorecardPageView />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect(await screen.findByText("Rule suggestions could not be fully loaded or saved")).toBeTruthy()
  expect(screen.getByText(/Promote DS-A3-swallowed-error/)).toBeTruthy()
  expect(screen.getByText(/t12 rules approve --proposal guardrail-recurring-ds-a3-swallowed-error.json/)).toBeTruthy()
  expect(screen.queryByText(/t12 rules approve --proposal guardrail-escaped-missing-validation\.json/)).toBeNull()
  expect(screen.getByText(/Preview only:/)).toBeTruthy()
})
