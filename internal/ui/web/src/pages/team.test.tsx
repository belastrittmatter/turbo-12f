import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes, useLocation } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { AccessPage, Home, TeamPage } from "@/api/types"
import { AppShell } from "@/components/app-shell"
import { emptyHome, observerOff, operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser } from "@/lib/test-utils"
import { resetAppStore, useApp } from "@/lib/store"
import { AccessRedirect, TeamDetailPageView, TeamsRedirect } from "@/pages/team"

beforeEach(() => {
  setupShellTestEnv("2026-11-28T20:00:00Z")
  vi.useRealTimers()
  resetAppStore({ ...operatorUser, environment: "staging", stateBranch: "staging" })
})

afterEach(() => {
  cleanup()
  teardownShellTestEnv()
})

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
    { email: "lan@example.com", name: "Lan Tran", handle: "lan", role: "owner", operator: true },
    { email: "dev@example.com", role: "member", operator: false },
    { email: "new@example.com", role: "viewer", operator: false, pending: { by: "lan@example.com", created: 1700000500 } },
  ],
  projects: [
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
  availableProjects: ["legacy-docs"],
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
  knownContacts: [{ email: "alice@example.com", handle: "alice", source: "member" }],
}

const sampleAccess: AccessPage = {
  users: [
    { email: "lan@example.com", operator: true, hasPassword: true },
    { email: "dev@example.com", operator: false, hasPassword: false },
  ],
  teams: [],
  pending: [{ email: "stranger@example.com", code: "ABC123", created: 1700000600, existing: false, operator: false }],
  projects: [],
}

function mockTeamApi(page: TeamPage = sampleTeamPage) {
  return vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/t/core-platform") return Promise.resolve(page)
    if (path === "/api/access") return Promise.resolve(sampleAccess)
    return Promise.resolve(emptyHome)
  }) as typeof api.get)
}

function renderTeam(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/t/:team" element={<TeamDetailPageView />} />
        <Route path="/t/:team/people" element={<TeamDetailPageView />} />
      </Routes>
    </MemoryRouter>,
  )
}

function Where() {
  return <div data-testid="where">{useLocation().pathname}</div>
}

const homeWith = (slugs: string[]): Home => ({
  ...emptyHome,
  teams: slugs.map((slug) => ({ slug, name: slug, role: "owner", canManage: true, memberCount: 1, projectCount: 0, projects: [] })),
})

function renderRedirect(path: string, home: Home) {
  vi.spyOn(api, "get").mockResolvedValue(home as never)
  useApp.getState().setHome(home)
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/teams" element={<TeamsRedirect />} />
        <Route path="/access" element={<AccessRedirect />} />
        <Route path="*" element={<Where />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("/teams and /access redirect to the current team, or to team setup when there is none", async () => {
  renderRedirect("/teams", homeWith(["core-platform", "labs"]))
  expect((await screen.findByTestId("where")).textContent).toBe("/t/core-platform")
  cleanup()

  useApp.getState().setActiveTeam("labs")
  renderRedirect("/access", homeWith(["core-platform", "labs"]))
  expect((await screen.findByTestId("where")).textContent).toBe("/t/labs/people")
  cleanup()

  useApp.getState().setActiveTeam(null)
  renderRedirect("/teams", homeWith([]))
  expect((await screen.findByTestId("where")).textContent).toBe("/welcome/team")
})

test("Overview tab shows team info, projects and metrics, with no team directory", async () => {
  mockTeamApi()
  renderTeam("/t/core-platform")

  expect(await screen.findByText("acme/api-gateway")).toBeTruthy()
  expect(screen.getByRole("tab", { name: /Overview/ }).getAttribute("aria-selected")).toBe("true")
  expect(screen.getByRole("tab", { name: /People/ }).getAttribute("href")).toBe("/t/core-platform/people")
  expect((screen.getByLabelText("Team name") as HTMLInputElement).value).toBe("Core Platform")
  expect(screen.getByText("Software Engineer")).toBeTruthy()
  expect(screen.getByText("Most Effective")).toBeTruthy()
  expect(screen.queryByText(/All teams/i)).toBeNull()
  expect(screen.queryByRole("link", { name: /Open team/i })).toBeNull()
})

test("People tab invites by handle, removes members, revokes pending invites and shows operator tools", async () => {
  mockTeamApi()
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "Done." } as never)
  renderTeam("/t/core-platform/people")

  expect(await screen.findByText("Lan Tran")).toBeTruthy()
  expect(screen.getByRole("tab", { name: /People/ }).getAttribute("aria-selected")).toBe("true")
  expect(screen.getByText("@lan")).toBeTruthy()
  expect(screen.getByRole("list", { name: "Pending invites" }).textContent).toContain("new@example.com")
  expect(screen.getByRole("list", { name: "Team members" }).textContent).not.toContain("new@example.com")

  fireEvent.change(screen.getByPlaceholderText("teammate@example.com or @handle"), { target: { value: "@alice" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Invite" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/t/core-platform/members/invite", { email: "@alice", role: "member" })

  fireEvent.click(screen.getByRole("button", { name: "Remove dev@example.com" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Remove member" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/t/core-platform/members/remove", { email: "dev@example.com" })

  fireEvent.click(screen.getByRole("button", { name: "Revoke invite" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Revoke" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/t/core-platform/invites/revoke", { email: "new@example.com" })

  expect(await screen.findByText("stranger@example.com")).toBeTruthy()
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Approve" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/access/approve", { email: "stranger@example.com", code: "ABC123" })

  expect(screen.getByRole("button", { name: "Set password" })).toBeTruthy()
})

test("operators reset a member's password through a masked dialog that clears on cancel", async () => {
  mockTeamApi()
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderTeam("/t/core-platform/people")

  fireEvent.click(await screen.findByRole("button", { name: "Set password" }))
  const input = screen.getByLabelText("New password (8+ characters)") as HTMLInputElement
  expect(input.type).toBe("password")
  fireEvent.change(input, { target: { value: "  secret-123  " } })
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }))

  fireEvent.click(screen.getByRole("button", { name: "Set password" }))
  const reopened = screen.getByLabelText("New password (8+ characters)") as HTMLInputElement
  expect(reopened.value).toBe("")
  fireEvent.change(reopened, { target: { value: "  secret-123  " } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save password" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/access/password", { email: "dev@example.com", password: "  secret-123  " })
})

test("non-owners see the roster read-only and no invite form", async () => {
  resetAppStore({ ...viewerUser })
  mockTeamApi({ ...sampleTeamPage, canManage: false, role: "viewer" })
  renderTeam("/t/core-platform/people")

  expect(await screen.findByText("Lan Tran")).toBeTruthy()
  expect(screen.queryByPlaceholderText("teammate@example.com or @handle")).toBeNull()
  expect(screen.queryByRole("button", { name: "Remove dev@example.com" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Revoke invite" })).toBeNull()
  expect(screen.queryByText("stranger@example.com")).toBeNull()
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
