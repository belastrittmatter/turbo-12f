import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { resetAppStore, useApp } from "@/lib/store"
import { operatorUser } from "@/lib/test-utils"
import { UserSettingsPageView } from "@/pages/user-settings"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  resetAppStore()
})

test("UserSettingsPageView manages Appearance, Security password and Tailscale link/unlink, and Observer profile tabs", async () => {
  const richOp = {
    ...operatorUser,
    hasPassword: false,
    tailscale: "",
    currentTailscale: "alice@github",
    displayName: "Alice",
  }
  resetAppStore(richOp)
  vi.spyOn(api, "get").mockResolvedValue({
    email: "lan@example.com",
    needsOnboarding: false,
    profileReady: true,
    profile: { displayName: "Alice" },
    limits: { short: 120, long: 600, sample: 1200, colors: 8 },
  } as never)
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

  fireEvent.click(screen.getByRole("tab", { name: "Appearance" }))
  fireEvent.click(await screen.findByRole("button", { name: /Dark/ }))
  expect(useApp.getState().themePref).toBe("dark")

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

  fireEvent.click(screen.getByRole("tab", { name: "Observer profile" }))
  expect(await screen.findByLabelText("Display name")).toBeTruthy()
})
