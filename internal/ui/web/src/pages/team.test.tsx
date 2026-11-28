import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { TeamPage, TeamsPage } from "@/api/types"
import { AppShell } from "@/components/app-shell"
import { emptyHome, observerOff, operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
import { resetAppStore } from "@/lib/store"
import { TeamDetailPageView, TeamsPageView } from "@/pages/team"

beforeEach(() => {
  setupShellTestEnv("2026-11-28T20:00:00Z")
  vi.useRealTimers()
  resetAppStore({ ...operatorUser, environment: "staging", stateBranch: "staging" })
})

afterEach(() => {
  cleanup()
  teardownShellTestEnv()
})

const sampleTeams: TeamsPage = {
  canCreate: true,
  teams: [
    {
      slug: "core-platform",
      name: "Core Platform",
      description: "Internal platform repos",
      role: "operator",
      canManage: true,
      memberCount: 2,
      productCount: 1,
      products: ["api-gateway"],
    },
  ],
  unassignedProducts: ["legacy-docs"],
}

const sampleTeamPage: TeamPage = {
  slug: "core-platform",
  name: "Core Platform",
  description: "Internal platform repos",
  created: 1700000000,
  createdBy: "op@example.com",
  role: "operator",
  canManage: true,
  mail: false,
  members: [
    { email: "op@example.com", role: "owner", operator: true },
    { email: "dev@example.com", role: "member", operator: false },
  ],
  products: [
    {
      name: "api-gateway",
      repository: "acme/api-gateway",
      healthy: true,
      requests: 3,
      active: 1,
      released: 2,
      criteriaMet: 5,
      criteriaTotal: 6,
      spend: { tokens: 4000, usd: 0.45, seconds: 60 },
    },
  ],
  availableProducts: ["legacy-docs"],
  teamRoles: [
    {
      role: "engineer",
      title: "Software Engineer",
      responsibility: "Implements code changes and unit tests on feature lanes",
      runs: 2,
      passed: 2,
      failed: 0,
      blocked: 0,
      findings: 0,
      tokens: 2000,
      usd: 0.25,
      seconds: 30,
      passRate: 1,
      effectiveness: 100,
      contributionShare: 1,
    },
  ],
  contributors: [
    {
      actor: "op@example.com",
      requestsOpened: 2,
      plansConfirmed: 2,
      tasksDelivered: 3,
      criteriaShipped: 5,
      released: 2,
      decisionsAnswered: 1,
      actions: 6,
      tokens: 4000,
      usd: 0.45,
      shipRate: 1,
      score: 100,
      tags: ["Most Effective", "Most Active"],
    },
  ],
  spend: { tokens: 4000, usd: 0.45, seconds: 60 },
  totalRequests: 3,
  released: 2,
  criteriaMet: 5,
  criteriaTotal: 6,
  knownContacts: [{ email: "alice@example.com", source: "member" }],
}

test("renders Teams directory and creates a new Vercel-style team", async () => {
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/teams") return Promise.resolve(sampleTeams)
    return Promise.resolve(emptyHome)
  }) as typeof api.get)
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({
    ok: true,
    notice: "Created team Growth.",
    team: { slug: "growth", name: "Growth", role: "owner", canManage: true, memberCount: 1, productCount: 0, products: [] },
  } as never)

  render(
    <MemoryRouter initialEntries={["/teams"]}>
      <Routes>
        <Route path="/teams" element={<TeamsPageView />} />
        <Route path="/t/:team" element={<div data-testid="team-route">Team Route</div>} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByText("Core Platform")).toBeTruthy()
  expect(screen.getByText("legacy-docs")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /Create team/i }))
  fireEvent.change(screen.getByLabelText("Team name"), { target: { value: "Growth" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Create team" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/teams", { name: "Growth", slug: "", description: "" })
})

test("renders Team detail with products, member invitation, and performance leaderboard", async () => {
  vi.spyOn(api, "get").mockResolvedValue(sampleTeamPage as never)
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "Added alice@example.com" } as never)

  render(
    <MemoryRouter initialEntries={["/t/core-platform"]}>
      <Routes>
        <Route path="/t/:team" element={<TeamDetailPageView />} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByText("acme/api-gateway")).toBeTruthy()
  expect(screen.getByText("dev@example.com")).toBeTruthy()
  expect(screen.getByText("Software Engineer")).toBeTruthy()
  expect(screen.getByText("Most Effective")).toBeTruthy()

  const emailInput = screen.getByPlaceholderText("teammate@example.com")
  fireEvent.change(emailInput, { target: { value: "alice@example.com" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /Add member/i }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/t/core-platform/members/invite", {
    email: "alice@example.com",
    role: "member",
  })
})

test("renders STAGING SANDBOX banner inside AppShell when environment is staging", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL) => {
      const u = String(input)
      if (u.endsWith("/api/observer")) return Promise.resolve(new Response(JSON.stringify(observerOff), { status: 200 }))
      if (u.endsWith("/api/approvals")) return Promise.resolve(new Response(JSON.stringify({ pending: [], recent: [] }), { status: 200 }))
      return Promise.resolve(new Response(JSON.stringify(emptyHome), { status: 200 }))
    }),
  )

  render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route element={<AppShell user={{ ...operatorUser, environment: "staging", stateBranch: "staging" }} />}>
          <Route index element={<div>Workspace Home</div>} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByText("Staging sandbox")).toBeTruthy()
  expect(screen.getByText(/production projects are isolated/i)).toBeTruthy()
})
