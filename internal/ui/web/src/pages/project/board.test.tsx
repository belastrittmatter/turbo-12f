import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { BoardCard, BoardColumn, BoardIssuePage, BoardPage, BoardRun, OverviewPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
import { liveEveryMs } from "@/lib/use-board"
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
  canCreate: true,
  role: "owner",
  view: "factory",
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
  canCreate: true,
  card: card("c1", "backlog", { title: "Add wish list", confidence: 3, assignee: "lan@example.com", labels: ["feature"], github: { repository: "acme/bakery", number: 41, url: "https://github.com/acme/bakery/issues/41" } }),
  body: "Readers can save posts.",
  images: [{ name: "wish.png", url: "/api/p/bakery-blog/board/issues/c1/images/0", mimeType: "image/png", bytes: 120 }],
  comments: [{ id: "c1", by: "kim@example.com", at: now - 120, text: "Our shop opens in March.", mirrored: true }],
  pullRequest: { number: 5, url: "https://github.com/acme/bakery/pull/5", state: "open", merged: false, draft: false, checksPassed: 1, checksTotal: 2, checks: [{ name: "build", state: "passed" }, { name: "unit", state: "failed" }] },
  confidenceParts: [
    { name: "Spec", points: 1, max: 1, note: "confirmed and planned into 2 tasks" },
    { name: "Criteria met", points: 1, max: 2, note: "1 of 2 acceptance criteria met" },
  ],
  history: [{ at: now - 60, by: "lan@example.com", action: "created", summary: "Created the issue" }],
}

const syncResult = { ok: true, imported: 0, updated: 0, pushed: 0, conflicts: 0, moved: 0, skipped: "", notes: [], warnings: [] }

const REQ = "r-20261129-000001-aa00"

const lane = (state: string) => ({ lane: "L1", title: "Wish list page", state, reason: "", resumable: true, cells: [] })

const overview = {
  id: REQ,
  project: "bakery-blog",
  access: { editor: true, acceptor: true, run: true, signOff: true, manage: true },
  detailed: false,
  title: "Dark mode",
  fullTitle: "Dark mode",
  now: "Waiting for your OK",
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
  preview: { running: false, url: "", other: "", failed: "" },
  costSource: "priced",
} satisfies OverviewPage

const running: BoardRun = { stage: 2, words: "Building · 1 of 3 parts", running: true, parts: ["pass", "run", "idle"] }

function mockApi(overrides: { board?: () => BoardPage; overview?: OverviewPage; issue?: BoardIssuePage } = {}) {
  const get = vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog/board") return Promise.resolve((overrides.board ?? page)())
    if (path === "/api/p/bakery-blog/board/issues/c1") return Promise.resolve(overrides.issue ?? issue)
    if (path === "/api/p/bakery-blog/board/issues/c3") return Promise.resolve({ ...issue, card: card("c3", "implement", { title: "Dark mode", requestId: REQ }), images: [], comments: [] })
    if (path.startsWith(`/api/c/${REQ}/overview`)) return Promise.resolve(overrides.overview ?? overview)
    if (path.startsWith(`/api/c/${REQ}/conversation`)) return Promise.reject(new ApiError(404, "not found"))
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
  expect(screen.getAllByText("Empty")).toHaveLength(2)
})

test("the board names the project's GitHub repository and links to its issues and pull requests", async () => {
  mockApi()
  mount()
  await screen.findByRole("heading", { name: "Board" })

  const repo = screen.getByRole("group", { name: "GitHub repository" })
  expect(within(repo).getByRole("link", { name: /acme\/bakery/ }).getAttribute("href")).toBe("https://github.com/acme/bakery")
  expect(within(repo).getByRole("button", { name: "Issues on GitHub" }).getAttribute("href")).toBe("https://github.com/acme/bakery/issues")
  expect(within(repo).getByRole("button", { name: "Pull requests" }).getAttribute("href")).toBe("https://github.com/acme/bakery/pulls")
  expect(screen.queryByRole("list", { name: "GitHub issues" })).toBeNull()
})

test("a project without a repository shows no repository row, and a client is not sent to GitHub", async () => {
  mockApi({ board: () => ({ ...page(), repository: "", repositoryUrl: "" }) })
  const first = mount()
  await screen.findByRole("heading", { name: "Board" })
  expect(screen.queryByRole("group", { name: "GitHub repository" })).toBeNull()
  first.unmount()

  mockApi({ board: () => ({ ...page(), ...client }) })
  mount()
  await screen.findByText("Add wish list")
  expect(screen.queryByRole("group", { name: "GitHub repository" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Issues on GitHub" })).toBeNull()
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
  expect(screen.queryByText(/Closed #9/)).toBeNull()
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
  await waitFor(() => expect(within(screen.getByRole("list", { name: "Implement cards" })).getByText("Add wish list")).toBeTruthy(), { timeout: 4000 })
  fireEvent.keyDown(window, { key: "ArrowUp" })
  fireEvent.keyDown(window, { key: " " })

  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/p/bakery-blog/board/issues/c1", { action: "move", column: "implement", before: "c3" }), { timeout: 4000 })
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

  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/p/bakery-blog/board/issues/c1", { action: "move", column: "implement", before: "" }), { timeout: 4000 })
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

function withCard(id: string, extra: Partial<BoardCard>, base: Partial<BoardPage> = {}): BoardPage {
  const p = { ...page(), ...base }
  return { ...p, columns: p.columns.map((c) => ({ ...c, cards: c.cards.map((x) => (x.id === id ? { ...x, ...extra } : x)) })) }
}

const client = { canEdit: false, canCreate: true, role: "client", view: "client", viewer: "kim@example.com" } satisfies Partial<BoardPage>

test("a card with a run shows its words and four slanted steps, and the board says it updates live", async () => {
  mockApi({ board: () => withCard("c3", { requestId: REQ, run: running }) })
  mount()
  const dark = (await screen.findByText("Dark mode")).closest("li") as HTMLElement
  expect(within(dark).getByText("Building · 1 of 3 parts")).toBeTruthy()
  const steps = within(dark).getByRole("list", { name: "Steps of this run" })
  expect(within(steps).getAllByRole("listitem").map((li) => li.getAttribute("data-pip"))).toEqual(["pass", "pass", "run", "idle"])
  expect(steps.textContent).toContain("Run: working")
  expect(steps.textContent).toContain("Release: not reached")
  expect(screen.getByText("Updating live")).toBeTruthy()
  expect(dark.querySelector(".kerb")).toBeNull()
})

test("a card whose run needs a person has a kerb edge and the button that settles it", async () => {
  const { post } = mockApi({ board: () => withCard("c3", { requestId: REQ, run: { stage: 2, words: "The plan is confirmed", running: false, needs: "build", parts: [] } }) })
  mount()
  const dark = (await screen.findByText("Dark mode")).closest("li") as HTMLElement
  expect(dark.getAttribute("data-needs")).toBe("build")
  expect(dark.querySelector(".kerb")).toBeTruthy()
  expect(within(dark).getByText("Ready to build")).toBeTruthy()
  await act(async () => {
    fireEvent.click(within(dark).getByRole("button", { name: "Build it: Dark mode" }))
  })
  expect(post).toHaveBeenCalledWith(`/api/c/${REQ}/build`, {})
})

test("a stopped part draws the danger kerb and offers Try again", async () => {
  const { post } = mockApi({ board: () => withCard("c3", { requestId: REQ, run: { stage: 2, words: "Stuck: needs you", running: false, needs: "retry", stuck: true, parts: ["fail"] } }) })
  mount()
  const dark = (await screen.findByText("Dark mode")).closest("li") as HTMLElement
  expect(dark.querySelector(".kerb-danger")).toBeTruthy()
  await act(async () => {
    fireEvent.click(within(dark).getByRole("button", { name: "Try again: Dark mode" }))
  })
  expect(post).toHaveBeenCalledWith(`/api/c/${REQ}/build`, {})
})

test("Start moves a Backlog card to Implement, which starts the factory's conversation", async () => {
  const { post } = mockApi()
  mount()
  const startButton = await screen.findByRole("button", { name: "Start work on Fix footer links" })
  await act(async () => {
    fireEvent.click(startButton)
  })
  expect(post).toHaveBeenCalledWith("/api/p/bakery-blog/board/issues/c2", { action: "move", column: "implement", before: "" })
})

test("a finished card carries the chequered flag", async () => {
  mockApi({ board: () => ({ ...page(), columns: page().columns.map((c) => (c.id === "done" ? { ...c, cards: [card("c9", "done", { title: "Shipped" })] } : c)) }) })
  mount()
  const done = (await screen.findByText("Shipped")).closest("li") as HTMLElement
  expect(done.querySelector(".chequered")).toBeTruthy()
  expect(within(done).getByText("Done")).toBeTruthy()
})

test("opening a card beside the board shows what its run needs, and approving happens there", async () => {
  const { post } = mockApi({ board: () => withCard("c3", { requestId: REQ, run: { stage: 2, words: "Waiting for your OK", running: false, needs: "ok", parts: ["ok"] } }) })
  mount()
  const darkTitle = await screen.findByRole("button", { name: "Dark mode" })
  await act(async () => {
    fireEvent.click(darkTitle)
  })
  const needs = await screen.findByRole("region", { name: "Needs you" })
  expect(within(needs).getByText("Wish list page")).toBeTruthy()
  await act(async () => {
    fireEvent.click(within(needs).getByRole("button", { name: "Approve" }))
  })
  expect(post).toHaveBeenCalledWith(`/api/c/${REQ}/approve`, { lane: "L1" })
  expect(screen.getByRole("link", { name: /Open the conversation/ }).getAttribute("href")).toBe(`/c/${REQ}`)
})

test("a ticket opens with its screenshots and comments, and a comment is sent from it", async () => {
  const { post } = mockApi()
  mount()
  fireEvent.click(await screen.findByRole("button", { name: "Add wish list" }))
  expect(await screen.findByText("Our shop opens in March.")).toBeTruthy()
  expect(screen.getByText(/kim@example.com · .* · also on GitHub/)).toBeTruthy()
  expect(screen.getByRole("button", { name: "View wish.png full size" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Start work" })).toBeTruthy()
  expect(screen.getByRole("link", { name: "Pull request #5" })).toBeTruthy()

  fireEvent.change(screen.getByLabelText("Add a comment"), { target: { value: "Thanks, we will look." } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Send comment" }))
  })
  expect(post).toHaveBeenCalledWith("/api/p/bakery-blog/board/issues/c1/comments", { text: "Thanks, we will look." })
})

test("Escape closes the ticket and the focus goes back to its card", async () => {
  mockApi()
  mount()
  const title = await screen.findByRole("button", { name: "Add wish list" })
  title.focus()
  fireEvent.click(title)
  await screen.findByText("Our shop opens in March.")
  fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" })
  await waitFor(() => expect(screen.queryByText("Our shop opens in March.")).toBeNull())
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("button", { name: "Add wish list" })))
})

// The N listener is attached in an effect that can run a tick after the cards render; press until the ticket opens.
async function pressNForNewTicket() {
  await waitFor(() => {
    fireEvent.keyDown(document.body, { key: "n" })
    expect(screen.getByRole("dialog")).toBeTruthy()
  })
  return screen.getByRole("dialog")
}

test("N opens a new ticket, Escape closes it, and typing an n in a field does not", async () => {
  mockApi()
  mount()
  await screen.findByText("Add wish list")
  fireEvent.keyDown(screen.getByRole("searchbox", { name: "Search cards" }), { key: "n" })
  expect(screen.queryByRole("dialog")).toBeNull()

  const dialog = await pressNForNewTicket()
  expect(within(dialog).getByText("New ticket")).toBeTruthy()
  fireEvent.keyDown(document.activeElement ?? dialog, { key: "Escape" })
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
})

test("arrows walk the board and Shift with an arrow moves the card to the next lane", async () => {
  const { post } = mockApi()
  mount()
  const wish = await screen.findByRole("button", { name: "Add wish list" })
  wish.focus()
  fireEvent.keyDown(wish, { key: "ArrowDown" })
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("button", { name: "Fix footer links" })))
  fireEvent.keyDown(document.activeElement ?? wish, { key: "ArrowRight" })
  await waitFor(() => expect(document.activeElement).toBe(screen.getByRole("button", { name: "Dark mode" })))

  fireEvent.keyDown(screen.getByRole("button", { name: "Add wish list" }), { key: "ArrowRight", shiftKey: true })
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/p/bakery-blog/board/issues/c1", { action: "move", column: "implement", before: "" }))
})

test("a new ticket is sent with its kind, text and screenshots, and refreshes the board", async () => {
  const { post, get } = mockApi()
  mount()
  fireEvent.click(await screen.findByRole("button", { name: "New ticket" }))
  expect(await screen.findByText(/opened as an issue in acme\/bakery/)).toBeTruthy()
  fireEvent.click(screen.getByRole("radio", { name: "Bug" }))
  fireEvent.change(screen.getByLabelText("Title"), { target: { value: "Checkout is hidden" } })
  fireEvent.change(screen.getByLabelText("Description"), { target: { value: "On my phone." } })
  const labels = screen.getByLabelText("Labels", { selector: "input" })
  fireEvent.change(labels, { target: { value: "mobile" } })
  fireEvent.keyDown(labels, { key: "Enter" })
  const shot = new File([new Uint8Array([137, 80, 78, 71])], "phone.png", { type: "image/png" })
  fireEvent.change(screen.getByLabelText("Choose image files"), { target: { files: [shot] } })
  expect(await screen.findByRole("button", { name: "Preview phone.png" })).toBeTruthy()

  const before = get.mock.calls.length
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Create ticket" }))
  })
  const call = post.mock.calls.find(([path]) => path === "/api/p/bakery-blog/board/issues")
  const form = call?.[1] as FormData
  expect(form).toBeInstanceOf(FormData)
  expect([form.get("kind"), form.get("title"), form.get("body"), form.get("labels")]).toEqual(["bug", "Checkout is hidden", "On my phone.", "mobile"])
  expect((form.getAll("images")[0] as File).name).toBe("phone.png")
  await waitFor(() => expect(get.mock.calls.length).toBeGreaterThan(before))
})

test("a ticket without a title is refused before anything is sent", async () => {
  const { post } = mockApi()
  mount()
  fireEvent.click(await screen.findByRole("button", { name: "New ticket" }))
  const create = await screen.findByRole("button", { name: "Create ticket" })
  await act(async () => {
    fireEvent.click(create)
  })
  expect(screen.getByText("Give the ticket a title.")).toBeTruthy()
  expect(post).not.toHaveBeenCalledWith("/api/p/bakery-blog/board/issues", expect.anything())
})

test("a client sees the board in plain words: tickets and comments, no Start, no automations, no dragging", async () => {
  const { post } = mockApi({ board: () => withCard("c1", { mine: true, createdBy: "kim@example.com" }, client) })
  mount("/p/bakery-blog/board?view=detailed")
  await screen.findByText("Add wish list")
  expect(screen.queryByText(/Send the team a ticket/)).toBeNull()
  expect(screen.queryByRole("button", { name: /^Start work on/ })).toBeNull()
  expect(screen.queryByRole("button", { name: "Settings" })).toBeNull()
  expect(screen.queryByRole("switch")).toBeNull()
  expect(screen.queryByText("Runs the Implement agent")).toBeNull()
  expect(screen.queryByRole("button", { name: /column menu/ })).toBeNull()
  expect(document.querySelector("[data-drag-handle]")).toBeNull()
  expect(screen.getAllByText("Waiting for the team to pick it up").length).toBeGreaterThan(0)
  expect(screen.getByText("The team is working on it")).toBeTruthy()
  expect(screen.getByText("Filed by you")).toBeTruthy()
  expect(screen.queryByRole("meter")).toBeNull()
  expect(screen.getByRole("button", { name: /^My tickets/ })).toBeTruthy()

  const wish = screen.getByRole("button", { name: "Add wish list" })
  wish.focus()
  fireEvent.keyDown(wish, { key: " " })
  fireEvent.keyDown(wish, { key: "ArrowRight", shiftKey: true })
  expect(screen.queryByText(/Picked up/)).toBeNull()
  expect(post).not.toHaveBeenCalledWith(expect.stringContaining("/board/issues/c1"), expect.objectContaining({ action: "move" }))

  fireEvent.click(screen.getByRole("button", { name: /^My tickets/ }))
  expect(screen.getByText("Add wish list")).toBeTruthy()
  expect(screen.queryByText("Fix footer links")).toBeNull()
})

test("a client files a ticket in their own words and the team picks it up", async () => {
  const { post } = mockApi({ board: () => ({ ...page(), ...client }) })
  mount()
  await screen.findByText("Add wish list")
  const dialog = await pressNForNewTicket()
  expect(within(dialog).getByText(/The team sees it on the board and picks it up/)).toBeTruthy()
  expect(within(dialog).queryByLabelText("Labels")).toBeNull()
  expect(within(dialog).queryByText("Assignee")).toBeNull()
  fireEvent.change(within(dialog).getByLabelText("Title"), { target: { value: "Add a gift card option" } })
  await act(async () => {
    fireEvent.click(within(dialog).getByRole("button", { name: "Send ticket" }))
  })
  const form = post.mock.calls.find(([path]) => path === "/api/p/bakery-blog/board/issues")?.[1] as FormData
  expect([form.get("kind"), form.get("title"), form.get("labels"), form.get("assignee")]).toEqual(["feedback", "Add a gift card option", null, null])
})

test("a client opens a ticket and comments, but cannot edit or start it", async () => {
  const { post } = mockApi({ board: () => withCard("c1", { mine: true }, client), issue: { ...issue, canEdit: false, pullRequest: undefined } })
  mount()
  fireEvent.click(await screen.findByRole("button", { name: "Add wish list" }))
  expect(await screen.findByText("Our shop opens in March.")).toBeTruthy()
  expect(screen.getByText(/The team picks this up from its backlog/)).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Start work" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Edit" })).toBeNull()
  expect(screen.queryByText("Assignee")).toBeNull()
  fireEvent.change(screen.getByLabelText("Add a comment"), { target: { value: "It is urgent." } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Send comment" }))
  })
  expect(post).toHaveBeenCalledWith("/api/p/bakery-blog/board/issues/c1/comments", { text: "It is urgent." })
})

test("a viewer reads the board but cannot file, comment, start or change anything", async () => {
  mockApi({ board: () => ({ ...page(), canEdit: false, canCreate: false, role: "viewer" }) })
  mount("/p/bakery-blog/board?view=detailed")
  await screen.findByText("Add wish list")
  expect(screen.queryByRole("button", { name: "New ticket" })).toBeNull()
  expect(screen.queryByRole("button", { name: /^Start work on/ })).toBeNull()
  fireEvent.keyDown(document.body, { key: "n" })
  expect(screen.queryByRole("dialog")).toBeNull()
  expect(screen.getByRole("switch", { name: "Plans new tasks: off" }).hasAttribute("data-disabled")).toBe(true)
})

test("an empty Backlog tells a client to send a ticket and a team member to create one", async () => {
  mockApi({ board: () => ({ ...page(), ...client, total: 0, columns: columns().map((c) => ({ ...c, cards: [] })) }) })
  const first = mount()
  expect(await screen.findByText(/Nothing filed yet. Send the team your first ticket./)).toBeTruthy()
  first.unmount()
  vi.restoreAllMocks()
  mockApi({ board: () => ({ ...page(), total: 0, columns: columns().map((c) => ({ ...c, cards: [] })) }) })
  mount()
  expect(await screen.findByText("No tickets yet")).toBeTruthy()
})

const gitHubNotRead = { ...syncResult, warnings: ["Could not read GitHub issues: github: HTTP 404: Not Found"] }

function emptyBoard() {
  return { ...page(), total: 0, columns: columns().map((c) => ({ ...c, cards: [] })) }
}

test("a sync that could not read GitHub is never shown as a success: the toolbar and the empty Backlog say so", async () => {
  const { post } = mockApi({ board: emptyBoard })
  post.mockImplementation(((path: string) => (path === "/api/p/bakery-blog/board/sync" ? Promise.resolve(gitHubNotRead) : Promise.reject(new Error(`unexpected POST ${path}`)))) as typeof api.post)
  mount()
  expect(await screen.findByText("GitHub not read")).toBeTruthy()
  expect(screen.queryByText(/^Synced/)).toBeNull()
  expect(screen.getByText("GitHub issues could not be read")).toBeTruthy()
  expect(screen.queryByText("No tickets yet")).toBeNull()
})

test("a sync that fails is not shown as a success either, even though the board already has data", async () => {
  const { post } = mockApi()
  post.mockImplementation(((path: string) => (path === "/api/p/bakery-blog/board/sync" ? Promise.reject(new ApiError(502, "GitHub did not answer")) : Promise.reject(new Error(`unexpected POST ${path}`)))) as typeof api.post)
  mount()
  expect(await screen.findByText("Sync failed")).toBeTruthy()
  expect(screen.queryByText(/^Synced/)).toBeNull()
  expect(screen.getByText("Add wish list")).toBeTruthy()
})

test("a clean sync says when it last ran, and the next clean sync clears an earlier warning", async () => {
  let result: Record<string, unknown> = gitHubNotRead
  const { post } = mockApi()
  post.mockImplementation(((path: string) => (path === "/api/p/bakery-blog/board/sync" ? Promise.resolve(result) : Promise.reject(new Error(`unexpected POST ${path}`)))) as typeof api.post)
  mount()
  expect(await screen.findByText("GitHub not read")).toBeTruthy()
  result = syncResult
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Sync with GitHub now" }))
  })
  expect(await screen.findByText(/^Synced/)).toBeTruthy()
  expect(screen.queryByText("GitHub not read")).toBeNull()
})

test("while a card is being worked on the board reads itself again every few seconds", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  const { get } = mockApi({ board: () => withCard("c3", { requestId: REQ, run: running }) })
  mount()
  await screen.findByText("Updating live")
  const count = () => get.mock.calls.filter(([p]) => p === "/api/p/bakery-blog/board").length
  const before = count()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(liveEveryMs + 100)
  })
  expect(count()).toBeGreaterThan(before)
  vi.useRealTimers()
})

test("an Editor marks a Backlog card ready for the factory and the card shows it", async () => {
  let ready = false
  const { post } = mockApi({ board: () => withCard("c2", { ready, labels: ready ? ["t12:ready"] : [] }) })
  post.mockImplementation(((path: string, body?: unknown) => {
    if (path === "/api/p/bakery-blog/board/sync") return Promise.resolve(syncResult)
    if (path === "/api/p/bakery-blog/board/issues/c2" && (body as { action?: string })?.action === "ready") {
      ready = true
      return Promise.resolve({ ok: true, issue: card("c2", "backlog", { title: "Fix footer links", ready: true, labels: ["t12:ready"] }), notes: [], warnings: [] })
    }
    return Promise.reject(new Error(`unexpected POST ${path}`))
  }) as typeof api.post)
  mount()
  const footer = (await screen.findByText("Fix footer links")).closest("li") as HTMLElement
  expect(within(footer).queryByText("Ready for the factory")).toBeNull()
  await act(async () => {
    fireEvent.click(within(footer).getByRole("button", { name: "Mark Fix footer links ready for the factory" }))
  })
  expect(post).toHaveBeenCalledWith("/api/p/bakery-blog/board/issues/c2", { action: "ready", ready: "1" })
  expect(await within(footer).findByText("Ready for the factory")).toBeTruthy()
  expect(within(footer).getByText("Ready for the factory to pick up")).toBeTruthy()
  expect(within(footer).queryByText("t12:ready")).toBeNull()
  expect(within(footer).getByRole("button", { name: "Take Fix footer links off the factory's list" })).toBeTruthy()
})

test("a card the factory opened shows its lane, hides its own labels and offers no Start", async () => {
  mockApi({
    board: () => {
      const p = page()
      return {
        ...p,
        columns: p.columns.map((c) =>
          c.id === "verify" ? { ...c, cards: [card("c7", "verify", { title: "Wish list page", factory: true, lane: "L1", labels: ["feature", "status:in-qc", "t12:factory"], requestId: REQ })] } : c,
        ),
      }
    },
  })
  mount()
  const lane = (await screen.findByText("Wish list page")).closest("li") as HTMLElement
  expect(within(lane).getByText("Factory · L1")).toBeTruthy()
  expect(within(lane).queryByText("status:in-qc")).toBeNull()
  expect(within(lane).queryByText("t12:factory")).toBeNull()
  expect(within(lane).queryByRole("button", { name: /^Mark .* ready/ })).toBeNull()
})
