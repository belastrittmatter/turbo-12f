import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { afterEach, expect, test, vi } from "vite-plus/test"

import type { MockUI } from "@/api/types"
import { focusablesIn } from "@/lib/modal-focus"
import { MockUIViewer } from "@/components/mock-ui-viewer"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  window.localStorage.clear()
})

const mock: MockUI = {
  title: "Proactive Planner",
  summary: "",
  projectType: "",
  look: "",
  design: "",
  template: "dashboard",
  mood: "calm",
  brand: "Proactive Planner",
  rev: 2,
  designed: true,
  palette: ["#FFFFFF", "#4F46E5", "#0F172A", "#4F46E5"],
  screens: [{ id: "tasks-matrix", name: "Tasks & Matrix", description: "", requirements: [], scenarios: [] }],
  comments: [],
  pending: 0,
  approved: false,
} as unknown as MockUI

function open() {
  render(<MockUIViewer id="r-1" mockUI={mock} disabled={false} canApprove={false} run={async () => true} onSendFeedback={() => {}} onClose={() => {}} />)
}

const twoScreens: MockUI = {
  ...mock,
  screens: [
    { id: "tasks-matrix", name: "Tasks & Matrix", description: "", requirements: [], scenarios: [] },
    { id: "daily-schedule", name: "Daily Schedule", description: "", requirements: [], scenarios: [] },
    { id: "budget-planner", name: "Budget Planner", description: "", requirements: [], scenarios: [] },
  ],
}

function openTwo(onClose = () => {}, id = "r-1") {
  return render(<MockUIViewer id={id} mockUI={twoScreens} disabled={false} canApprove={false} run={async () => true} onSendFeedback={() => {}} onClose={onClose} />)
}

const frameSrc = () => (document.querySelector("iframe") as HTMLIFrameElement).src
const dialog = () => screen.getByRole("dialog", { name: "Mock UI viewer" })

function pageSays(key: string) {
  const frame = document.querySelector("iframe") as HTMLIFrameElement
  act(() => {
    window.dispatchEvent(new MessageEvent("message", { data: { t12: 1, type: "key", key }, source: frame.contentWindow }))
  })
}

test("a page that never says it is drawn is called out with a way to reload it, instead of staying a blank rectangle", () => {
  vi.useFakeTimers()
  open()
  expect(screen.queryByRole("alert")).toBeNull()
  act(() => {
    vi.advanceTimersByTime(6100)
  })
  const alert = screen.getByRole("alert")
  expect(alert.textContent).toContain("has not answered")
  const frame = document.querySelector("iframe") as HTMLIFrameElement
  fireEvent.click(screen.getByRole("button", { name: "Reload" }))
  expect(screen.queryByRole("alert")).toBeNull()
  expect(document.querySelector("iframe")).not.toBe(frame)
  expect((document.querySelector("iframe") as HTMLIFrameElement).src).toContain("/api/c/r-1/mock-ui/frame?screen=tasks-matrix&device=desktop&rev=2")
})

test("a page that reports it is drawn never shows the notice", () => {
  vi.useFakeTimers()
  open()
  const frame = document.querySelector("iframe") as HTMLIFrameElement
  act(() => {
    window.dispatchEvent(new MessageEvent("message", { data: { t12: 1, type: "ready" }, source: frame.contentWindow }))
    vi.advanceTimersByTime(7000)
  })
  expect(screen.queryByRole("alert")).toBeNull()
})

test("Escape closes the viewer, from anywhere in it", () => {
  const onClose = vi.fn()
  openTwo(onClose)
  fireEvent.keyDown(screen.getByRole("button", { name: "Close viewer" }), { key: "Escape" })
  expect(onClose).toHaveBeenCalledTimes(1)
  fireEvent.keyDown(screen.getByLabelText("Change for the whole mock"), { key: "Escape" })
  expect(onClose).toHaveBeenCalledTimes(2)
})

test("Escape pressed inside the mock page closes the viewer too, and a page that is not the mock cannot", () => {
  const onClose = vi.fn()
  openTwo(onClose)
  act(() => {
    window.dispatchEvent(new MessageEvent("message", { data: { t12: 1, type: "key", key: "Escape" }, source: window }))
  })
  expect(onClose).not.toHaveBeenCalled()
  pageSays("Escape")
  expect(onClose).toHaveBeenCalledTimes(1)
})

test("Escape first leaves comment mode and only then closes", () => {
  const onClose = vi.fn()
  openTwo(onClose)
  fireEvent.click(screen.getByRole("button", { name: /Comment mode/ }))
  expect(screen.getByText(/drop a pin/)).toBeTruthy()
  fireEvent.keyDown(dialog(), { key: "Escape" })
  expect(screen.queryByText(/drop a pin/)).toBeNull()
  expect(onClose).not.toHaveBeenCalled()
  fireEvent.keyDown(dialog(), { key: "Escape" })
  expect(onClose).toHaveBeenCalledTimes(1)
})

test("the arrow keys switch screens, in the viewer and inside the mock page, and stop at the ends", () => {
  openTwo()
  expect(frameSrc()).toContain("screen=tasks-matrix")
  fireEvent.keyDown(dialog(), { key: "ArrowLeft" })
  expect(frameSrc()).toContain("screen=tasks-matrix")
  fireEvent.keyDown(dialog(), { key: "ArrowRight" })
  expect(frameSrc()).toContain("screen=daily-schedule")
  pageSays("ArrowRight")
  expect(frameSrc()).toContain("screen=budget-planner")
  fireEvent.keyDown(dialog(), { key: "ArrowRight" })
  expect(frameSrc()).toContain("screen=budget-planner")
  fireEvent.keyDown(dialog(), { key: "ArrowLeft" })
  expect(frameSrc()).toContain("screen=daily-schedule")
})

test("shortcuts are ignored while typing", () => {
  openTwo()
  const note = screen.getByLabelText("Change for the whole mock")
  fireEvent.keyDown(note, { key: "ArrowRight" })
  fireEvent.keyDown(note, { key: "c" })
  expect(frameSrc()).toContain("screen=tasks-matrix")
  expect(screen.queryByText(/drop a pin/)).toBeNull()
  const picker = screen.getByLabelText("Screen")
  fireEvent.keyDown(picker, { key: "ArrowRight" })
  expect(frameSrc()).toContain("screen=tasks-matrix")
  fireEvent.keyDown(dialog(), { key: "c" })
  expect(screen.getByText(/drop a pin/)).toBeTruthy()
  fireEvent.keyDown(dialog(), { key: "c", ctrlKey: true })
  expect(screen.getByText(/drop a pin/)).toBeTruthy()
})

test("Tab stays inside the viewer: past the last control it wraps to the first and back", () => {
  openTwo()

  let items = focusablesIn(dialog())
  const first = items[0]!
  const last = items[items.length - 1]!
  expect(last.getAttribute("aria-label")).toBe("Change for the whole mock")
  last.focus()
  fireEvent.keyDown(last, { key: "Tab" })
  expect(document.activeElement).toBe(first)
  first.focus()
  fireEvent.keyDown(first, { key: "Tab", shiftKey: true })
  expect(document.activeElement).toBe(last)
  const frame = document.querySelector("iframe") as HTMLIFrameElement
  items = focusablesIn(dialog())
  act(() => {
    window.dispatchEvent(new MessageEvent("message", { data: { t12: 1, type: "tab", shift: false }, source: frame.contentWindow }))
  })
  expect(items.indexOf(document.activeElement as HTMLElement)).toBe(items.indexOf(frame) + 1)
})

test("focus goes into the viewer, the page behind it cannot be reached, and focus returns to what opened it", () => {
  const { unmount } = render(
    <>
      <button type="button">Open mock viewer</button>
      <main id="app-behind">page</main>
    </>,
  )
  const opener = screen.getByRole("button", { name: "Open mock viewer" })
  opener.focus()
  const viewer = openTwo()
  expect(document.activeElement).toBe(within(dialog()).getByRole("button", { name: "Close viewer" }))
  expect(opener.closest("[inert]")).not.toBeNull()
  viewer.unmount()
  expect(opener.closest("[inert]")).toBeNull()
  expect(document.activeElement).toBe(opener)
  unmount()
})

test("the design is chosen in the viewer, kept for this conversation and not for another", () => {
  const first = openTwo()
  expect(frameSrc()).not.toContain("design=")
  expect(screen.getByRole("button", { name: "Suggested" }).getAttribute("aria-pressed")).toBe("true")
  fireEvent.click(screen.getByRole("button", { name: "Paddock" }))
  expect(frameSrc()).toContain("screen=tasks-matrix&device=desktop&rev=2&design=paddock")
  expect(screen.getByRole("button", { name: "Paddock" }).getAttribute("aria-pressed")).toBe("true")
  expect(window.localStorage.getItem("t12.mock-design.r-1")).toBe("paddock")
  first.unmount()
  openTwo(() => {}, "r-1")
  expect(frameSrc()).toContain("design=paddock")
  cleanup()
  openTwo(() => {}, "r-2")
  expect(frameSrc()).not.toContain("design=")
  fireEvent.click(screen.getByRole("button", { name: "Suggested" }))
  expect(window.localStorage.getItem("t12.mock-design.r-2")).toBeNull()
})

test("a design that is not one of ours is not taken from storage", () => {
  window.localStorage.setItem("t12.mock-design.r-1", "neon;drop")
  openTwo()
  expect(frameSrc()).not.toContain("design=")
})
