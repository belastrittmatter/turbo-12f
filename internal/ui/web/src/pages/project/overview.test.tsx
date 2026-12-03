import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { ProjectAccessPage, ProjectMetricsPage, ProjectPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser } from "@/lib/test-utils"
import { healthyProjectPage } from "@/pages/project/test-fixtures"
import { ProjectOverviewPage } from "@/pages/project/overview"

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

const metricsPage: ProjectMetricsPage = {
  project: "bakery-blog",
  range: "30d",
  fromMs: 1700000000000,
  toMs: 1702600000000,
  totals: { spans: 4, conversations: 2, seconds: 120, waitSeconds: 30, tokensIn: 1000, tokensOut: 500, cacheRead: 0, cacheWrite: 0, costUsd: 0.67, toolCalls: 20, toolFailures: 1 },
  byRole: [{ key: "engineer", spans: 3, seconds: 90, tokens: 1200, costUsd: 0.5, toolCalls: 15, toolFailures: 1 }],
  byHarness: [{ key: "omp", spans: 4, seconds: 120, tokens: 1500, costUsd: 0.67, toolCalls: 20, toolFailures: 1 }],
  byModel: [{ key: "claude-sonnet-5-5", spans: 4, seconds: 120, tokens: 1500, costUsd: 0.67, toolCalls: 20, toolFailures: 1 }],
  byMode: [],
  phases: [{ phase: "build", seconds: 90, spans: 3 }],
  sloppiness: [],
}

function serve(page: ProjectPage) {
  return ((path: string) => {
    if (path.startsWith("/api/p/bakery-blog/metrics")) return Promise.resolve(metricsPage)
    return Promise.resolve(page)
  }) as typeof api.get
}

function renderProjectPage(view: "simple" | "detailed" = "simple", slug = "bakery-blog") {
  return render(
    <MemoryRouter initialEntries={[`/p/${slug}${view === "detailed" ? "?view=detailed" : ""}`]}>
      <Routes>
        <Route path="/p/:project" element={<ProjectOverviewPage />} />
        <Route path="/c/:id" element={<div data-testid="conv-route">Conversation</div>} />
      </Routes>
    </MemoryRouter>,
  )
}

const openWork: ProjectPage["requests"][number] = {
  id: "r-20261125-110000-bb02",
  title: "Order confirmation email",
  now: "Building the email template.",
  state: "building",
  building: true,
  busy: true,
  needsYou: false,
  started: 1700000100,
  updated: 1700000900,
  lanes: 4,
  lanesDone: 1,
  criteriaMet: 0,
  criteriaTotal: 2,
  advisorySlop: 0,
  tokens: 100,
  usd: 0.1,
  seconds: 10,
}

test("the pit wall puts what needs you first, with its action, then work in progress, the latest release and the checks", async () => {
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, requests: [openWork, ...healthyProjectPage.requests] }))
  const post = vi.spyOn(api, "post").mockImplementation((() => Promise.resolve({ ok: true })) as typeof api.post)
  renderProjectPage()

  const needs = within(await screen.findByRole("region", { name: /Needs you/ }))
  expect(needs.getByText("Confirm release notes")).toBeTruthy()
  expect(needs.getByText("npm run build")).toBeTruthy()
  await act(async () => {
    fireEvent.click(needs.getAllByRole("button", { name: "Approve" })[0]!)
  })
  expect(post).toHaveBeenCalledWith("/api/c/r-20261125-100000-aa01/approve", { lane: "L1" })

  const progress = within(screen.getByRole("region", { name: /In progress/ }))
  expect(progress.getByRole("link", { name: "Order confirmation email" }).getAttribute("href")).toBe("/c/r-20261125-110000-bb02")
  expect(progress.queryByRole("link", { name: "Menu filter" })).toBeNull()

  expect(screen.getByRole("link", { name: "Initial release v1" })).toBeTruthy()
  expect(screen.getByText("Passes")).toBeTruthy()
  expect(screen.getByRole("link", { name: "Open Checks" }).getAttribute("href")).toBe("/p/bakery-blog/ci")
  expect(screen.getByRole("button", { name: "Open the test site" })).toBeTruthy()
  expect(screen.queryByRole("table")).toBeNull()
  expect(screen.queryByText("acme/bakery-blog")).toBeNull()
})

test("a conversation waiting for sign-off links to its sign-off page and never signs off from the overview", async () => {
  const signoff = { request: "r-20261125-110000-bb02", title: "Order confirmation email", what: "It is on the test site: try it, then sign off", kind: "signoff" as const, lane: "" }
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, inbox: [signoff], approvals: [], requests: [openWork] }))
  const post = vi.spyOn(api, "post")
  renderProjectPage()

  const needs = within(await screen.findByRole("region", { name: /Needs you/ }))
  expect(needs.getByRole("button", { name: "Review" }).getAttribute("href")).toBe("/c/r-20261125-110000-bb02/signoff")
  expect(needs.queryByRole("button", { name: "Sign off" })).toBeNull()
  expect(needs.queryByText(/try it, then sign off/)).toBeNull()
  expect(post).not.toHaveBeenCalled()
})

test("Detailed health shows the measures for the chosen window as tabs", async () => {
  const get = vi.spyOn(api, "get").mockImplementation(serve(healthyProjectPage))
  renderProjectPage("detailed")

  const health = within(await screen.findByRole("region", { name: "Health" }))
  expect(await health.findByText("$0.67")).toBeTruthy()
  expect(health.getByText("5%")).toBeTruthy()
  expect(health.getByRole("tab", { name: "Last 30 days" }).getAttribute("aria-selected")).toBe("true")
  await act(async () => {
    fireEvent.click(health.getByRole("tab", { name: "Last 7 days" }))
  })
  expect(get.mock.calls.some(([path]) => String(path).endsWith("metrics?range=7d"))).toBe(true)
})

test("a conversation that stopped on its own is listed under needs you with the way to it", async () => {
  const stopped = { ...openWork, state: "blocked", building: false, now: "Order confirmation email is stuck and needs you." }
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, inbox: [], approvals: [], requests: [stopped] }))
  renderProjectPage()

  const needs = within(await screen.findByRole("region", { name: /Needs you/ }))
  expect(needs.getByText("Order confirmation email is stuck and needs you.")).toBeTruthy()
  expect(needs.getByRole("button", { name: "See what stopped" }).getAttribute("href")).toBe("/c/r-20261125-110000-bb02")
})

test("nothing waiting for you says so plainly", async () => {
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, inbox: [], approvals: [], requests: [openWork] }))
  renderProjectPage()

  expect(await screen.findByText(/Nothing is waiting for you/)).toBeTruthy()
})

test("Detailed adds the repository, the conversation table with its filters, and milestones", async () => {
  vi.spyOn(api, "get").mockImplementation(serve(healthyProjectPage))
  renderProjectPage("detailed")

  expect(await screen.findByText("acme/bakery-blog")).toBeTruthy()
  expect(screen.getByText("Healthy")).toBeTruthy()
  expect(screen.getByText("React + Vite")).toBeTruthy()
  expect(screen.getByText("Sprint 1")).toBeTruthy()
  expect(screen.getByText(/2 snapshots/)).toBeTruthy()
  const table = within(screen.getByRole("table"))
  expect(table.getByRole("link", { name: "Menu filter" })).toBeTruthy()
  expect(table.getByRole("link", { name: "Initial setup" })).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /^Done/ }))
  expect(table.queryByRole("link", { name: "Menu filter" })).toBeNull()
  expect(table.getByRole("link", { name: "Initial setup" })).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /^All\s*\d/ }))
  fireEvent.change(screen.getByLabelText("Search project conversations"), { target: { value: "Menu" } })
  expect(table.getByRole("link", { name: "Menu filter" })).toBeTruthy()
  expect(table.queryByRole("link", { name: "Initial setup" })).toBeNull()
})

test("renders zero-conversation empty state and starts an inline conversation on the project", async () => {
  const zeroPage: ProjectPage = {
    ...healthyProjectPage,
    active: { conversations: 0, building: 0, needsYou: 0, approvals: 0 },
    inbox: [],
    approvals: [],
    preview: { running: false, url: "", other: "", failed: "" },
    release: { state: "idle", green: false, canSignOff: false, canHold: false, canRelease: false, reasons: [], requests: [], checks: [], delivered: [] },
    requests: [],
  }
  vi.spyOn(api, "get").mockImplementation(serve(zeroPage))
  const postSpy = vi.spyOn(api, "post").mockImplementation((() => Promise.resolve({ id: "r-20261126-100000-new1" })) as typeof api.post)

  renderProjectPage()

  expect(await screen.findByText("No conversations yet")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Start first conversation" }))
  fireEvent.change(screen.getByLabelText("What do you want to change on bakery-blog?"), {
    target: { value: "Add sourdough pre-orders" },
  })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start conversation" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/conversations", {
    project: "bakery-blog",
    text: "Add sourdough pre-orders",
  })
  expect(await screen.findByTestId("conv-route")).toBeTruthy()
})

test("shows repository unavailable alert while preserving historical conversations and hides composer for viewer", async () => {
  resetAppStore(viewerUser)
  const brokenPage: ProjectPage = {
    ...healthyProjectPage,
    role: "pm",
    canStart: false,
    canManageAccess: false,
    memberCount: 2,
    repository: {
      slug: "acme/bakery-blog",
      defaultBranch: "main",
      stagingBranch: "staging",
      healthy: false,
      diagnostic: "Local repository directory is missing or could not be reached.",
    },
    release: {
      state: "unavailable",
      green: false,
      canSignOff: false,
      canHold: false,
      canRelease: false,
      reasons: ["Local repository directory is missing or could not be reached."],
      requests: [],
      checks: [],
      delivered: [],
    },
  }
  vi.spyOn(api, "get").mockImplementation(serve(brokenPage))

  renderProjectPage()

  expect(await screen.findByText("Repository unavailable")).toBeTruthy()
  expect(screen.getAllByRole("link", { name: "Menu filter" }).length).toBeGreaterThan(0)
  expect(screen.getByRole("button", { name: "Access" })).toBeTruthy()
  expect(screen.queryByRole("button", { name: "New conversation" })).toBeNull()
})

test("opens Share dialog from the project header", async () => {
  const accessPage: ProjectAccessPage = {
    project: "bakery-blog",
    canManage: true,
    mail: false,
    members: [
      { email: "alice@example.com", level: "developer" },
      { email: "bob@example.com", level: "pm" },
    ],
  }
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog") return Promise.resolve(healthyProjectPage)
    if (path === "/api/p/bakery-blog/access") return Promise.resolve(accessPage)
    return Promise.reject(new Error(`unexpected GET ${path}`))
  }) as typeof api.get)

  renderProjectPage()

  fireEvent.click(await screen.findByRole("button", { name: "Share (2)" }))
  expect(await screen.findByText("alice@example.com")).toBeTruthy()
  expect(screen.getByText("bob@example.com")).toBeTruthy()
})

test("Detailed says whether the observer is watching this project", async () => {
  const unscopedPage: ProjectPage = {
    ...healthyProjectPage,
    observer: { on: false, watching: false, watchingProject: false, conversations: [], status: "off", current: null, recent: [] },
  }
  vi.spyOn(api, "get").mockImplementation(serve(unscopedPage))
  renderProjectPage("detailed")
  expect(await screen.findByText("Not observing")).toBeTruthy()
  cleanup()

  const convScopedPage: ProjectPage = {
    ...healthyProjectPage,
    observer: { on: true, watching: true, watchingProject: false, conversations: ["r-20261125-100000-aa01"], status: "watching", current: null, recent: [] },
  }
  vi.spyOn(api, "get").mockImplementation(serve(convScopedPage))
  renderProjectPage("detailed")
  expect(await screen.findByText("1 conversation")).toBeTruthy()
})

test("a client sees no Access button and no link to the factory-only checks page", async () => {
  resetAppStore(viewerUser)
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, role: "client", canStart: false, canManageAccess: false }))
  renderProjectPage("detailed")

  await screen.findByRole("region", { name: /Needs you/ })
  expect(screen.queryByRole("button", { name: "Access" })).toBeNull()
  expect(screen.queryByRole("link", { name: "Open Checks" })).toBeNull()
  expect(screen.getByRole("link", { name: "Open Release" }).getAttribute("href")).toBe("/p/bakery-blog/deployments")
  expect(screen.queryByText("Health")).toBeNull()
})

const sampleProposal = {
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
}

test("surfaces project-scoped Rule suggestions on Project Overview when a proposal is waiting", async () => {
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, proposals: [sampleProposal] }))
  renderProjectPage("simple")

  const rules = await screen.findByRole("region", { name: "Rule suggestions" })
  expect(within(rules).getByText("1 waiting")).toBeTruthy()
  expect(within(rules).getByText(/Promote DS-A3-swallowed-error/)).toBeTruthy()
  expect(within(rules).getByText(/t12 rules approve --proposal guardrail-recurring-ds-a3-swallowed-error\.json/)).toBeTruthy()
})

test("surfaces partial proposalErrors as a non-blocking alert without failing Project Overview", async () => {
  vi.spyOn(api, "get").mockImplementation(
    serve({
      ...healthyProjectPage,
      proposals: [],
      proposalErrors: ["parse guardrail-broken.json: unexpected EOF"],
    }),
  )
  renderProjectPage("simple")

  expect(await screen.findByText("Rule suggestions could not be fully loaded or saved")).toBeTruthy()
  expect(screen.getByText("parse guardrail-broken.json: unexpected EOF")).toBeTruthy()
  expect(screen.getByRole("region", { name: /Needs you/ })).toBeTruthy()
})

test("hides Rule suggestions in Simple view when none are waiting, shows it in Detailed, and always hides it for client role", async () => {
  vi.spyOn(api, "get").mockImplementation(serve({ ...healthyProjectPage, proposals: [] }))
  const first = renderProjectPage("simple")
  await screen.findByRole("region", { name: /Needs you/ })
  expect(screen.queryByRole("region", { name: "Rule suggestions" })).toBeNull()
  first.unmount()

  const second = renderProjectPage("detailed")
  const emptyRules = await screen.findByRole("region", { name: "Rule suggestions" })
  expect(within(emptyRules).getByText("Nothing to change")).toBeTruthy()
  second.unmount()

  resetAppStore(viewerUser)
  vi.spyOn(api, "get").mockImplementation(
    serve({
      ...healthyProjectPage,
      role: "client",
      canStart: false,
      canManageAccess: false,
      proposals: [sampleProposal],
      proposalErrors: ["parse guardrail-broken.json: unexpected EOF"],
    }),
  )
  renderProjectPage("detailed")
  await screen.findByRole("region", { name: /Needs you/ })
  expect(screen.queryByRole("region", { name: "Rule suggestions" })).toBeNull()
  expect(screen.queryByText("Rule suggestions could not be fully loaded or saved")).toBeNull()
})
