import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { afterEach, expect, test, vi } from "vite-plus/test"

import type { MockUI } from "@/api/types"
import { focusablesIn } from "@/lib/modal-focus"
import { MockUIStudio } from "@/components/mock-ui-studio"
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
  fireEvent.keyDown(screen.getByRole("button", { name: "Design: Dark" }), { key: "Escape" })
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
  expect(screen.getByText("Click anywhere on the page to drop a pin")).toBeTruthy()
  fireEvent.keyDown(dialog(), { key: "Escape" })
  expect(screen.queryByText("Click anywhere on the page to drop a pin")).toBeNull()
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
  fireEvent.click(screen.getByRole("button", { name: "Comment mode" }))
  const note = screen.getByLabelText("Change for the whole mock")
  fireEvent.keyDown(note, { key: "ArrowRight" })
  fireEvent.keyDown(note, { key: "c" })
  expect(frameSrc()).toContain("screen=tasks-matrix")
  expect(screen.getByText("Click anywhere on the page to drop a pin")).toBeTruthy()
  fireEvent.keyDown(dialog(), { key: "c", ctrlKey: true })
  expect(screen.getByText("Click anywhere on the page to drop a pin")).toBeTruthy()
  fireEvent.keyDown(dialog(), { key: "c" })
  expect(screen.queryByText("Click anywhere on the page to drop a pin")).toBeNull()
  fireEvent.keyDown(dialog(), { key: "c" })
  expect(screen.getByText("Click anywhere on the page to drop a pin")).toBeTruthy()
})

test("Tab stays inside the viewer: past the last control it wraps to the first and back", () => {
  openTwo()

  let items = focusablesIn(dialog())
  const first = items[0]!
  const last = items[items.length - 1]!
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
  expect(items.indexOf(document.activeElement as HTMLElement)).toBe((items.indexOf(frame) + 1) % items.length)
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

test("the design is one menu with a preview of each, kept for this conversation and not for another", async () => {
  const first = openTwo()
  expect(frameSrc()).not.toContain("design=")
  fireEvent.click(screen.getByRole("button", { name: "Design: Dark" }))
  const light = await screen.findByRole("menuitemradio", { name: /Light/ })
  expect(screen.getByRole("menuitemradio", { name: /Dark/ }).getAttribute("aria-checked")).toBe("true")
  expect(screen.getByRole("menuitemradio", { name: /Project colours/ })).toBeTruthy()
  expect(screen.getByRole("menuitemradio", { name: /Dark/ }).textContent).toContain("Suggested for this project")
  fireEvent.click(light)
  await waitFor(() => expect(frameSrc()).toContain("screen=tasks-matrix&device=desktop&rev=2&design=paddock"))
  expect(screen.getByRole("button", { name: "Design: Light" })).toBeTruthy()
  expect(window.localStorage.getItem("t12.mock-design.r-1")).toBe("paddock")
  first.unmount()
  openTwo(() => {}, "r-1")
  expect(frameSrc()).toContain("design=paddock")
  cleanup()
  openTwo(() => {}, "r-2")
  expect(frameSrc()).not.toContain("design=")
  fireEvent.click(screen.getByRole("button", { name: "Design: Dark" }))
  fireEvent.click(await screen.findByRole("menuitemradio", { name: /Project colours/ }))
  await waitFor(() => expect(window.localStorage.getItem("t12.mock-design.r-2")).toBe("brand"))
  cleanup()
  openTwo(() => {}, "r-2")
  fireEvent.click(screen.getByRole("button", { name: "Design: Project colours" }))
  fireEvent.click(await screen.findByRole("menuitemradio", { name: /Dark/ }))
  await waitFor(() => expect(window.localStorage.getItem("t12.mock-design.r-2")).toBeNull())
})

test("a design that is not one of ours is not taken from storage, and the retired pit wall becomes the dark design", () => {
  window.localStorage.setItem("t12.mock-design.r-1", "neon;drop")
  openTwo()
  expect(frameSrc()).not.toContain("design=")
  cleanup()
  window.localStorage.setItem("t12.mock-design.r-1", "pitwall")
  openTwo()
  expect(frameSrc()).toContain("design=circuit")
  expect(window.localStorage.getItem("t12.mock-design.r-1")).toBe("circuit")
})

test("the screen is one control: a menu of the screens between previous and next", async () => {
  openTwo()
  const prev = screen.getByRole("button", { name: "Previous screen" }) as HTMLButtonElement
  const next = screen.getByRole("button", { name: "Next screen" }) as HTMLButtonElement
  expect(prev.disabled).toBe(true)
  fireEvent.click(next)
  expect(frameSrc()).toContain("screen=daily-schedule")
  fireEvent.click(screen.getByRole("button", { name: "Screen: Daily Schedule" }))
  fireEvent.click(await screen.findByRole("menuitemradio", { name: "Budget Planner" }))
  await waitFor(() => expect(frameSrc()).toContain("screen=budget-planner"))
  expect((screen.getByRole("button", { name: "Next screen" }) as HTMLButtonElement).disabled).toBe(true)
})

const withComments: MockUI = {
  ...twoScreens,
  comments: [
    { id: "c1", n: 1, screen: "tasks-matrix", device: "desktop", selector: "h1", x: 0.1, y: 0.1, pageX: 0.1, pageY: 0.1, viewW: 1280, viewH: 800, note: "Make the title gold", by: "lan@example.com", at: 1, resolved: false, submitted: false },
  ],
}

test("the comments panel is closed until comment mode is on or the mock has comments", () => {
  openTwo()
  expect(screen.queryByRole("complementary", { name: "Comments" })).toBeNull()
  expect(screen.queryByLabelText("Change for the whole mock")).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Comment mode" }))
  const panel = screen.getByRole("complementary", { name: "Comments" })
  expect(within(panel).getByLabelText("Change for the whole mock")).toBeTruthy()
  fireEvent.click(within(panel).getByRole("button", { name: "Hide comments" }))
  expect(screen.queryByRole("complementary", { name: "Comments" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Comment mode" }))
  expect(screen.queryByRole("complementary", { name: "Comments" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Comment mode" }))
  expect(screen.getByRole("complementary", { name: "Comments" })).toBeTruthy()
})

test("a mock with comments opens its panel and shows the count on the comment toggle", () => {
  render(<MockUIViewer id="r-1" mockUI={withComments} disabled={false} canApprove={false} run={async () => true} onSendFeedback={() => {}} onClose={() => {}} />)
  const toggle = screen.getByRole("button", { name: "Comment mode, 1 comment" })
  expect(toggle.textContent).toContain("1")
  const panel = screen.getByRole("complementary", { name: "Comments" })
  expect(within(panel).getByText("Make the title gold")).toBeTruthy()
  expect(within(panel).getByRole("button", { name: /Send 1 to factory/ })).toBeTruthy()
  fireEvent.click(within(panel).getByRole("button", { name: "Hide comments" }))
  expect(screen.queryByRole("complementary", { name: "Comments" })).toBeNull()
})

test("the bar is calm: keyboard hints live behind a question mark and Approve is the primary button", async () => {
  render(<MockUIViewer id="r-1" mockUI={twoScreens} disabled={false} canApprove run={async () => true} onSendFeedback={() => {}} onClose={() => {}} />)
  expect(screen.queryByText("Previous or next screen")).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Keyboard shortcuts" }))
  expect(await screen.findByText("Previous or next screen")).toBeTruthy()
  const approve = screen.getByRole("button", { name: "Approve Mock UI" })
  expect(approve.className).toContain("bg-primary")
  expect(approve.className).not.toContain("bg-success")
})

test("Escape inside an open menu closes the menu, not the viewer", async () => {
  const onClose = vi.fn()
  openTwo(onClose)
  fireEvent.click(screen.getByRole("button", { name: "Design: Dark" }))
  const item = await screen.findByRole("menuitemradio", { name: /Light/ })
  fireEvent.keyDown(item, { key: "Escape" })
  expect(onClose).not.toHaveBeenCalled()
})

test("a mock that cannot be approved here says so instead of leaving the bar bare", () => {
  openTwo()
  expect(screen.queryByRole("button", { name: "Approve Mock UI" })).toBeNull()
  expect(screen.getByText("Not approved yet")).toBeTruthy()
  cleanup()
  render(<MockUIViewer id="r-1" mockUI={{ ...twoScreens, approved: true }} disabled={false} canApprove run={async () => true} onSendFeedback={() => {}} onClose={() => {}} />)
  expect(screen.getByText("Approved")).toBeTruthy()
  expect(screen.queryByText("Not approved yet")).toBeNull()
})

test("whole-mock change input prefixes mock redraw intent and explains wireframe placeholder limits via aria-describedby", () => {
  const onSendFeedback = vi.fn()
  render(<MockUIViewer id="r-1" mockUI={withComments} disabled={false} canApprove={false} run={async () => true} onSendFeedback={onSendFeedback} onClose={() => {}} />)
  const input = screen.getByLabelText("Change for the whole mock")
  const hintId = input.getAttribute("aria-describedby")
  expect(hintId).toBeTruthy()
  const hint = document.getElementById(hintId!)
  expect(hint?.textContent).toContain("Reference images pasted in chat guide layout, colors, and copy")
  expect(hint?.textContent).toContain("placeholder plates")

  fireEvent.change(input, { target: { value: "Make the header calmer" } })
  fireEvent.submit(input.closest("form")!)
  expect(onSendFeedback).toHaveBeenCalledWith("Update the mock UI: Make the header calmer")
})

test("MockUIStudio preview card explains reference image limits alongside placeholder wireframes", () => {
  render(
    <MockUIStudio
      id="r-1"
      mockUI={twoScreens}
      canApprove={false}
      disabled={false}
      run={async () => true}
      onSendFeedback={() => {}}
      onSkipToPlan={() => {}}
    />,
  )
  expect(screen.getByText(/Reference images pasted in chat guide layout, colors, and copy/)).toBeTruthy()
  expect(screen.getByText(/placeholder plates/)).toBeTruthy()
})
