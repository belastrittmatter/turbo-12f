import { act, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { StoragePage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
import { ProjectStoragePage } from "@/pages/project/storage"

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

const page: StoragePage = {
  project: "shop",
  total: 117440512,
  partial: false,
  diskFree: 5000000000,
  diskTotal: 8000000000,
  canClean: true,
  items: [
    { key: "worktrees", label: "Worktrees", detail: "Working copies.", bytes: 0, files: 0, cleanable: false, blocked: "" },
    { key: "evidence", label: "Evidence", detail: "Command output kept as proof.", bytes: 100000000, files: 6000, cleanable: false, blocked: "" },
    { key: "caches", label: "Build cache", detail: "Compiler cache.", bytes: 5000000, files: 40, cleanable: true, blocked: "" },
  ],
  conversations: [{ id: "r-1", title: "Add reviews", bytes: 4000 }],
}

function renderPage(url = "/p/shop/storage") {
  return render(
    <MemoryRouter initialEntries={[url]}>
      <Routes>
        <Route path="/p/:project/storage" element={<ProjectStoragePage />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("ProjectStoragePage shows what takes the space, hides empty folders, and clears the cache", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(page)) as typeof api.get)
  const post = vi.spyOn(api, "post").mockImplementation((() => Promise.resolve({ notice: "Cleared." })) as typeof api.post)
  renderPage()

  expect(await screen.findByText("Evidence")).toBeTruthy()
  expect(screen.getByText("112 MB")).toBeTruthy()
  expect(screen.getByText("4.7 GB")).toBeTruthy()
  expect(screen.getByText("of 7.5 GB")).toBeTruthy()
  expect(screen.getByText("95.4 MB")).toBeTruthy()
  expect(screen.queryByText("Worktrees")).toBeNull()
  expect(screen.queryByText("Add reviews")).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Clear cache" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Clear cache", hidden: false }).then((b) => b))
  })
  expect(post).toHaveBeenCalledWith("/api/p/shop/storage/cleanup", { target: "caches" })
})

test("ProjectStoragePage lists every folder and each conversation in Detailed", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(page)) as typeof api.get)
  renderPage("/p/shop/storage?view=detailed")

  expect(await screen.findByText("Worktrees")).toBeTruthy()
  expect(screen.getByRole("link", { name: "Add reviews" }).getAttribute("href")).toBe("/c/r-1")
})
