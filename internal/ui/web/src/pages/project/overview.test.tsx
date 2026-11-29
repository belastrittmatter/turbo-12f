import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { ProjectAccessPage, ProjectPage } from "@/api/types"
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

function renderProjectPage(slug = "bakery-blog") {
  return render(
    <MemoryRouter initialEntries={[`/p/${slug}`]}>
      <Routes>
        <Route path="/p/:project" element={<ProjectOverviewPage />} />
        <Route path="/c/:id" element={<div data-testid="conv-route">Conversation</div>} />
      </Routes>
    </MemoryRouter>,
  )
}

test("renders repo metadata, monitoring cards, scoped approvals, and conversation filters", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(healthyProjectPage)) as typeof api.get)
  renderProjectPage()

  expect(await screen.findByText("acme/bakery-blog")).toBeTruthy()
  expect(screen.getByText("Repository healthy")).toBeTruthy()
  expect(screen.getByText("React + Vite")).toBeTruthy()
  expect(screen.getByText("1 active")).toBeTruthy()
  expect(screen.getByText("Running locally")).toBeTruthy()
  expect(screen.getByText("Ready to release")).toBeTruthy()
  expect(screen.getByText("watching")).toBeTruthy()
  expect(screen.getByText("Confirm release notes")).toBeTruthy()
  expect(screen.getByText("npm run build")).toBeTruthy()
  expect(screen.getByRole("link", { name: "Menu filter" })).toBeTruthy()
  expect(screen.getByRole("link", { name: "Initial setup" })).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /^Done/ }))
  expect(screen.queryByRole("link", { name: "Menu filter" })).toBeNull()
  expect(screen.getByRole("link", { name: "Initial setup" })).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /^All/ }))
  fireEvent.change(screen.getByLabelText("Search project conversations"), { target: { value: "Menu" } })
  expect(screen.getByRole("link", { name: "Menu filter" })).toBeTruthy()
  expect(screen.queryByRole("link", { name: "Initial setup" })).toBeNull()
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
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(zeroPage)) as typeof api.get)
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
    level: "viewer",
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
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(brokenPage)) as typeof api.get)

  renderProjectPage()

  expect(await screen.findByText("Repository unavailable")).toBeTruthy()
  expect(screen.getByText("Repository issue")).toBeTruthy()
  expect(screen.getByRole("link", { name: "Menu filter" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Access" })).toBeTruthy()
  expect(screen.queryByRole("button", { name: "New conversation" })).toBeNull()
})

test("opens Share dialog from the project header", async () => {
  const accessPage: ProjectAccessPage = {
    project: "bakery-blog",
    canManage: true,
    mail: false,
    operators: ["lan@example.com"],
    members: [
      { email: "alice@example.com", level: "editor" },
      { email: "bob@example.com", level: "viewer" },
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

test("renders Not observing when Observer watches another project and shows conversation-scoped count when watching project conversations", async () => {
  const unscopedPage: ProjectPage = {
    ...healthyProjectPage,
    observer: {
      on: false,
      watching: false,
      watchingProject: false,
      conversations: [],
      status: "off",
      current: null,
      recent: [],
    },
  }
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(unscopedPage)) as typeof api.get)
  renderProjectPage()
  expect(await screen.findByText("Not observing")).toBeTruthy()
  cleanup()

  const convScopedPage: ProjectPage = {
    ...healthyProjectPage,
    observer: {
      on: true,
      watching: true,
      watchingProject: false,
      conversations: ["r-20261125-100000-aa01"],
      status: "watching",
      current: null,
      recent: [],
    },
  }
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(convScopedPage)) as typeof api.get)
  renderProjectPage()
  expect(await screen.findByText("Watching 1 conversation on this project.")).toBeTruthy()
})

test("renders recent deliveries, sprint milestones and snapshot counts", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(healthyProjectPage)) as typeof api.get)

  renderProjectPage()

  expect(await screen.findByText("Recent deliveries")).toBeTruthy()
  expect(screen.getByRole("link", { name: "Initial release v1" })).toBeTruthy()
  expect(screen.getByText("Sprint 1")).toBeTruthy()
  expect(screen.getByText(/2 snapshots/)).toBeTruthy()
})
