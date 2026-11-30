import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import type { FlowGraphPage, StepNode } from "@/api/types"
import { FactoryDiagram } from "@/components/factory-diagram"

class MockResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}

class MockEventSource {
  static latest: MockEventSource | null = null
  url: string
  onopen: ((ev: Event) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  listeners = new Map<string, ((ev: MessageEvent) => void)[]>()
  closed = false

  constructor(url: string) {
    this.url = url
    MockEventSource.latest = this
  }

  addEventListener(type: string, fn: EventListenerOrEventListenerObject) {
    if (typeof fn !== "function") return
    const list = this.listeners.get(type) ?? []
    list.push(fn as (ev: MessageEvent) => void)
    this.listeners.set(type, list)
  }

  emitGraph(payload: FlowGraphPage) {
    const ev = new MessageEvent("graph", { data: JSON.stringify(payload) })
    for (const fn of this.listeners.get("graph") ?? []) fn(ev)
  }

  close() {
    this.closed = true
  }
}

function mkStep(id: string, status: StepNode["status"] = "pending", extra: Partial<StepNode> = {}): StepNode {
  return {
    id,
    role: id,
    status,
    attempts: status === "pending" ? 0 : 1,
    done: [],
    notDone: [],
    findings: [],
    findingCount: 0,
    seconds: 0,
    usd: 0,
    tokens: 0,
    started: 0,
    ended: 0,
    ...extra,
  }
}

function sampleGraph(seq = 5): FlowGraphPage {
  const steps = ["analyze", "engineer", "qc", "ui-check", "deslop", "red-team", "code-review", "merge-policy", "merge", "deploy-dry-run", "sre"].map(
    (id) => {
      if (id === "analyze") return mkStep(id, "done", { did: "Mapped criteria.", seconds: 12 })
      if (id === "engineer") return mkStep(id, "done", { did: "Implemented form.", seconds: 35 })
      if (id === "qc") {
        return mkStep(id, "running", {
          did: "Running unit tests.",
          findingCount: 1,
          findings: [{ id: "f1", severity: "blocking", rule: "unit", path: "src/app.ts", line: 10, message: "Missing test assertion" }],
        })
      }
      return mkStep(id, "pending")
    },
  )
  return {
    id: "r-20261124-100000-aaaa",
    detailed: true,
    title: "Bakery blog",
    job: "run",
    working: true,
    paused: null,
    stopped: null,
    lastSeq: seq,
    active: true,
    pre: [
      { id: "human", role: "human", label: "Request", status: "done", detail: "Confirmed", seconds: 0, usd: 0, tokens: 0 },
      { id: "context", role: "context-creator", label: "Context", status: "done", detail: "Spec confirmed", seconds: 5, usd: 0.02, tokens: 800 },
      { id: "strategist", role: "strategist", label: "Strategy", status: "done", detail: "1 lane", seconds: 1, usd: 0, tokens: 0 },
    ],
    lanes: [
      {
        id: "t1",
        title: "Home page",
        type: "feature",
        state: "Being checked",
        reason: "",
        merged: false,
        dependsOn: [],
        splitInto: [],
        steps,
        rework: [],
        cost: { tokens: 800, usd: 0.02, seconds: 47 },
      },
    ],
    post: [
      { id: "release", role: "release", label: "Release", status: "pending", detail: "Waiting for lanes", seconds: 0, usd: 0, tokens: 0 },
      { id: "bugbash", role: "bugbash", label: "Bug bash", status: "pending", detail: "After release", seconds: 0, usd: 0, tokens: 0 },
      { id: "live", role: "live", label: "Live", status: "pending", detail: "Not released yet", seconds: 0, usd: 0, tokens: 0 },
    ],
  }
}

beforeEach(() => {
  vi.stubGlobal("ResizeObserver", MockResizeObserver)
  vi.stubGlobal("EventSource", MockEventSource)
  MockEventSource.latest = null
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

test("renders stages, lanes, steps, opens inspector drawer on click, toggles fullscreen, and notifies on seq advance", async () => {
  const onSeqAdvance = vi.fn()
  render(
    <MemoryRouter>
      <FactoryDiagram id="r-20261124-100000-aaaa" detailed onSeqAdvance={onSeqAdvance} />
    </MemoryRouter>,
  )

  const es = MockEventSource.latest
  expect(es?.url).toBe("/api/c/r-20261124-100000-aaaa/stream?view=detailed")

  await act(async () => {
    es?.emitGraph(sampleGraph(5))
  })

  expect(screen.getByText("Request")).toBeTruthy()
  expect(screen.getByText("Context")).toBeTruthy()
  expect(screen.getByText("Strategy")).toBeTruthy()
  expect(screen.getByText("Home page")).toBeTruthy()
  expect(screen.getByText("Release")).toBeTruthy()
  expect(screen.getByText("Bug bash")).toBeTruthy()
  expect(screen.getByRole("button", { name: /Live/i })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Focus active" })).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /Tests/i }))
  expect(await screen.findByText("Running unit tests.")).toBeTruthy()
  expect(screen.getByText("Missing test assertion")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: "Close" }))
  fireEvent.click(screen.getByRole("button", { name: "Fullscreen" }))
  expect(screen.getByRole("button", { name: "Exit fullscreen" })).toBeTruthy()
  expect(screen.getByRole("dialog", { name: "Live pipeline" })).toBeTruthy()
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Exit fullscreen" }))

  fireEvent.keyDown(window, { key: "Escape" })
  expect(screen.getByRole("button", { name: "Fullscreen" })).toBeTruthy()
  expect(screen.queryByRole("dialog", { name: "Live pipeline" })).toBeNull()
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Fullscreen" }))

  expect(onSeqAdvance).not.toHaveBeenCalled()
  await act(async () => {
    es?.emitGraph(sampleGraph(6))
  })
  expect(onSeqAdvance).toHaveBeenCalledTimes(1)

  const finished = sampleGraph(7)
  finished.active = false
  finished.working = false
  for (const l of finished.lanes) {
    for (const s of l.steps) s.status = "done"
  }
  for (const st of finished.post) {
    st.status = st.id === "release" ? "done" : "parked"
  }
  await act(async () => {
    es?.emitGraph(finished)
  })
  expect(screen.queryByRole("button", { name: "Focus active" })).toBeNull()
})

test("preview variant hides compact zoom steppers while keeping focus, fit, fullscreen and drawer", async () => {
  render(
    <MemoryRouter>
      <FactoryDiagram id="r-20261124-100000-aaaa" detailed variant="preview" />
    </MemoryRouter>,
  )

  const es = MockEventSource.latest
  expect(es?.url).toBe("/api/c/r-20261124-100000-aaaa/stream")

  await act(async () => {
    es?.emitGraph(sampleGraph(5))
  })

  expect(screen.queryByRole("button", { name: "Zoom in" })).toBeNull()
  expect(screen.getByRole("button", { name: "Focus active" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Fit diagram" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Fullscreen" })).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /Checks/i }))
  expect(await screen.findByText("Steps in this stage")).toBeTruthy()
})

test("retry reopens EventSource after initial failure and polling continues after a transient fetch error", async () => {
  const fetchMock = vi.fn().mockRejectedValueOnce(new TypeError("offline")).mockResolvedValue(
    new Response(JSON.stringify(sampleGraph(9)), { status: 200, headers: { "Content-Type": "application/json" } }),
  )
  vi.stubGlobal("fetch", fetchMock)

  render(
    <MemoryRouter>
      <FactoryDiagram id="r-20261124-100000-aaaa" detailed={false} />
    </MemoryRouter>,
  )

  const firstES = MockEventSource.latest
  expect(firstES).not.toBeNull()
  await act(async () => {
    firstES?.onerror?.(new Event("error"))
    await Promise.resolve()
  })

  const retryBtn = await screen.findByRole("button", { name: "Retry" })
  fireEvent.click(retryBtn)

  const reopenedES = MockEventSource.latest
  expect(reopenedES).not.toBe(firstES)
  await act(async () => {
    reopenedES?.emitGraph(sampleGraph(10))
  })
  expect(screen.getByText("Home page")).toBeTruthy()

  cleanup()
  vi.useFakeTimers()
  vi.stubGlobal("EventSource", undefined)
  const pollFetch = vi
    .fn()
    .mockResolvedValueOnce(new Response(JSON.stringify(sampleGraph(1)), { status: 200, headers: { "Content-Type": "application/json" } }))
    .mockRejectedValueOnce(new TypeError("temporary failure"))
    .mockResolvedValueOnce(new Response(JSON.stringify(sampleGraph(2)), { status: 200, headers: { "Content-Type": "application/json" } }))
  vi.stubGlobal("fetch", pollFetch)

  render(
    <MemoryRouter>
      <FactoryDiagram id="r-20261124-100000-aaaa" detailed={false} />
    </MemoryRouter>,
  )

  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
  })
  expect(pollFetch).toHaveBeenCalledTimes(1)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(5000)
  })
  expect(pollFetch).toHaveBeenCalledTimes(2)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(5000)
  })
  expect(pollFetch).toHaveBeenCalledTimes(3)
  vi.useRealTimers()
})

test("fullscreen pipeline stays interactive while the stream is reconnecting", async () => {
  vi.stubGlobal("fetch", vi.fn().mockReturnValue(new Promise(() => {})))
  const { container } = render(
    <MemoryRouter>
      <FactoryDiagram id="r-20261124-100000-aaaa" detailed />
    </MemoryRouter>,
  )
  const es = MockEventSource.latest
  await act(async () => {
    es?.emitGraph(sampleGraph(5))
  })
  await act(async () => {
    es?.onerror?.(new Event("error"))
  })
  expect(screen.queryByText("Reconnecting")).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Fullscreen" }))
  const dialog = screen.getByRole("dialog", { name: "Live pipeline" })
  expect(dialog.closest("[inert]")).toBeNull()
  expect(container.hasAttribute("inert")).toBe(true)

  const percent = () => screen.getByText(/^\d+%$/).textContent
  const before = percent()
  fireEvent.click(screen.getByRole("button", { name: "Zoom in" }))
  expect(percent()).not.toBe(before)
  fireEvent.click(screen.getByRole("button", { name: "Fit diagram" }))
  fireEvent.click(screen.getByRole("button", { name: "Focus active" }))
  fireEvent.click(screen.getByRole("button", { name: /Tests/i }))
  expect(await screen.findByText("Running unit tests.")).toBeTruthy()
})

test("when the stream ends the diagram keeps refreshing by polling and shows when it was last updated", async () => {
  vi.useFakeTimers()
  const fetchMock = vi
    .fn()
    .mockResolvedValueOnce(new Response(JSON.stringify(sampleGraph(6)), { status: 200, headers: { "Content-Type": "application/json" } }))
    .mockResolvedValue(new Response(JSON.stringify(sampleGraph(7)), { status: 200, headers: { "Content-Type": "application/json" } }))
  vi.stubGlobal("fetch", fetchMock)

  render(
    <MemoryRouter>
      <FactoryDiagram id="r-20261124-100000-aaaa" detailed={false} />
    </MemoryRouter>,
  )
  const es = MockEventSource.latest
  await act(async () => {
    es?.emitGraph(sampleGraph(5))
  })
  expect(screen.queryByText(/^Updated/)).toBeNull()

  await act(async () => {
    es?.onerror?.(new Event("error"))
  })
  expect(es?.closed).toBe(true)
  expect(screen.queryByText("Reconnecting")).toBeNull()
  expect(screen.getByText("Updated just now")).toBeTruthy()
  expect(fetchMock).not.toHaveBeenCalled()

  await act(async () => {
    await vi.advanceTimersByTimeAsync(5000)
  })
  expect(fetchMock).toHaveBeenCalledTimes(1)
  expect(MockEventSource.latest).toBe(es)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(5000)
  })
  expect(fetchMock).toHaveBeenCalledTimes(2)
  vi.useRealTimers()
})
