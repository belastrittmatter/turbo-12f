import { render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
import { ProjectAnalyticsPage } from "@/pages/project/analytics"
import { healthyProjectPage } from "@/pages/project/test-fixtures"

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

function renderPage(url = "/p/bakery-blog/analytics") {
  return render(
    <MemoryRouter initialEntries={[url]}>
      <Routes>
        <Route path="/p/:project/analytics" element={<ProjectAnalyticsPage />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("ProjectAnalyticsPage shows caught, released, working and spend as numbers, then a small tile for each", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(healthyProjectPage)) as typeof api.get)
  renderPage()

  const summary = await screen.findByRole("list", { name: "Project summary" })
  expect(within(summary).getByText("Caught").nextElementSibling?.textContent).toBe("100%")
  expect(within(summary).getByText("Released").nextElementSibling?.textContent).toBe("1/2")
  expect(within(summary).getByText("Working").nextElementSibling?.textContent).toBe("11%")
  expect(within(summary).getByText("Spend").nextElementSibling?.textContent).toBe("$0.67")
  for (const name of ["Quality", "Delivery", "Time", "Spend"]) expect(screen.getByRole("heading", { name })).toBeTruthy()
  expect(screen.getByRole("img", { name: "1 caught before release, 0 escaped" })).toBeTruthy()
  expect(screen.getByRole("img", { name: /Working 1 min, waiting 9 min/ })).toBeTruthy()
  expect(screen.getByRole("link", { name: "Open Spend" }).getAttribute("href")).toBe("/p/bakery-blog/usage")
  expect(screen.queryByText(/problems were caught/)).toBeNull()
})

test("ProjectAnalyticsPage keeps people and team tables in Detailed", async () => {
  vi.spyOn(api, "get").mockImplementation(((path: string) => (path.startsWith("/api/metrics/") ? Promise.resolve({ metrics: [], offenders: [], fromMs: 0, toMs: 1, range: "30d" }) : Promise.resolve(healthyProjectPage))) as typeof api.get)
  const simple = renderPage()
  expect(await screen.findByRole("heading", { name: "Quality" })).toBeTruthy()
  expect(screen.queryByText("Software Engineer")).toBeNull()
  simple.unmount()

  renderPage("/p/bakery-blog/analytics?view=detailed")
  expect(await screen.findByText("Software Engineer")).toBeTruthy()
  expect(screen.getByText("Most Effective")).toBeTruthy()
})
