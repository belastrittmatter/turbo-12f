import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { ConversationPage, MockUI, OverviewPage, QuestionEntry, TimelinePage } from "@/api/types"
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
  asOfMs: 3000,
  running: false,
  spans: [
    { id: "s1", role: "engineer", lane: "L1", mode: "build", harness: "omp", model: "sonnet", run: "r", startMs: 1000, endMs: 2000, tokensIn: 1, tokensOut: 1, cacheRead: 0, cacheWrite: 0, costUsd: 0.5, costSource: "", toolCalls: 4, toolFailures: 2, exit: "", error: "" },
  ],
  waits: [],
  totals: { spans: 1, conversations: 1, seconds: 1, waitSeconds: 0, tokensIn: 1, tokensOut: 1, cacheRead: 0, cacheWrite: 0, costUsd: 0.5, toolCalls: 4, toolFailures: 2 },
}

/** What the conversation endpoint answers; null leaves the overview with only its own payload. */
let conversation: ConversationPage | null = null

let laneQuestions: QuestionEntry[] = []

function renderOverview(page: OverviewPage = overview) {
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path.startsWith("/api/c/r1/overview")) return Promise.resolve(page)
    if (path.startsWith("/api/c/r1/timeline")) return Promise.resolve(timeline)
    if (path.startsWith("/api/c/r1/questions")) return Promise.resolve({ questions: laneQuestions })
    if (path.startsWith("/api/c/r1/conversation") && conversation) return Promise.resolve(conversation)
    return Promise.reject(new ApiError(404, "not found"))
  }) as typeof api.get)
  return render(
    <MemoryRouter initialEntries={["/c/r1/overview"]}>
      <Routes>
        <Route path="/c/:id/overview" element={<OverviewTab />} />
      </Routes>
    </MemoryRouter>,
  )
}

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  conversation = null
  laneQuestions = []
})

afterEach(() => {
  cleanup()
  teardownShellTestEnv()
})

function renderAt(page: OverviewPage, path: string) {
  vi.spyOn(api, "get").mockImplementation(((p: string) => {
    if (p.startsWith("/api/c/r1/overview")) return Promise.resolve(page)
    if (p.startsWith("/api/c/r1/timeline")) return Promise.resolve(timeline)
    if (p.startsWith("/api/c/r1/questions")) return Promise.resolve({ questions: laneQuestions })
    if (p.startsWith("/api/c/r1/conversation") && conversation) return Promise.resolve(conversation)
    return Promise.reject(new ApiError(404, "not found"))
  }) as typeof api.get)
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/c/:id/overview" element={<OverviewTab />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("the track comes first, then the one part that waits for you with its buttons", async () => {
  resetAppStore(viewerUser)
  const post = vi.spyOn(api, "post").mockResolvedValue({ notice: "Approved." })
  renderOverview()

  const track = await screen.findByRole("list", { name: "Progress" })
  expect(track.textContent).toContain("Run")
  expect(screen.getByText("Waiting for you")).toBeTruthy()
  const needs = screen.getByRole("region", { name: "Needs you" })
  expect(needs.compareDocumentPosition(track) & Node.DOCUMENT_POSITION_PRECEDING).toBeTruthy()
  expect(screen.queryByText("Harness and model health")).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Approve" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/approve", { lane: "L1" }), { timeout: 4000 })
})

test("when nothing waits for a person the page says so and what comes next", async () => {
  resetAppStore(viewerUser)
  renderOverview({ ...overview, lanes: [lane("Being built")] })

  expect(await screen.findByText("Nothing needed from you")).toBeTruthy()
  expect(screen.getByText(/Next: every part is tested/)).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Approve" })).toBeNull()
})

test("a stuck part is named with its reason and a Try again button", async () => {
  resetAppStore(viewerUser)
  const post = vi.spyOn(api, "post").mockResolvedValue({ notice: "ok" })
  renderOverview({ ...overview, lanes: [{ ...lane("Stuck: needs you"), reason: "tests keep failing" }] })

  expect(await screen.findByText("tests keep failing")).toBeTruthy()
  expect(screen.getByText(/Stuck · 1 part/)).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: /Try again/ }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/build", { text: "" }), { timeout: 4000 })
})

test("a released conversation ends the track with the flag and nothing left to do", async () => {
  resetAppStore(viewerUser)
  renderOverview({ ...overview, lanes: [lane("Live")], release: { state: "delivered", standing: "", reasons: [] } })

  expect(await screen.findByText("Released. Nothing is left to do.")).toBeTruthy()
  expect(screen.getAllByLabelText("Released").length).toBeGreaterThan(0)
})

test("the simple view leaves tool errors and models to the detailed view", async () => {
  resetAppStore(operatorUser)
  renderOverview({ ...overview, lanes: [lane("Being built")] })
  expect(await screen.findByRole("list", { name: "Progress" })).toBeTruthy()
  expect(screen.getByRole("heading", { name: "Parts" })).toBeTruthy()
  expect(screen.queryByRole("heading", { name: "Tool errors" })).toBeNull()
  expect(screen.queryByRole("heading", { name: "Models" })).toBeNull()
  cleanup()

  renderAt({ ...overview, lanes: [lane("Being built")] }, "/c/r1/overview?view=detailed")
  expect(await screen.findByRole("heading", { name: "Tool errors" })).toBeTruthy()
  expect((await screen.findAllByText("2/4")).length).toBeGreaterThan(0)
  expect(screen.getByRole("heading", { name: "Models" })).toBeTruthy()
})

test("a client of the team reads the project without the factory panels", async () => {
  resetAppStore(viewerUser)
  renderAt({ ...overview, access: { ...overview.access, role: "client" }, lanes: [lane("Being built")] }, "/c/r1/overview?view=detailed")

  expect(await screen.findByRole("heading", { name: "Parts" })).toBeTruthy()
  expect(screen.queryByRole("heading", { name: "Tool errors" })).toBeNull()
})

test("a conversation whose tools never reported cost says so instead of showing $0.00 and has no forecast", async () => {
  resetAppStore(viewerUser)
  renderOverview({ ...overview, costSource: "unreported", spend: { tokens: 3_000_000, usd: 0, seconds: 120 } })

  expect(await screen.findByText("Not reported")).toBeTruthy()
  expect(screen.queryByText("$0.00")).toBeNull()
  expect(screen.queryByText(/of about/)).toBeNull()
})

test("the priced total from the recorded spans is the figure shown", async () => {
  resetAppStore(viewerUser)
  renderOverview({ ...overview, costSource: "priced", spend: { tokens: 3_000_000, usd: 28.65, seconds: 120 } })

  expect(await screen.findByText(/\$28\.65/)).toBeTruthy()
  expect(screen.queryByText("Not reported")).toBeNull()
})

const draft = { ...overview, state: "asking", lanes: [], busy: false, bound: false, now: "Asking" } satisfies OverviewPage

const talk = {
  id: "r1",
  project: "",
  access: { editor: true, acceptor: true, run: true },
  detailed: false,
  title: "Add a basket",
  fullTitle: "Add a basket",
  now: "Asking",
  state: "asking",
  busy: false,
  failed: "",
  messages: [],
  pending: false,
  gate: { open: false, reason: "" },
  canDecide: false,
  hasSuggestions: false,
  confirmed: "",
  plain: null,
  needsName: false,
  draft: null,
  job: "",
  working: false,
  paused: null,
  stopped: null,
  bound: false,
  building: false,
  preview: overview.preview,
  lanes: [],
  recent: [],
  release: { state: "none", standing: "", reasons: [] },
  releaseActions: { canSignOff: false, canHold: false, canRelease: false },
} satisfies ConversationPage

const mock = {
  title: "Basket",
  summary: "",
  template: "storefront",
  rev: 1,
  designed: true,
  palette: ["#fff", "#111", "#222", "#333"],
  screens: [{ id: "home", name: "Home" }],
  comments: [],
  pending: 0,
  approved: false,
} satisfies MockUI

test("the agent timeline is the third block in the simple view, after the track and the needs-you band", async () => {
  resetAppStore(viewerUser)
  renderOverview()

  const timelineTitle = await screen.findByRole("heading", { name: "Timeline" })
  const track = screen.getByRole("list", { name: "Progress" })
  const needs = screen.getByRole("region", { name: "Needs you" })
  const parts = screen.getByRole("heading", { name: "Release" })
  expect(track.compareDocumentPosition(needs) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect(needs.compareDocumentPosition(timelineTitle) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect(timelineTitle.compareDocumentPosition(parts) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
})

test("questions are answered on the overview with the conversation's own card and endpoint", async () => {
  resetAppStore(viewerUser)
  conversation = {
    ...talk,
    hasSuggestions: true,
    questions: [
      { must_have: "look", text: "Which look do you want?", recommended: "Light" },
      { must_have: "pay", text: "How do people pay?", recommended: "Card" },
    ],
  }
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  renderOverview(draft)

  expect(await screen.findByText("Answer 2 questions")).toBeTruthy()
  expect(screen.getByText("Which look do you want?")).toBeTruthy()
  fireEvent.click(await screen.findByRole("button", { name: "Answer here" }))
  fireEvent.click(await screen.findByRole("button", { name: /Accept all suggestions/ }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/answer", { text: "yes" }), { timeout: 4000 })
})

test("a ready plan is read and confirmed from the overview", async () => {
  resetAppStore(viewerUser)
  conversation = { ...talk, plain: "Build a basket page." }
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  renderOverview(draft)

  expect(await screen.findByText("Check the plan and confirm it")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Review the plan" }))
  expect(await screen.findByText("Build a basket page.")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: /Confirm & start build/ }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/confirm", { autostart: "1" }), { timeout: 4000 })
})

test("a mock that is not approved comes before the plan and is approved from the overview", async () => {
  resetAppStore(viewerUser)
  conversation = { ...talk, plain: "Build a basket page.", mockUI: mock }
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  renderOverview(draft)

  expect(await screen.findByText("Look at the mock, then confirm the plan")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Review the mock" }))
  expect(screen.queryByText("Build a basket page.")).toBeNull()
  fireEvent.click(await screen.findByRole("button", { name: "Approve" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/mock-ui/approve", { tokens: JSON.stringify({ template: "storefront", background: "#fff", primary: "#111", secondary: "#222", accent: "#333" }) }), { timeout: 4000 })
})

test("a failed confirmation is retried beside the failure", async () => {
  resetAppStore(viewerUser)
  conversation = { ...talk, plain: "Build a basket page.", failed: "setup crashed" }
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  renderOverview({ ...draft, failed: "setup crashed" })

  fireEvent.click(await screen.findByRole("button", { name: "Retry confirm & setup" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/confirm", { autostart: "1" }), { timeout: 4000 })
})

test("a failed build is retried from the failure itself", async () => {
  resetAppStore(viewerUser)
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  renderOverview({ ...overview, lanes: [lane("Being built")], failed: "the build crashed" })

  fireEvent.click(await screen.findByRole("button", { name: /Try again/ }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/build", {}), { timeout: 4000 })
})

test("a running build can be paused from the track", async () => {
  resetAppStore(viewerUser)
  conversation = { ...talk, confirmed: "viewer@example.com", bound: true, job: "run", busy: true, lanes: [lane("Being built")] }
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  renderOverview({ ...overview, lanes: [lane("Being built")], busy: true })

  fireEvent.click(await screen.findByRole("button", { name: "Pause" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/pause", {}), { timeout: 4000 })
})

test("a paused build is resumed from the track", async () => {
  resetAppStore(viewerUser)
  conversation = { ...talk, confirmed: "viewer@example.com", bound: true, paused: { job: "run", by: "viewer@example.com", at: 1 }, lanes: [lane("Being built")] }
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  renderOverview({ ...overview, lanes: [lane("Being built")] })

  fireEvent.click(await screen.findByRole("button", { name: "Resume" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/resume", {}), { timeout: 4000 })
})

test("a conversation ready for sign-off is signed off, released or held from the overview", async () => {
  resetAppStore(viewerUser)
  conversation = { ...talk, confirmed: "viewer@example.com", bound: true, lanes: [lane("Live")], releaseActions: { canSignOff: true, canHold: true, canRelease: true } }
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  renderOverview({ ...overview, lanes: [lane("Live")], release: { state: "green", standing: "", reasons: [] } })

  expect(await screen.findByText("Try it, then sign off")).toBeTruthy()
  expect(screen.getByRole("button", { name: /Release to everyone/ })).toBeTruthy()
  expect(screen.getByRole("button", { name: /Hold back/ })).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: /Sign off/ }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/signoff", {}), { timeout: 4000 })
})

test("a confirmed conversation sends its plan to GitHub again from the progress actions", async () => {
  resetAppStore(viewerUser)
  conversation = { ...talk, confirmed: "viewer@example.com", bound: true, githubBoard: { repo: "o/r", url: "https://github.com/o/r", issues: [{ number: 1, ref: "o/r#1", title: "[Plan] Basket", url: "https://github.com/o/r/issues/1", state: "open", kind: "plan" }] } }
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  renderOverview({ ...overview, lanes: [lane("Being built")] })

  fireEvent.click(await screen.findByRole("button", { name: "Re-sync plan" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/github/sync", {}), { timeout: 4000 })
})

test("a preview that did not start is retried beside the message", async () => {
  resetAppStore(viewerUser)
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  renderOverview({ ...overview, lanes: [lane("Being built")], preview: { running: false, url: "http://127.0.0.1:8800", other: "", failed: "port busy" } })

  expect(await screen.findByText(/The test site did not start: port busy/)).toBeTruthy()
  const alert = screen.getByRole("alert")
  fireEvent.click(alert.querySelector("button")!)
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/preview", {}), { timeout: 4000 })
})

test("a cloud conversation's preview is its GitHub repository, not a failed preview", async () => {
  resetAppStore(viewerUser)
  renderOverview({ ...overview, lanes: [lane("Being built")], preview: { running: false, url: "https://github.com/acme/planner", other: "", failed: "" } })

  const link = await screen.findByRole("button", { name: /Open on GitHub/ })
  expect(link.getAttribute("href")).toBe("https://github.com/acme/planner")
  expect(screen.queryByRole("button", { name: /Start the test site/ })).toBeNull()
  expect(screen.queryByRole("alert")).toBeNull()
})

test("a preview that cannot exist here is said calmly, without a red alert or a retry", async () => {
  resetAppStore(viewerUser)
  renderOverview({ ...overview, lanes: [lane("Being built")], preview: { running: false, url: "", other: "", failed: "Local preview port is unavailable in cloud mode." } })

  expect(await screen.findByText("Local preview port is unavailable in cloud mode.")).toBeTruthy()
  expect(screen.queryByRole("alert")).toBeNull()
  expect(screen.queryByRole("button", { name: /Start the preview/ })).toBeNull()
})

test("a part that stopped to ask a question is the one thing to do, with no build error above it", async () => {
  resetAppStore(viewerUser)
  const asked = { ...lane("Stuck: needs you"), reason: "- [blocking] question for a person: How should we resolve the server permission block?" }
  laneQuestions = [{ id: "q1", asker: "engineer", lane: "L1", text: "How should we resolve the server permission block?", options: [], status: "open", answer: "" }]
  renderOverview({ ...overview, lanes: [asked], failed: "exit status 2" })

  expect(await screen.findByText("How should we resolve the server permission block?")).toBeTruthy()
  expect(screen.getByText("Waiting for your answer")).toBeTruthy()
  expect(screen.queryByText("exit status 2")).toBeNull()
  expect(screen.queryByText("The build stopped with an error")).toBeNull()
  expect(screen.queryByRole("button", { name: /Try again/ })).toBeNull()
  expect(screen.getByText(/1 question for you/)).toBeTruthy()
})

test("a question asked while other parts build can be written now and sent once they stop", async () => {
  resetAppStore(viewerUser)
  const asked = { ...lane("Stuck: needs you"), reason: "- [blocking] question for a person: How should the lockfile be updated?" }
  laneQuestions = [{ id: "q1", asker: "engineer", lane: "L1", text: "How should the lockfile be updated?", options: [{ label: "Regenerate it outside", recommended: true }], status: "open", answer: "" }]
  renderOverview({ ...overview, lanes: [asked, lane("Being built")], busy: true })

  expect(await screen.findByText("How should the lockfile be updated?")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: /Regenerate it outside/ }))
  fireEvent.change(screen.getByLabelText("Or answer in your own words"), { target: { value: "Done on staging" } })
  expect((screen.getByLabelText("Or answer in your own words") as HTMLTextAreaElement).value).toBe("Done on staging")
  expect((screen.getByRole("button", { name: /Send answer and go on/ }) as HTMLButtonElement).disabled).toBe(true)
  expect(screen.getByText("You can send it once the parts being built stop.")).toBeTruthy()
})

test("a bare exit status does not stand alone when a stuck part says why", async () => {
  resetAppStore(viewerUser)
  renderOverview({ ...overview, lanes: [{ ...lane("Stuck: needs you"), reason: "tests keep failing" }], failed: "exit status 2" })

  expect(await screen.findByText("tests keep failing")).toBeTruthy()
  expect(screen.queryByText("exit status 2")).toBeNull()
  expect(screen.queryByText("The build stopped with an error")).toBeNull()
})

const pausedLine = "No answer in 1 day, so the factory stopped."
const askedPart = { ...lane("Stuck: needs you"), reason: "- [blocking] question for a person: Which port?" }
const portQuestion: QuestionEntry = { id: "q1", asker: "engineer", lane: "L1", text: "Which port?", options: [], status: "open", answer: "" }

const callsTo = (fragment: string) => vi.mocked(api.get).mock.calls.filter(([path]) => String(path).includes(fragment)).length

test("a conversation nobody answered is Paused, stays answerable, and nothing polls it", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  resetAppStore(viewerUser)
  laneQuestions = [portQuestion]
  renderOverview({ ...overview, lanes: [askedPart], now: pausedLine, waitPaused: true })

  expect(await screen.findByText(pausedLine)).toBeTruthy()
  expect(screen.getByRole("region", { name: "Paused" })).toBeTruthy()
  expect(screen.queryByRole("region", { name: "Needs you" })).toBeNull()
  expect(await screen.findByText("Which port?")).toBeTruthy()
  expect(screen.getByRole("button", { name: /Send answer and go on/ })).toBeTruthy()

  await vi.advanceTimersByTimeAsync(60_000)
  expect(callsTo("/questions")).toBe(1)
  expect(callsTo("/overview")).toBe(1)
})

test("the same conversation before the limit keeps reading its questions", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  resetAppStore(viewerUser)
  laneQuestions = [portQuestion]
  renderOverview({ ...overview, lanes: [askedPart] })

  expect(await screen.findByText("Which port?")).toBeTruthy()
  expect(callsTo("/questions")).toBe(1)
  await vi.advanceTimersByTimeAsync(11_000)
  expect(callsTo("/questions")).toBeGreaterThan(1)
})

test("a bound cloud conversation offers the free test site online and posts to its own route", async () => {
  resetAppStore(viewerUser)
  const post = vi.spyOn(api, "post").mockResolvedValue({})
  conversation = {
    ...talk,
    confirmed: "viewer@example.com",
    bound: true,
    lanes: [lane("Being built")],
    trySite: { state: "refused", reason: "The factory's free test sites are all in use.", busy: false, canPublish: true, ttlMinutes: 120 },
  }
  renderOverview({ ...overview, lanes: [lane("Being built")] })
  fireEvent.click(await screen.findByRole("button", { name: "Try it online for 2 hours" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/c/r1/try", {}), { timeout: 4000 })
  expect(screen.getByText("Refused")).toBeTruthy()
  expect(screen.getByText("The factory's free test sites are all in use.")).toBeTruthy()
})
