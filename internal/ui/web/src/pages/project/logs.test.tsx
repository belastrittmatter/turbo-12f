import { fireEvent, render, screen, within } from "@testing-library/react"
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

function mockRows(rows: LogsPage["rows"]) {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve({ ...page, rows, total: rows.length })) as typeof api.get)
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

test("events read in plain words and the whole row opens its conversation's logs; problems can be shown alone", async () => {
  const get = mount()
  expect(await screen.findByText("build failed on lane L1")).toBeTruthy()
  expect(screen.getByText("Problem", { selector: "span" })).toBeTruthy()
  expect(screen.getByText("Step done")).toBeTruthy()
  expect(screen.queryByText(/View logs/)).toBeNull()
  expect(within(screen.getByRole("list", { name: "Events" })).getAllByRole("link")[0]!.getAttribute("href")).toBe("/c/r-1/evidence/logs")

  fireEvent.click(screen.getByRole("button", { name: /^Problem/ }))
  expect(get.mock.calls.some(([path]) => String(path).includes("kind=problem"))).toBe(true)
})

test("raw event names and key=value payloads become plain words, with the payload kept out of sight", async () => {
  mockRows([
    { request: "r-1", title: "Menu filter", seq: 2, ts: 1700000200, kind: "lane-pr-merged", summary: "base=staging · commit=284004754883a1e55b72a1cb051ab317099d8096 · head=t12/r-1/t6 · number=21 · repo=acme/bakery" },
    { request: "r-1", title: "Menu filter", seq: 1, ts: 1700000100, kind: "decision-outcome", summary: "dy-language" },
  ])
  render(
    <MemoryRouter initialEntries={["/p/bakery-blog/logs"]}>
      <Routes>
        <Route path="/p/:project/logs" element={<ProjectLogsPage />} />
      </Routes>
    </MemoryRouter>,
  )
  expect(await screen.findByText("Part merged")).toBeTruthy()
  expect(screen.getByText("#21 into staging")).toBeTruthy()
  expect(screen.queryByText(/284004754883/)).toBeNull()
  expect(screen.getByText("Decision")).toBeTruthy()
  expect(screen.getByText("dy-language").className).toContain("font-mono")
  expect(screen.queryByText("Lane pr merged")).toBeNull()
})
