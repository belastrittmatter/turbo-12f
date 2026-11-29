import { act, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { DeploymentsPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
import { ProjectAnalyticsPage } from "@/pages/project/analytics"
import { ProjectDeploymentsPage } from "@/pages/project/deployments"
import { healthyProjectPage } from "@/pages/project/test-fixtures"

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

const deployments: DeploymentsPage = {
  project: "bakery-blog",
  target: "no cloud account, so a merge promotes as a dry run (decision H10)",
  preview: { running: true, url: "http://127.0.0.1:8800", other: "", failed: "" },
  live: { tree: "aaaa1111bbbb", commit: "cccc2222dddd", deployer: "dry-run only", outcome: "promoted", at: 1699995000 },
  promotions: [
    { tree: "aaaa1111bbbb", commit: "cccc2222dddd", deployer: "dry-run only", outcome: "promoted", at: 1699995000 },
    { tree: "eeee3333ffff", commit: "99990000aaaa", deployer: "dry-run only", outcome: "failed", class: "transient", detail: "deploy exited 1", at: 1699990000 },
  ],
  builds: [{ tree: "aaaa1111bbbb", commit: "cccc2222dddd", request: "r-20261125-090000-aa00", at: 1699994000 }],
  releases: [{ request: "r-20261125-090000-aa00", title: "Initial release v1", by: "alice@example.com", at: 1699995000, promotion: "merged" }],
}

test("ProjectDeploymentsPage shows production, preview, promotion history and releases the project's release gate", async () => {
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog/deployments") return Promise.resolve(deployments)
    if (path === "/api/p/bakery-blog") return Promise.resolve(healthyProjectPage)
    return Promise.reject(new Error(`unexpected GET ${path}`))
  }) as typeof api.get)
  const postSpy = vi.spyOn(api, "post").mockImplementation((() => Promise.resolve({ ok: true })) as typeof api.post)

  render(
    <MemoryRouter initialEntries={["/p/bakery-blog/deployments"]}>
      <Routes>
        <Route path="/p/:project/deployments" element={<ProjectDeploymentsPage />} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByText("Promotion history")).toBeTruthy()
  expect(screen.getByText("Live")).toBeTruthy()
  expect(screen.getByText("Running")).toBeTruthy()
  expect(screen.getByText("failed")).toBeTruthy()
  expect(screen.getByText("deploy exited 1")).toBeTruthy()
  expect(screen.getByRole("link", { name: "Initial release v1" })).toBeTruthy()

  fireEvent.click(await screen.findByRole("button", { name: "Release to everyone" }))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Release to everyone" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/bakery-blog/release", { verb: "merge", request: "r-20261125-100000-aa01" })
})

test("ProjectDeploymentsPage says plainly when nothing has been promoted", async () => {
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog/deployments") {
      return Promise.resolve({ ...deployments, live: null, promotions: [], builds: [], releases: [], preview: { running: false, url: "", other: "", failed: "" } })
    }
    return Promise.resolve(healthyProjectPage)
  }) as typeof api.get)

  render(
    <MemoryRouter initialEntries={["/p/bakery-blog/deployments"]}>
      <Routes>
        <Route path="/p/:project/deployments" element={<ProjectDeploymentsPage />} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByText("Nothing promoted")).toBeTruthy()
  expect(screen.getByText(/No build has been promoted yet/)).toBeTruthy()
  expect(screen.getByText(/No deployable build has been kept yet/)).toBeTruthy()
})

test("ProjectAnalyticsPage shows quality, time split, spend, and team effectiveness", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(healthyProjectPage)) as typeof api.get)

  render(
    <MemoryRouter initialEntries={["/p/bakery-blog/analytics"]}>
      <Routes>
        <Route path="/p/:project/analytics" element={<ProjectAnalyticsPage />} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByText("Quality & catch rate")).toBeTruthy()
  expect(screen.getByRole("img", { name: /catch rate: 100%/i })).toBeTruthy()
  expect(screen.getByRole("img", { name: /Working/i })).toBeTruthy()
  expect(screen.getByText("Software Engineer")).toBeTruthy()
  expect(screen.getByText("Most Effective")).toBeTruthy()
})
