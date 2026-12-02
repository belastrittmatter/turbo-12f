import { cleanup, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import { TEAM_ONLY_MESSAGE } from "@/components/team-only"
import { resetAppStore } from "@/lib/store"
import { setupShellTestEnv, teardownShellTestEnv, viewerUser } from "@/lib/test-utils"
import { ProjectCIPage } from "@/pages/project/ci"
import { ProjectSettingsPage } from "@/pages/project/settings"
import { healthyProjectPage } from "@/pages/project/test-fixtures"

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(viewerUser)
})

afterEach(() => {
  cleanup()
  teardownShellTestEnv()
})

function open(path: string, element: React.ReactNode) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/p/:project/*" element={element} />
      </Routes>
    </MemoryRouter>,
  )
}

test("a page the server refuses to a client says it is for the team, calmly, with the way back", async () => {
  vi.spyOn(api, "get").mockRejectedValue(new ApiError(403, TEAM_ONLY_MESSAGE))
  open("/p/bakery-blog/ci", <ProjectCIPage />)

  expect(await screen.findByRole("heading", { name: TEAM_ONLY_MESSAGE })).toBeTruthy()
  expect(screen.getByRole("link", { name: "Back to the project" }).getAttribute("href")).toBe("/p/bakery-blog")
  expect(screen.queryByText(/could not be refreshed/)).toBeNull()
})

test("settings, which reads the project page itself, shows the same state when the viewer's role is client", async () => {
  vi.spyOn(api, "get").mockResolvedValue({ ...healthyProjectPage, level: "client", role: "client" } as never)
  render(
    <MemoryRouter initialEntries={["/p/bakery-blog/settings/general"]}>
      <Routes>
        <Route path="/p/:project/settings/:section" element={<ProjectSettingsPage />} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByRole("heading", { name: TEAM_ONLY_MESSAGE })).toBeTruthy()
  expect(screen.queryByText("About this project")).toBeNull()
})
