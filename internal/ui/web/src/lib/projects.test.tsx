import { Profiler } from "react"
import { act, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import type { ConversationPage, ObserverPage } from "@/api/types"
import { AppShell } from "@/components/app-shell"
import { fetchHome } from "@/lib/home"
import { PROJECTS_POLL_MS, refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"
import {
  countRequests,
  deferred,
  emptyHome,
  jsonResponse,
  observerOff,
  operatorUser,
  setupShellTestEnv,
  stubFetch,
  teardownShellTestEnv,
  viewerUser,
  type SignedIn,
} from "@/lib/test-utils"
import { ConversationTab } from "@/pages/conversation"

type FetchHandler = (path: string, init?: RequestInit) => Promise<Response> | Response | undefined

const flush = () => act(async () => {})

async function advance(ms: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })
  await flush()
}

function makeConversation(overrides: Partial<ConversationPage> = {}): ConversationPage {
  return {
    id: "r1",
    project: "",
    access: { editor: true, acceptor: true, run: true, signOff: true, manage: true },
    detailed: false,
    title: "Bakery blog",
    fullTitle: "Bakery blog",
    now: "Waiting for confirmation",
    state: "confirming",
    busy: false,
    failed: "",
    messages: [{ from: "factory", text: "Ready to start.", turn: 1, writer: "The factory", ts: 0 }],
    pending: false,
    gate: { open: false, reason: "" },
    canDecide: false,
    hasSuggestions: false,
    confirmed: "",
    plain: "Plan for bakery blog",
    needsName: true,
    draft: null,
    job: "",
    working: false,
    paused: null,
    stopped: null,
    bound: false,
    building: false,
    preview: { running: false, url: "", other: "", failed: "" },
    lanes: [],
    recent: [],
    release: { state: "none", standing: "", reasons: [] },
    releaseActions: { canSignOff: false, canHold: false, canRelease: false },
    ...overrides,
  }
}

function confirmEntry(at: string, request: string, chosen: string): ObserverPage["log"][number] {
  return {
    at,
    request,
    kind: "confirm",
    item: "",
    options: null,
    chosen,
    text: "",
    reason: "ready",
    evidence: null,
    result: "done",
    error: "",
    by: "observer",
    for: "lan@example.com",
    enabled_by: "lan@example.com",
  }
}

const obsWatching = (log: ObserverPage["log"] = []): ObserverPage => ({
  on: true,
  by: "lan@example.com",
  since: "2026-11-26T04:50:00Z",
  status: "watching",
  current: null,
  projects: [],
  conversations: [],
  availableProjects: [],
  availableConversations: [],
  profileReady: true,
  log,
})

function stubShellFetch(handler: FetchHandler) {
  const spy = stubFetch((path, init) => {
    const custom = handler(path, init)
    if (custom !== undefined) return custom
    if (path === "/api/home") return jsonResponse(emptyHome)
    if (path === "/api/mode") return jsonResponse({ mode: "default", by: "", at: "", canChange: true, error: "", modes: [] })
    if (path === "/api/observer") return jsonResponse(observerOff)
    if (path === "/api/approvals") return jsonResponse({ pending: [], recent: [] })
    return jsonResponse({ error: `unexpected ${path}` }, 404)
  })
  vi.stubGlobal("fetch", spy)
  return spy
}

function mockVisibility(initial: DocumentVisibilityState = "visible") {
  let state = initial
  vi.spyOn(document, "visibilityState", "get").mockImplementation(() => state)
  return (next: DocumentVisibilityState) => {
    state = next
    act(() => {
      document.dispatchEvent(new Event("visibilitychange"))
    })
  }
}

function renderShell(route: string, user: SignedIn = operatorUser, onShellRender?: () => void) {
  const shell = onShellRender ? (
    <Profiler id="shell" onRender={onShellRender}>
      <AppShell user={user} />
    </Profiler>
  ) : (
    <AppShell user={user} />
  )
  return render(
    <MemoryRouter initialEntries={[route]}>
      <Routes>
        <Route element={shell}>
          <Route path="/c/:id" element={<ConversationTab />} />
          <Route path="/scorecard" element={<div>Scorecard view</div>} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )
}

beforeEach(() => {
  setupShellTestEnv("2026-11-26T05:00:00Z")
})

afterEach(() => {
  teardownShellTestEnv()
})

test("updates left sidebar and CommandMenu on head change and avoids duplicate polls while draft state is unchanged", async () => {
  let step = 0
  const pages = [
    makeConversation({ busy: true, working: true, project: "bakery-blog", state: "confirming", now: "Drafting" }),
    makeConversation({ busy: true, working: true, project: "bakery-blog", state: "confirming", now: "Still naming" }),
    makeConversation({ project: "bakery-blog", state: "building", now: "Building", confirmed: "lan@example.com", needsName: false, plain: null }),
  ]
  const fetchSpy = stubShellFetch((path) => {
    if (path === "/api/projects") return jsonResponse({ seen: step >= 2 ? ["bakery-blog"] : [] })
    if (path === "/api/c/r1/conversation") return jsonResponse(pages[step] ?? pages[2])
    return undefined
  })

  renderShell("/c/r1")
  await flush()
  expect(countRequests(fetchSpy, "/api/home")).toBe(1)
  expect(countRequests(fetchSpy, "/api/projects")).toBe(1)
  expect(screen.queryByRole("option", { name: "bakery-blog" })).toBeNull()

  step = 1
  await advance(2000)
  expect(countRequests(fetchSpy, "/api/projects")).toBe(1)

  step = 2
  await advance(2000)
  expect(countRequests(fetchSpy, "/api/projects")).toBe(2)
  expect(screen.getByRole("button", { name: /Project: bakery-blog/ })).toBeTruthy()

  act(() => {
    useApp.getState().setCommandOpen(true)
  })
  await flush()
  expect(countRequests(fetchSpy, "/api/home")).toBe(1)
  expect(screen.queryByText("bakery-blog: preferences")).toBeNull()
  expect(screen.getByRole("option", { name: "bakery-blog" })).toBeTruthy()
})

test("ignores historical Observer confirm logs and refreshes once when a new confirm completes", async () => {
  let obsState = obsWatching([confirmEntry("2026-11-26T04:55:00Z", "r0", "old-shop")])
  let projects = ["old-shop"]
  const fetchSpy = stubShellFetch((path) => {
    if (path === "/api/home") return jsonResponse({ ...emptyHome, projects: ["old-shop"], seen: ["old-shop"] })
    if (path === "/api/observer") return jsonResponse(obsState)
    if (path === "/api/projects") return jsonResponse({ seen: projects })
    return undefined
  })

  renderShell("/scorecard")
  await flush()
  expect(countRequests(fetchSpy, "/api/projects")).toBe(0)
  expect(useApp.getState().seen).toEqual(["old-shop"])

  projects = ["bakery-blog", "old-shop"]
  obsState = obsWatching([confirmEntry("2026-11-26T05:00:03Z", "r2", "bakery-blog"), ...obsState.log])
  await advance(10000)

  expect(countRequests(fetchSpy, "/api/projects")).toBe(1)
  expect(useApp.getState().seen).toEqual(["bakery-blog", "old-shop"])
})

test("skips shell re-renders on unchanged projects, skips hidden ticks, refreshes on visibility return, and preserves seen on errors", async () => {
  const setVisibility = mockVisibility()
  let holdLive = false
  let prodStep = 0
  const fetchSpy = stubShellFetch((path) => {
    if (holdLive && (path === "/api/observer" || path === "/api/mode" || path === "/api/approvals")) {
      return deferred<Response>().promise
    }
    if (path === "/api/home") return jsonResponse({ ...emptyHome, seen: ["bakery-blog"] })
    if (path === "/api/projects") {
      prodStep++
      if (prodStep === 1) return jsonResponse({ seen: ["bakery-blog"] })
      if (prodStep === 2) return jsonResponse({ error: "offline" }, 503)
      if (prodStep === 3) return new Response("<html>not json</html>", { status: 200 })
      return jsonResponse({ seen: ["bakery-blog", "florist"] })
    }
    return undefined
  })

  const onShellRender = vi.fn()
  renderShell("/scorecard", operatorUser, onShellRender)
  await flush()
  holdLive = true

  const rendersBefore = onShellRender.mock.calls.length
  const seenBefore = useApp.getState().seen

  await advance(PROJECTS_POLL_MS)
  expect(countRequests(fetchSpy, "/api/projects")).toBe(1)
  expect(useApp.getState().seen).toBe(seenBefore)
  expect(onShellRender.mock.calls.length).toBe(rendersBefore)

  await advance(PROJECTS_POLL_MS)
  await advance(PROJECTS_POLL_MS)
  expect(countRequests(fetchSpy, "/api/projects")).toBe(3)
  expect(useApp.getState().seen).toEqual(["bakery-blog"])
  expect(onShellRender.mock.calls.length).toBe(rendersBefore)

  setVisibility("hidden")
  await advance(PROJECTS_POLL_MS)
  expect(countRequests(fetchSpy, "/api/projects")).toBe(3)

  setVisibility("visible")
  await flush()
  expect(countRequests(fetchSpy, "/api/projects")).toBe(4)
  expect(onShellRender.mock.calls.length).toBeGreaterThan(rendersBefore)
  expect(useApp.getState().seen).toEqual(["bakery-blog", "florist"])
})

test("cancels stale refreshes on user switch or newer refresh and preserves monotonic seen ordering against fetchHome", async () => {
  const first = deferred<Response>()
  const second = deferred<Response>()
  const third = deferred<Response>()
  const homeDeferred = deferred<Response>()
  const lateProject = deferred<Response>()
  let prodStep = 0
  let homeStep = 0
  const signals: (AbortSignal | null | undefined)[] = []
  const fetchSpy = stubFetch((path, init) => {
    if (path === "/api/projects") {
      prodStep++
      signals.push(init?.signal)
      if (prodStep === 1) return first.promise
      if (prodStep === 2) return second.promise
      if (prodStep === 3) return third.promise
      if (prodStep === 4) return jsonResponse({ seen: ["bakery-blog"] })
      return lateProject.promise
    }
    if (path === "/api/home") {
      homeStep++
      if (homeStep === 1) return homeDeferred.promise
      return jsonResponse({ ...emptyHome, seen: ["from-home"] })
    }
    return jsonResponse({ error: `unexpected ${path}` }, 404)
  })
  vi.stubGlobal("fetch", fetchSpy)

  const p1 = refreshProjects()
  const p2 = refreshProjects()
  expect(signals[0]?.aborted).toBe(true)

  second.resolve(jsonResponse({ seen: ["fresh"] }))
  await expect(p1).resolves.toEqual([])
  await expect(p2).resolves.toEqual(["fresh"])
  expect(useApp.getState().seen).toEqual(["fresh"])

  const p3 = refreshProjects()
  useApp.getState().setSession(viewerUser)
  expect(signals[2]?.aborted).toBe(true)
  expect(useApp.getState().seen).toEqual([])
  await expect(p3).resolves.toEqual([])

  const homePromise = fetchHome()
  await expect(refreshProjects()).resolves.toEqual(["bakery-blog"])
  homeDeferred.resolve(jsonResponse(emptyHome))
  await homePromise
  expect(useApp.getState().seen).toEqual(["bakery-blog"])

  const staleProd = refreshProjects()
  await fetchHome()
  expect(useApp.getState().seen).toEqual(["from-home"])
  lateProject.resolve(jsonResponse({ seen: ["stale-prod"] }))
  await expect(staleProd).resolves.toEqual(["from-home"])
  expect(useApp.getState().seen).toEqual(["from-home"])
})
