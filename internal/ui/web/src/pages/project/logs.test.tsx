import { fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { LogsPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
import { ProjectLogsPage } from "@/pages/project/logs"

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

const page: LogsPage = {
  project: "bakery-blog",
  total: 2,
  offset: 0,
  limit: 50,
  conversation: "",
  kind: "",
  rows: [
    { request: "r-1", title: "Menu filter", seq: 2, ts: 1700000200, kind: "problem", summary: "build failed on lane L1" },
    { request: "r-1", title: "Menu filter", seq: 1, ts: 1700000100, kind: "step-done", summary: "plan written" },
  ],
  kinds: [
    { kind: "problem", count: 1 },
    { kind: "step-done", count: 1 },
  ],
  conversations: [{ id: "r-1", title: "Menu filter", count: 2 }],
}

function mount() {
  const get = vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(page)) as typeof api.get)
  render(
    <MemoryRouter initialEntries={["/p/bakery-blog/logs"]}>
      <Routes>
        <Route path="/p/:project/logs" element={<ProjectLogsPage />} />
      </Routes>
    </MemoryRouter>,
  )
  return get
}

test("events read in plain words, each with the way to its conversation's logs, and problems can be shown alone", async () => {
  const get = mount()
  expect(await screen.findByText("build failed on lane L1")).toBeTruthy()
  expect(screen.getByText("Problem", { selector: "span" })).toBeTruthy()
  expect(screen.getByText("Step done")).toBeTruthy()
  expect(screen.getAllByRole("link", { name: /View logs/ })[0]!.getAttribute("href")).toBe("/c/r-1/evidence/logs")

  fireEvent.click(screen.getByRole("button", { name: /^Problem/ }))
  expect(get.mock.calls.some(([path]) => String(path).includes("kind=problem"))).toBe(true)
})
