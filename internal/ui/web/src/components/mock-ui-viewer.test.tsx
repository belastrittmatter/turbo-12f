import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, test, vi } from "vite-plus/test"

import type { MockUI } from "@/api/types"
import { MockUIViewer } from "@/components/mock-ui-viewer"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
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
