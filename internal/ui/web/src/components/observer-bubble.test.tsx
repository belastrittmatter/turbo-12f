import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter, Route, Routes, useLocation } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { Approval, ApprovalsPage, ObserverPage } from "@/api/types"
import { ObserverBubble } from "@/components/observer-bubble"
import { setObserverDrawerSlot, setObserverDrawerOpen, setObserverRoom, setObserverSlot } from "@/components/conversation/observer-slot"
import { resetAppStore } from "@/lib/store"
import { operatorUser } from "@/lib/test-utils"
import { ObserverPageView } from "@/pages/observer"

afterEach(() => {
  cleanup()
  setObserverDrawerOpen(false)
  vi.restoreAllMocks()
  resetAppStore()
})

const approval = (id: string): Approval => ({
  id,
  request: "r1",
  lane: "L1",
  role: "builder",
  harness: "omp",
  command: `rm -rf build/${id}`,
  cwd: "/work",
  asked_at: new Date().toISOString(),
  canDecide: true,
})

function serve(observer: ObserverPage, approvals: ApprovalsPage) {
  vi.spyOn(api, "get").mockImplementation((path: string) => {
    if (path === "/api/observer") return Promise.resolve(observer as never)
    if (path === "/api/approvals") return Promise.resolve(approvals as never)
    return Promise.reject(new Error(`unexpected ${path}`))
  })
}

const watching: ObserverPage = {
  on: true,
  by: "op@x.io",
  since: new Date().toISOString(),
  status: "watching",
  current: null,
  projects: [],
  conversations: [],
  availableProjects: [],
  availableConversations: [],
  profileReady: true,
  log: [
    {
      at: new Date().toISOString(),
      request: "r1",
      kind: "command",
      item: "a1",
      options: ["allow", "deny"],
      chosen: "deny",
      text: "",
      reason: "It deletes files outside the work tree.",
      evidence: ["The path is outside the repo."],
      result: "done",
      error: "",
      by: "observer",
      for: "op@x.io",
      enabled_by: "op@x.io",
    },
  ],
}

async function mount(operator = true) {
  render(
    <MemoryRouter>
      <ObserverBubble operator={operator} />
    </MemoryRouter>,
  )
  await act(async () => {})
}

function Where() {
  return <p data-testid="where">{useLocation().pathname}</p>
}

test("the bubble shows the observer status and the count of waiting commands", async () => {
  serve(watching, { pending: [approval("a"), approval("b")], recent: [] })
  await mount()
  const button = screen.getByRole("button", { name: /^Observer: Watching\. 2 commands wait for an OK$/ })
  expect(button.querySelector('[data-slot="observer-count"]')?.textContent).toBe("2")
})

test("the bubble shows no count when nothing waits and the observer is off", async () => {
  serve({ ...watching, on: false, status: "off", log: [] }, { pending: [], recent: [] })
  await mount()
  const button = screen.getByRole("button", { name: "Observer: Off" })
  expect(button.querySelector('[data-slot="observer-count"]')).toBeNull()
})

test("the bubble is a floating circle whose status dot is gray when the observer is off and green when it is on", async () => {
  serve({ ...watching, on: false, status: "off", log: [] }, { pending: [], recent: [] })
  await mount()
  const off = screen.getByRole("button", { name: "Observer: Off" })
  expect(off.className).toContain("fixed")
  expect(off.className).toContain("rounded-full")
  expect(off.querySelector('[data-slot="observer-dot"]')?.className).toContain("bg-muted-foreground")
  cleanup()
  vi.restoreAllMocks()
  serve(watching, { pending: [], recent: [] })
  await mount()
  const on = screen.getByRole("button", { name: /^Observer: Watching/ })
  expect(on.className).toContain("bg-card")
  expect(on.className).not.toContain("bg-white")
  expect(on.querySelector('[data-slot="observer-dot"]')?.className).toContain("bg-success")
})

test("the panel leads with waiting commands, then what it does now and its last decisions", async () => {
  serve({ ...watching, status: "deciding", current: { request: "r1", kind: "command", item: "a" } }, { pending: [approval("a")], recent: [] })
  await mount()
  fireEvent.click(screen.getByRole("button", { name: /^Observer: Deciding/ }))
  await act(async () => {})
  expect(await screen.findByText("rm -rf build/a")).toBeTruthy()
  expect(screen.getByText("It deletes files outside the work tree.")).toBeTruthy()
  fireEvent.click(screen.getByText("Options and evidence"))
  await act(async () => {})
  expect(screen.getByText("The path is outside the repo.")).toBeTruthy()
})

test("people who are not Operators cannot switch the observer", async () => {
  serve(watching, { pending: [], recent: [] })
  await mount(false)
  fireEvent.click(screen.getByRole("button", { name: /^Observer: Watching/ }))
  await act(async () => {})
  expect(await screen.findByText("Only an Operator can switch it on or off.")).toBeTruthy()
  expect(screen.queryByRole("button", { name: /^Watch / })).toBeNull()
})

test.each([
  { view: "popover", width: 1280 },
  { view: "sheet", width: 500 },
])("following a conversation link closes the $view", async ({ width }) => {
  vi.spyOn(window, "innerWidth", "get").mockReturnValue(width)
  serve(watching, { pending: [], recent: [] })
  render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route path="*" element={<Where />} />
      </Routes>
      <ObserverBubble operator />
    </MemoryRouter>,
  )
  await act(async () => {})
  fireEvent.click(screen.getByRole("button", { name: /^Observer: Watching/ }))
  await act(async () => {})
  expect(await screen.findByText("It deletes files outside the work tree.")).toBeTruthy()
  fireEvent.click(screen.getByRole("link", { name: "r1" }))
  await act(async () => {})
  expect(screen.getByTestId("where").textContent).toBe("/c/r1")
  await waitFor(() => expect(screen.queryByText("It deletes files outside the work tree.")).toBeNull())
})

test("shows project badges and shows only that project's decisions on /p/:project routes", async () => {
  serve(
    {
      ...watching,
      log: [
        { ...watching.log[0]!, request: "r-alpha", project: "alpha", reason: "Alpha rule matched." },
        { ...watching.log[0]!, request: "r-beta", project: "beta", item: "a2", reason: "Beta rule matched." },
      ],
    },
    { pending: [], recent: [] },
  )
  render(
    <MemoryRouter initialEntries={["/p/alpha"]}>
      <Routes>
        <Route path="*" element={<Where />} />
      </Routes>
      <ObserverBubble operator />
    </MemoryRouter>,
  )
  await act(async () => {})
  fireEvent.click(screen.getByRole("button", { name: /^Observer: Watching/ }))
  expect(await screen.findByText("Alpha rule matched.")).toBeTruthy()
  expect(screen.queryByText("Beta rule matched.")).toBeNull()
})

test("in a conversation the panel offers to watch just that conversation, and stopping drops only it", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  const base = {
    ...watching,
    availableProjects: ["alpha"],
    availableConversations: [{ id: "c-1", title: "Current flow", project: "alpha", state: "planning", done: false }],
    log: [],
  }
  serve({ ...base, on: false, status: "off", projects: [], conversations: [] }, { pending: [], recent: [] })
  render(
    <MemoryRouter initialEntries={["/c/c-1"]}>
      <ObserverBubble operator />
    </MemoryRouter>,
  )
  await act(async () => {})
  fireEvent.click(screen.getByRole("button", { name: "Observer: Off" }))
  await act(async () => {})
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Watch this conversation" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/observer", { on: "true", conversations: ["c-1"] })
  cleanup()
  vi.restoreAllMocks()

  const stopPost = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  serve({ ...base, projects: ["alpha"], conversations: ["c-1"] }, { pending: [], recent: [] })
  render(
    <MemoryRouter initialEntries={["/c/c-1"]}>
      <ObserverBubble operator />
    </MemoryRouter>,
  )
  await act(async () => {})
  fireEvent.click(screen.getByRole("button", { name: /^Observer: Watching/ }))
  await act(async () => {})
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Stop watching" }))
  })
  expect(stopPost).toHaveBeenCalledWith("/api/observer", { on: "true", projects: ["alpha"] })
})

test("in a conversation the panel shows only that conversation's waiting commands and says how many wait elsewhere", async () => {
  serve(watching, { pending: [approval("a"), { ...approval("b"), request: "r2" }], recent: [] })
  render(
    <MemoryRouter initialEntries={["/c/r1"]}>
      <ObserverBubble operator />
    </MemoryRouter>,
  )
  await act(async () => {})
  fireEvent.click(screen.getByRole("button", { name: /^Observer: Watching/ }))
  expect(await screen.findByText("rm -rf build/a")).toBeTruthy()
  expect(screen.queryByText("rm -rf build/b")).toBeNull()
  expect(screen.getByText(/1 waiting in other conversations/)).toBeTruthy()
})

test("ObserverPageView renders workspace controls, quick toggle, and open full console link in sheet", async () => {
  resetAppStore(operatorUser)
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  serve(
    {
      ...watching,
      on: false,
      status: "off",
      projects: [],
      conversations: [],
      availableProjects: ["alpha"],
      availableConversations: [{ id: "c-1", title: "Current flow", project: "alpha", state: "planning", done: false }],
      log: [
        {
          at: "2026-11-26T10:00:00Z",
          kind: "answer",
          request: "c-1",
          project: "alpha",
          item: "q1",
          options: ["Warm", "Cool"],
          text: "Answered color question",
          reason: "Matched profile",
          chosen: "Warm",
          evidence: [],
          result: "done",
          error: "",
          by: "observer",
          for: "op@x.io",
          enabled_by: "op@x.io",
        },
      ],
    },
    { pending: [], recent: [] },
  )

  render(
    <MemoryRouter initialEntries={["/observer"]}>
      <Routes>
        <Route path="/observer" element={<ObserverPageView />} />
      </Routes>
    </MemoryRouter>,
  )
  await act(async () => {})

  fireEvent.click(screen.getByText("Options and evidence"))
  expect(await screen.findByText("Answered color question")).toBeTruthy()
  await act(async () => {
    fireEvent.click(screen.getAllByRole("button", { name: "Watch all projects" })[0]!)
  })
  expect(postSpy).toHaveBeenCalledWith("/api/observer", { on: "true", projects: ["alpha"] })
})

test("where a page offers a side slot the eye docks there instead of floating, and opens the same panel", async () => {
  serve(watching, { pending: [approval("a")], recent: [] })
  const slot = document.createElement("div")
  document.body.appendChild(slot)
  setObserverSlot(slot)
  try {
    await mount()
    const button = screen.getByRole("button", { name: /^Observer: Watching/ })
    expect(slot.contains(button)).toBe(true)
    expect(button.className).not.toContain("fixed")
    expect(button.textContent).toContain("1 waiting for an OK")
    fireEvent.click(button)
    expect(await screen.findByText("Recent decisions")).toBeTruthy()
  } finally {
    setObserverSlot(null)
    slot.remove()
  }
})

test("with room beside the conversation the Observer opens as a drawer there, closes on Esc, and the choice persists", async () => {
  serve(watching, { pending: [approval("a")], recent: [] })
  const slot = document.createElement("div")
  const drawer = document.createElement("div")
  document.body.append(slot, drawer)
  setObserverSlot(slot)
  setObserverDrawerSlot(drawer)
  setObserverRoom(true)
  try {
    await mount()
    const button = screen.getByRole("button", { name: /^Observer: Watching/ })
    expect(slot.contains(button)).toBe(true)
    fireEvent.click(button)
    await act(async () => {})
    expect(drawer.textContent).toContain("rm -rf build/a")
    expect(drawer.textContent).toContain("Recent decisions")
    expect(slot.querySelector("button")).toBeNull()
    expect(window.sessionStorage.getItem("t12.observer-drawer")).toBe("1")

    fireEvent.keyDown(drawer.querySelector('[data-slot="observer-drawer"]')!, { key: "Escape" })
    await act(async () => {})
    expect(window.sessionStorage.getItem("t12.observer-drawer")).toBeNull()
    expect(drawer.querySelector('[data-slot="observer-drawer"]')?.getAttribute("data-phase")).toBe("out")
    expect(slot.querySelector("button")).toBeNull()
    await waitFor(() => expect(drawer.textContent).toBe(""))
    expect(document.activeElement).toBe(slot.querySelector("button"))
  } finally {
    setObserverRoom(false)
    setObserverDrawerSlot(null)
    setObserverSlot(null)
    slot.remove()
    drawer.remove()
  }
})
