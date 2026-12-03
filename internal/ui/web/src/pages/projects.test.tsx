import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { Home } from "@/api/types"
import { useApp } from "@/lib/store"
import { emptyHome, operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser, type SignedIn } from "@/lib/test-utils"
import { ProjectsPageView } from "@/pages/projects"

beforeEach(() => {
  setupShellTestEnv("2026-11-26T10:00:00Z")
})

afterEach(() => {
  cleanup()
  teardownShellTestEnv()
})

const row = { project: "shop", now: "Being built", state: "building", tasksDone: 0, tasksTotal: 0, updated: 1, fullTitle: "" }

const home: Home = {
  ...emptyHome,
  projects: ["shop", "bakery-blog", "quiet"],
  seen: ["shop", "bakery-blog", "quiet"],
  requests: [
    { ...row, id: "c-1", title: "Fix checkout tax", fullTitle: "Fix checkout tax", tasksDone: 2, tasksTotal: 5, updated: 300, running: true },
    { ...row, id: "c-2", title: "Add sourdough menu", fullTitle: "Add sourdough menu", project: "bakery-blog", now: "Waits for your OK", state: "confirmed", updated: 200 },
    { ...row, id: "c-3", title: "Gift cards", fullTitle: "Gift cards", now: "Done", state: "done:released", updated: 100 },
    { ...row, id: "c-4", title: "Orders planner", fullTitle: "Orders planner", project: "", draftProject: "bakery-orders", now: "Asking", state: "draft", updated: 50 },
  ],
  inbox: [{ request: "c-2", title: "Add sourdough menu", what: "Waiting for your OK", kind: "signoff", lane: "L1" }],
  projectStats: [
    { name: "shop", requests: 2, active: 1, role: "admin", healthy: true },
    { name: "bakery-blog", requests: 1, active: 1, role: "admin", healthy: false, diagnostic: "The repository moved." },
    { name: "quiet", requests: 0, active: 0, role: "admin", healthy: true },
  ],
}

function mount(h: Home, user: SignedIn = operatorUser) {
  useApp.setState({ session: user, home: h, homeAt: Date.now(), seen: h.seen, seenSeq: 1 })
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/home") return h as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
  return render(
    <MemoryRouter initialEntries={["/projects"]}>
      <Routes>
        <Route path="/projects" element={<ProjectsPageView />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("lists what needs you, what is in progress and what is finished, across projects", () => {
  mount(home)
  expect(screen.getByRole("heading", { level: 1, name: "All projects" })).toBeTruthy()
  const needs = screen.getByRole("region", { name: /Needs you/ })
  expect(within(needs).getByRole("link", { name: "Add sourdough menu" })).toBeTruthy()
  const running = screen.getByRole("region", { name: /In progress/ })
  expect(within(running).getByText("Fix checkout tax")).toBeTruthy()
  const finished = screen.getByRole("region", { name: /Finished/ })
  expect(within(finished).getByText("Gift cards")).toBeTruthy()
})

test("shows each project's status in words and links to it, without usage numbers", () => {
  mount(home)
  const status = screen.getByRole("region", { name: /^Projects/ })
  const blog = within(status).getByRole("link", { name: /bakery-blog/ })
  expect(blog.getAttribute("href")).toBe("/p/bakery-blog")
  expect(blog.textContent).toContain("1 needs you")
  expect(blog.textContent).toContain("The repository moved.")
  const shop = within(status).getByRole("link", { name: /shop/ })
  expect(shop.textContent).toContain("1 in progress")
  expect(shop.textContent).toContain("1 finished")
  expect(within(status).getByRole("link", { name: /quiet/ }).textContent).toContain("No conversations yet")
  const labels = within(status).getAllByRole("link").map((a) => a.getAttribute("href"))
  expect(labels.indexOf("/p/bakery-blog")).toBeLessThan(labels.indexOf("/p/quiet"))
  expect(screen.queryByText(/tokens|cost|\$/i)).toBeNull()
})

test("a draft project is listed as not created yet and opens its conversation", () => {
  mount(home)
  const status = screen.getByRole("region", { name: /^Projects/ })
  const draft = within(status).getByRole("link", { name: /bakery-orders/ })
  expect(draft.getAttribute("href")).toBe("/c/c-4")
  expect(within(draft).getByText("Draft")).toBeTruthy()
})

test("an Operator can restore an archived project", async () => {
  const archived: Home = { ...home, archivedProjects: [{ name: "legacy-site", repository: "acme/legacy-site", archivedAt: "2026-11-26T08:00:00Z", requests: 1 }] }
  mount(archived)
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, archived: false, notice: "Restored." } as never)

  fireEvent.click(screen.getByRole("button", { name: /Archived/ }))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Restore legacy-site" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/legacy-site/archive", { archived: "0" })
})

test("with no project anyone, an Operator or a member, is offered to connect or create one", () => {
  const first = mount({ ...emptyHome })
  expect(screen.getByText("No projects yet")).toBeTruthy()
  expect(screen.getAllByRole("button", { name: "Connect or create project" }).length).toBeGreaterThan(0)
  first.unmount()

  mount({ ...emptyHome }, viewerUser)
  expect(screen.getByText("No projects yet")).toBeTruthy()
  expect(screen.queryByText("No project access yet")).toBeNull()
  expect(screen.getAllByRole("button", { name: "Connect or create project" }).length).toBeGreaterThan(0)
})

test("All projects separates the work queue and Projects column with a full-height @5xl/main vertical hairline divider", () => {
  mount(home)
  const status = screen.getByRole("region", { name: /^Projects/ })
  const rightColumn = status.parentElement
  expect(rightColumn?.className).toContain("@5xl/main:self-stretch")
  expect(rightColumn?.className).toContain("@5xl/main:border-l")
  expect(rightColumn?.className).toContain("@5xl/main:pl-10")
})
