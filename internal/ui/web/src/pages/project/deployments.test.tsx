import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { DeploymentsPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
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
  target: "nothing is connected to deploy to, so a merge stays a dry run and production is refused. Connect your own Cloudflare or Vercel account under Your connections to deploy for real",
  connected: true,
  preview: { running: true, url: "http://127.0.0.1:8800", other: "", failed: "" },
  live: { tree: "aaaa1111bbbb", commit: "cccc2222dddd", deployer: "Cloudflare Workers (your account)", outcome: "promoted", url: "https://sproutdo.cone.workers.dev", at: 1699995000 },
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
    <MemoryRouter initialEntries={["/p/bakery-blog/deployments?view=detailed"]}>
      <Routes>
        <Route path="/p/:project/deployments" element={<ProjectDeploymentsPage />} />
      </Routes>
    </MemoryRouter>,
  )

  const list = within(await screen.findByRole("region", { name: "Deployment list" }))
  expect(within(screen.getByRole("region", { name: "Production" })).getByText("Live")).toBeTruthy()
  expect(screen.getByText("Running")).toBeTruthy()
  expect(list.getByText("Failed")).toBeTruthy()
  expect(list.getByText("deploy exited 1")).toBeTruthy()
  expect(list.getByRole("link", { name: "Initial release v1" }).getAttribute("href")).toBe("/c/r-20261125-090000-aa00")
  expect(screen.getByRole("link", { name: "Menu filter" }).getAttribute("href")).toBe("/c/r-20261125-100000-aa01/signoff")

  fireEvent.click(await screen.findByRole("button", { name: "Release to everyone" }))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Release to everyone" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/bakery-blog/release", { verb: "merge", request: "r-20261125-100000-aa01" })
})

test("ProjectDeploymentsPage says plainly when nothing has been promoted", async () => {
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog/deployments") {
      return Promise.resolve({ ...deployments, connected: false, live: null, promotions: [], builds: [], releases: [], preview: { running: false, url: "", other: "", failed: "" } })
    }
    return Promise.resolve(healthyProjectPage)
  }) as typeof api.get)

  render(
    <MemoryRouter initialEntries={["/p/bakery-blog/deployments?view=detailed"]}>
      <Routes>
        <Route path="/p/:project/deployments" element={<ProjectDeploymentsPage />} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByText("Dry run only")).toBeTruthy()
  expect(screen.getByText("Nothing deployed or built yet")).toBeTruthy()
})

test("the deployments list joins attempts, unshipped builds and the test site, newest first, and filters them", async () => {
  renderDeployments({
    ...deployments,
    builds: [...deployments.builds, { tree: "bbbb4444cccc", commit: "dddd5555eeee", request: "r-20261125-100000-aa01", at: 1699999000 }],
    trySite: { state: "expired", url: "https://try-bakery-blog.vercel.app", busy: false, canPublish: false, ttlMinutes: 120, at: "2023-11-14T22:00:00Z" },
  })
  const region = await screen.findByRole("region", { name: "Deployment list" })
  const words = within(region)
    .getAllByRole("row")
    .slice(1)
    .map((r) => within(r).getAllByRole("cell")[0]!.textContent)
  expect(words).toEqual(["Expired", "Ready", "Promoted", "Failed"])

  fireEvent.click(screen.getByRole("button", { name: /^Problems/ }))
  expect(within(region).getAllByRole("row").slice(1).map((r) => within(r).getAllByRole("cell")[0]!.textContent)).toEqual(["Failed"])
  fireEvent.click(screen.getByRole("button", { name: /^Builds/ }))
  expect(within(region).getByText("Ready")).toBeTruthy()
  expect(within(region).queryByText("Promoted")).toBeNull()
})

function renderDeployments(page: DeploymentsPage) {
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog/deployments") return Promise.resolve(page)
    return Promise.resolve(healthyProjectPage)
  }) as typeof api.get)
  return render(
    <MemoryRouter initialEntries={["/p/bakery-blog/deployments?view=detailed"]}>
      <Routes>
        <Route path="/p/:project/deployments" element={<ProjectDeploymentsPage />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("production shows the real address of the deploy, and a dry run is not called live", async () => {
  renderDeployments(deployments)
  const tile = within(await screen.findByRole("region", { name: "Production" }))
  const links = tile.getAllByRole("link", { name: /sproutdo\.cone\.workers\.dev/ })
  expect(links.map((l) => l.getAttribute("href"))).toEqual(["https://sproutdo.cone.workers.dev", "https://sproutdo.cone.workers.dev"])
  expect(tile.getByRole("button", { name: "Visit" }).getAttribute("href")).toBe("https://sproutdo.cone.workers.dev")

  cleanup()
  const dry = { ...deployments, connected: false, live: { ...deployments.live!, url: undefined, deployer: "dry-run only" } }
  renderDeployments(dry)
  expect(await screen.findByText("Dry run only")).toBeTruthy()
  expect(screen.queryByText("Live")).toBeNull()
  expect(screen.getByRole("link", { name: "Connect your own account to deploy" }).getAttribute("href")).toBe("/connections")
})

test("a connected account with nothing deployed yet does not ask to connect again", async () => {
  renderDeployments({ ...deployments, live: null, promotions: [] })
  expect(await screen.findByText("Not deployed yet")).toBeTruthy()
  expect(screen.queryByRole("link", { name: "Connect your own account to deploy" })).toBeNull()
})

test("the test site tile carries the one state line of the free site online", async () => {
  const site = { busy: false, canPublish: false, ttlMinutes: 120 } as const
  renderDeployments({ ...deployments, trySite: { ...site, state: "refused", reason: "This project already published 3 test sites in the last 24 hours (the limit); it can publish again at 10:00 UTC (in 5 h)." } })
  const tile = within(await screen.findByRole("region", { name: "Test site" }))
  expect(tile.getByText("Refused")).toBeTruthy()
  expect(tile.getByText(/can publish again at 10:00 UTC/)).toBeTruthy()
  cleanup()
  renderDeployments({ ...deployments, trySite: { ...site, state: "live", url: "https://try-bakery-blog.vercel.app", remainingSeconds: 5400, expiresAt: new Date(Date.now() + 5_400_000).toISOString() } })
  const live = within(await screen.findByRole("region", { name: "Test site" }))
  expect(live.getAllByRole("link", { name: /try-bakery-blog\.vercel\.app/ })[0]!.getAttribute("href")).toBe("https://try-bakery-blog.vercel.app")
  expect(live.getByText(/1 h 30 min left|1 h 29 min left/)).toBeTruthy()
  cleanup()
  renderDeployments({ ...deployments, trySite: { ...site, state: "expired", expiresAt: new Date(Date.now() - 60_000).toISOString() } })
  expect(within(await screen.findByRole("region", { name: "Test site" })).getByText("Expired")).toBeTruthy()
  expect(screen.queryByRole("link", { name: /try-bakery-blog/ })).toBeNull()
  expect(screen.queryByRole("button", { name: /Try it online/ })).toBeNull()
})
