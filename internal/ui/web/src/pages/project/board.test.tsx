import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { BoardCard, BoardColumn, BoardIssuePage, BoardPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
import { ProjectBoardPage } from "@/pages/project/board"

beforeEach(() => {
  setupShellTestEnv("2026-11-29T12:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

const now = Math.floor(Date.now() / 1000)

const card = (id: string, column: BoardCard["column"], extra: Partial<BoardCard> = {}): BoardCard => ({
  id,
  number: Number(id.slice(1)),
  title: `Card ${id}`,
  excerpt: "",
  column,
  confidence: 0,
  assignee: "",
  labels: [],
  createdAt: now - 3 * 86400,
  updatedAt: now,
  ...extra,
})

const columns = (): BoardColumn[] => [
  {
    id: "backlog",
    name: "Backlog",
    automations: [
      { key: "listen", label: "Listens to GitHub issues", icon: "github", enabled: true, available: true },
      { key: "plan", label: "Plans new tasks", icon: "plan", enabled: false, available: true },
    ],
    cards: [
      card("c1", "backlog", { title: "Add wish list", assignee: "lan@example.com", confidence: 3, labels: ["feature"], github: { repository: "acme/bakery", number: 41, url: "https://github.com/acme/bakery/issues/41" } }),
      card("c2", "backlog", { title: "Fix footer links" }),
    ],
  },
  { id: "implement", name: "Implement", automations: [{ key: "implement", label: "Runs the Implement agent", icon: "agent", enabled: true, available: true }], cards: [card("c3", "implement", { title: "Dark mode", assignee: "agent:implement", confidence: 5 })] },
  {
    id: "verify",
    name: "Verify",
    automations: [
      { key: "address-comments", label: "Addresses pull request comments", icon: "comments", enabled: false, available: true },
      { key: "fix-checks", label: "Fixes failing status checks", icon: "checks", enabled: false, available: true },
    ],
    cards: [],
  },
  { id: "done", name: "Done", automations: [{ key: "close-on-merge", label: "Closes tasks when pull requests merge", icon: "merge", enabled: true, available: true, lastRun: now - 600, lastNote: "Closed #9: pull request #5 merged" }], cards: [] },
]

const page = (): BoardPage => ({
  project: "bakery-blog",
  repository: "acme/bakery",
  repositoryUrl: "https://github.com/acme/bakery",
  canEdit: true,
  viewer: "lan@example.com",
  total: 3,
  columns: columns(),
  assignees: [
    { id: "lan@example.com", name: "lan@example.com", kind: "person" },
    { id: "agent:implement", name: "Implement agent", kind: "agent" },
  ],
  labels: ["feature"],
  sync: { enabled: true, lastSyncedAt: now - 30 },
  confidenceFormula: "Confidence is 0 to 5 points from what the factory recorded.",
})

const issue: BoardIssuePage = {
  project: "bakery-blog",
  canEdit: true,
  card: card("c1", "backlog", { title: "Add wish list", confidence: 3, assignee: "lan@example.com", requestId: "r-20261129-000001-aa00" }),
  body: "Readers can save posts.",
  conversation: { id: "r-20261129-000001-aa00", title: "Wish list", state: "building", running: false, tasksDone: 1, tasksTotal: 2, criteriaMet: 1, criteriaTotal: 2 },
  pullRequest: { number: 5, url: "https://github.com/acme/bakery/pull/5", state: "open", merged: false, draft: false, checksPassed: 1, checksTotal: 2, checks: [{ name: "build", state: "passed" }, { name: "unit", state: "failed" }] },
  confidenceParts: [
    { name: "Spec", points: 1, max: 1, note: "confirmed and planned into 2 tasks" },
    { name: "Criteria met", points: 1, max: 2, note: "1 of 2 acceptance criteria met" },
  ],
  history: [{ at: now - 60, by: "lan@example.com", action: "created", summary: "Created the issue" }],
}

const syncResult = { ok: true, imported: 0, updated: 0, pushed: 0, conflicts: 0, moved: 0, skipped: "", notes: [], warnings: [] }

function mockApi(overrides: { board?: () => BoardPage } = {}) {
  const get = vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog/board") return Promise.resolve((overrides.board ?? page)())
    if (path === "/api/p/bakery-blog/board/issues/c1") return Promise.resolve(issue)
    return Promise.reject(new Error(`unexpected GET ${path}`))
  }) as typeof api.get)
  const post = vi.spyOn(api, "post").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog/board/sync") return Promise.resolve(syncResult)
    if (path === "/api/p/bakery-blog/board/issues") return Promise.resolve({ ok: true, issue: card("c9", "backlog", { title: "New thing", github: { repository: "acme/bakery", number: 50, url: "https://github.com/acme/bakery/issues/50" } }), notes: [], warnings: [] })
    if (path.startsWith("/api/p/bakery-blog/board/issues/")) return Promise.resolve({ ok: true, issue: card("c1", "implement"), notes: [], warnings: [] })
    if (path === "/api/p/bakery-blog/board/automations") return Promise.resolve({ ok: true, automation: { key: "plan", label: "Plans new tasks", icon: "plan", enabled: true, available: true } })
    return Promise.reject(new Error(`unexpected POST ${path}`))
  }) as typeof api.post)
  return { get, post }
}

function mount(initial = "/p/bakery-blog/board") {
  return render(
    <MemoryRouter initialEntries={[initial]}>
      <Routes>
        <Route path="/p/:project/board" element={<ProjectBoardPage />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("the board reads as a track of four lanes, and each card shows what it is, who has it and where it stands", async () => {
  mockApi()
  mount()

  expect(await screen.findByRole("heading", { name: "Board" })).toBeTruthy()
  for (const name of ["Backlog", "Implement", "Verify", "Done"]) expect(screen.getByRole("heading", { name })).toBeTruthy()
  expect(screen.getByText("Runs the Implement agent")).toBeTruthy()
  expect(screen.queryByRole("switch")).toBeNull()

  const backlog = screen.getByRole("list", { name: "Backlog cards" })
  const wish = within(backlog).getByText("Add wish list").closest("li")
  if (!wish) throw new Error("no card")
  expect(within(wish).getByRole("link", { name: "Open GitHub issue #41" }).getAttribute("href")).toBe("https://github.com/acme/bakery/issues/41")
  expect(within(wish).getByText("3 d ago")).toBeTruthy()
  expect(within(wish).getByText("Waiting to start")).toBeTruthy()
  expect(within(wish).getByRole("img", { name: "Assigned to lan@example.com" })).toBeTruthy()
  expect(within(wish).queryByRole("meter")).toBeNull()
  const dark = screen.getByText("Dark mode").closest("li")
  expect(within(dark as HTMLElement).getByRole("img", { name: "Assigned to Implement agent" })).toBeTruthy()
  expect(within(dark as HTMLElement).getByText("Being built")).toBeTruthy()
  expect(screen.getAllByText("Nothing here yet. Drag a card in.", { exact: false })).toHaveLength(2)
})

test("a card with a conversation links to it", async () => {
  mockApi({
    board: () => {
      const p = page()
      return { ...p, columns: p.columns.map((c) => (c.id === "implement" ? { ...c, cards: c.cards.map((x) => ({ ...x, requestId: "r-20261129-000001-aa00" })) } : c)) }
    },
  })
  mount()
  const dark = (await screen.findByText("Dark mode")).closest("li")
  expect(within(dark as HTMLElement).getByRole("link", { name: "Open conversation" }).getAttribute("href")).toBe("/c/r-20261129-000001-aa00")
})

test("Detailed shows every lane's automations with their switches, last runs and each card's confidence", async () => {
  mockApi()
  mount("/p/bakery-blog/board?view=detailed")
  await screen.findByRole("heading", { name: "Board" })
  for (const label of ["Listens to GitHub issues", "Plans new tasks", "Runs the Implement agent", "Addresses pull request comments", "Fixes failing status checks", "Closes tasks when pull requests merge"]) {
    expect(screen.getByText(label)).toBeTruthy()
  }
  expect(screen.getByRole("switch", { name: "Plans new tasks: off" })).toBeTruthy()
  expect(screen.getByRole("switch", { name: "Runs the Implement agent: on" })).toBeTruthy()
  expect(screen.getByText(/Closed #9: pull request #5 merged/)).toBeTruthy()
  const wish = screen.getByText("Add wish list").closest("li")
  expect(within(wish as HTMLElement).getByRole("meter").getAttribute("aria-valuenow")).toBe("3")
})

test("Mine, Unassigned and search narrow the cards", async () => {
  mockApi()
  mount()
  await screen.findByText("Add wish list")

  fireEvent.click(screen.getByRole("button", { name: /^Mine/ }))
  expect(screen.getByText("Add wish list")).toBeTruthy()
  expect(screen.queryByText("Fix footer links")).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: /^Unassigned/ }))
  expect(screen.queryByText("Add wish list")).toBeNull()
  expect(screen.getByText("Fix footer links")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: /^All/ }))
  fireEvent.change(screen.getByRole("searchbox", { name: "Search cards" }), { target: { value: "dark" } })
  expect(screen.getByText("Dark mode")).toBeTruthy()
  expect(screen.queryByText("Add wish list")).toBeNull()
})

test("a card moves with the keyboard: Space picks it up, arrows move it, Space drops it", async () => {
  const { post } = mockApi()
  mount()
  const title = await screen.findByRole("button", { name: "Add wish list" })
  title.focus()
  fireEvent.keyDown(title, { key: " " })
  expect(await screen.findByText(/Picked up Add wish list/)).toBeTruthy()
  fireEvent.keyDown(window, { key: "ArrowRight" })
  await waitFor(() => expect(within(screen.getByRole("list", { name: "Implement cards" })).getByText("Add wish list")).toBeTruthy())
  fireEvent.keyDown(window, { key: "ArrowUp" })
  fireEvent.keyDown(window, { key: " " })

  await waitFor(() =>
    expect(post).toHaveBeenCalledWith("/api/p/bakery-blog/board/issues/c1", { action: "move", column: "implement", before: "c3" }),
  )
})

test("Escape cancels a keyboard move without calling the server", async () => {
  const { post } = mockApi()
  mount()
  const title = await screen.findByRole("button", { name: "Add wish list" })
  fireEvent.keyDown(title, { key: " " })
  fireEvent.keyDown(window, { key: "ArrowRight" })
  fireEvent.keyDown(window, { key: "Escape" })
  await waitFor(() => expect(within(screen.getByRole("list", { name: "Backlog cards" })).getByText("Add wish list")).toBeTruthy())
  expect(post).not.toHaveBeenCalledWith("/api/p/bakery-blog/board/issues/c1", expect.anything())
})

test("a card moves with the pointer", async () => {
  const { post } = mockApi()
  mount()
  await screen.findByText("Add wish list")
  const wish = screen.getByText("Add wish list").closest("li") as HTMLElement
  const implement = document.querySelector('[data-board-column="implement"]') as HTMLElement
  const rect = (r: Partial<DOMRect>) => ({ left: 0, top: 0, right: 0, bottom: 0, width: 0, height: 0, x: 0, y: 0, toJSON: () => ({}), ...r }) as DOMRect
  for (const el of document.querySelectorAll<HTMLElement>("[data-board-column]")) {
    const i = ["backlog", "implement", "verify", "done"].indexOf(el.dataset.boardColumn ?? "")
    el.getBoundingClientRect = () => rect({ left: i * 300, right: i * 300 + 280, top: 0, bottom: 600 })
  }
  for (const el of implement.querySelectorAll<HTMLElement>("[data-board-card]")) el.getBoundingClientRect = () => rect({ left: 300, right: 580, top: 100, bottom: 160, height: 60 })
  wish.getBoundingClientRect = () => rect({ left: 0, right: 280, top: 100, bottom: 160, width: 280, height: 60 })

  fireEvent.pointerDown(wish, { button: 0, clientX: 20, clientY: 120, pointerType: "mouse" })
  fireEvent.pointerMove(window, { clientX: 60, clientY: 125 })
  fireEvent.pointerMove(window, { clientX: 340, clientY: 190 })
  fireEvent.pointerUp(window, { clientX: 340, clientY: 190 })

  await waitFor(() =>
    expect(post).toHaveBeenCalledWith("/api/p/bakery-blog/board/issues/c1", { action: "move", column: "implement", before: "" }),
  )
})

test("a viewer can read the board but not change it", async () => {
  mockApi({ board: () => ({ ...page(), canEdit: false }) })
  mount("/p/bakery-blog/board?view=detailed")
  await screen.findByText("Add wish list")
  expect(screen.queryByRole("button", { name: "New issue" })).toBeNull()
  expect(screen.getByRole("switch", { name: "Plans new tasks: off" }).hasAttribute("data-disabled")).toBe(true)
})

test("creating an issue posts the form and refreshes the board", async () => {
  const { post, get } = mockApi()
  mount()
  fireEvent.click(await screen.findByRole("button", { name: "New issue" }))
  expect(await screen.findByText(/created on GitHub in acme\/bakery/)).toBeTruthy()
  fireEvent.change(screen.getByLabelText("Title"), { target: { value: "New thing" } })
  fireEvent.change(screen.getByLabelText("Description"), { target: { value: "Why it matters" } })
  const labels = screen.getByLabelText("Labels", { selector: "input" })
  fireEvent.change(labels, { target: { value: "ux" } })
  fireEvent.keyDown(labels, { key: "Enter" })
  const before = get.mock.calls.length
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Create issue" }))
  })
  expect(post).toHaveBeenCalledWith("/api/p/bakery-blog/board/issues", { title: "New thing", body: "Why it matters", labels: "ux", assignee: "" })
  await waitFor(() => expect(get.mock.calls.length).toBeGreaterThan(before))
})

test("an empty title is refused before anything is sent", async () => {
  const { post } = mockApi()
  mount()
  fireEvent.click(await screen.findByRole("button", { name: "New issue" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Create issue" }))
  })
  expect(screen.getByText("Give the issue a title.")).toBeTruthy()
  expect(post).not.toHaveBeenCalledWith("/api/p/bakery-blog/board/issues", expect.anything())
})

test("turning an automation on posts it and shows the new state", async () => {
  const { post } = mockApi()
  mount("/p/bakery-blog/board?view=detailed")
  const toggle = await screen.findByRole("switch", { name: "Plans new tasks: off" })
  await act(async () => {
    fireEvent.click(toggle)
  })
  expect(post).toHaveBeenCalledWith("/api/p/bakery-blog/board/automations", { key: "plan", enabled: "1" })
  expect(await screen.findByRole("switch", { name: "Plans new tasks: on" })).toBeTruthy()
})

test("opening a card shows its conversation, pull request, checks and confidence", async () => {
  mockApi()
  mount()
  fireEvent.click(await screen.findByRole("button", { name: "Add wish list" }))
  expect(await screen.findByRole("link", { name: "Wish list" })).toBeTruthy()
  expect(screen.getByRole("link", { name: "Wish list" }).getAttribute("href")).toBe("/c/r-20261129-000001-aa00")
  expect(screen.getByRole("link", { name: "Pull request #5" }).getAttribute("href")).toBe("https://github.com/acme/bakery/pull/5")
  expect(screen.getByText("1 of 2 status checks passing")).toBeTruthy()
  expect(screen.getAllByText("1 of 2 acceptance criteria met", { exact: false }).length).toBeGreaterThan(0)
  expect(screen.getByText("confirmed and planned into 2 tasks")).toBeTruthy()
  expect(screen.getByText("Created the issue")).toBeTruthy()
})

test("the board says plainly when a project has no issues yet", async () => {
  mockApi({ board: () => ({ ...page(), total: 0, columns: columns().map((c) => ({ ...c, cards: [] })) }) })
  mount()
  expect(await screen.findByText(/No issues yet/)).toBeTruthy()
})
