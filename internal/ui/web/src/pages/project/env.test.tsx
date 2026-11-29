import { act, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { EnvPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
import { ProjectEnvPage } from "@/pages/project/env"

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

const page: EnvPage = {
  product: "bakery-blog",
  canEdit: true,
  environments: ["development", "preview", "production"],
  maxVars: 100,
  maxBytes: 32768,
  vars: [{ name: "STRIPE_SANDBOX_KEY", environments: ["development", "preview"], updatedAt: "2026-11-22T19:00:00Z", updatedBy: "op@example.com" }],
}

function renderPage() {
  return render(
    <MemoryRouter initialEntries={["/p/bakery-blog/env"]}>
      <Routes>
        <Route path="/p/:product/env" element={<ProjectEnvPage />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("ProjectEnvPage lists variables masked, saves a new one with its environments, and deletes one", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(page)) as typeof api.get)
  const postSpy = vi.spyOn(api, "post").mockImplementation((() => Promise.resolve({ ok: true })) as typeof api.post)

  renderPage()

  expect(await screen.findByText("STRIPE_SANDBOX_KEY")).toBeTruthy()
  expect(screen.getByLabelText("Value hidden").textContent).toBe("••••••••••••")
  expect(screen.getByText("Development")).toBeTruthy()
  expect(screen.getByText("Preview")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: "Add variable" }))
  fireEvent.change(await screen.findByLabelText("Name"), { target: { value: "FEATURE_FLAG" } })
  fireEvent.change(screen.getByLabelText("Value"), { target: { value: "enabled-123" } })
  fireEvent.click(screen.getByLabelText(/Production/))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save variable" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/bakery-blog/env", { name: "FEATURE_FLAG", value: "enabled-123", environments: ["development", "preview"] })

  fireEvent.click(screen.getByRole("button", { name: "Delete STRIPE_SANDBOX_KEY" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Delete variable" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/bakery-blog/env/delete", { name: "STRIPE_SANDBOX_KEY" })
})

test("ProjectEnvPage is read-only for people who cannot edit the project", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve({ ...page, canEdit: false })) as typeof api.get)
  renderPage()

  expect(await screen.findByText("STRIPE_SANDBOX_KEY")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Add variable" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Delete STRIPE_SANDBOX_KEY" })).toBeNull()
})
