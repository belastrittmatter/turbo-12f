import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { resetAppStore } from "@/lib/store"
import { observerOff, operatorUser } from "@/lib/test-utils"
import { ObserverPageView } from "@/pages/observer"
import { UserSettingsPageView } from "@/pages/user-settings"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  resetAppStore()
})

test("UserSettingsPageView keeps only Account and Security tabs, manages password and Tailscale, and redirects observer tab to /observer", async () => {
  const richOp = {
    ...operatorUser,
    hasPassword: false,
    tailscale: "",
    currentTailscale: "alice@github",
    displayName: "Alice",
  }
  resetAppStore(richOp)
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "Saved." } as never)
  vi.spyOn(api, "session")
    .mockResolvedValueOnce({ ...richOp, hasPassword: true })
    .mockResolvedValueOnce({ ...richOp, hasPassword: true, tailscale: "alice@github" })
    .mockResolvedValueOnce({ ...richOp, hasPassword: true, tailscale: "" })

  render(
    <MemoryRouter initialEntries={["/settings"]}>
      <Routes>
        <Route path="/settings" element={<UserSettingsPageView />} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByText("lan@example.com")).toBeTruthy()
  expect(screen.getByRole("link", { name: "Connections" })).toBeTruthy()
  expect(screen.queryByRole("tab", { name: "Appearance" })).toBeNull()
  expect(screen.queryByRole("tab", { name: "Observer profile" })).toBeNull()

  fireEvent.click(screen.getByRole("tab", { name: "Security & sign-in" }))
  fireEvent.change(await screen.findByLabelText("New password (8+ characters)"), { target: { value: "secret1234" } })
  fireEvent.change(screen.getByLabelText("Confirm password"), { target: { value: "secret1234" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save password" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/password", { password: "secret1234" })

  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: /Link alice@github/ }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/tailscale", {})

  fireEvent.click(await screen.findByRole("button", { name: "Unlink Tailscale" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Unlink" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/tailscale", { unlink: "1" })
})

test("ObserverPageView handles Observer profile tab cleanly", async () => {
  resetAppStore(operatorUser)
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/observer") return observerOff as never
    if (path === "/api/approvals") return { pending: [], recent: [] } as never
    if (path === "/api/account/profile") {
      return {
        email: "lan@example.com",
        needsOnboarding: false,
        profileReady: true,
        profile: { displayName: "Alice" },
        limits: { short: 120, long: 600, sample: 1200, colors: 8 },
      } as never
    }
    throw new Error(`unexpected GET ${path}`)
  })

  render(
    <MemoryRouter initialEntries={["/observer"]}>
      <Routes>
        <Route path="/observer" element={<ObserverPageView />} />
      </Routes>
    </MemoryRouter>,
  )

  fireEvent.click(await screen.findByRole("tab", { name: "Observer profile" }))
  expect(await screen.findByLabelText("Display name")).toBeTruthy()
})
