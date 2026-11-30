import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { toast } from "@/components/optics/sonner"
import { resetAppStore } from "@/lib/store"
import type { AccountSettingsPage } from "@/api/types"
import { observerOff, operatorUser } from "@/lib/test-utils"
import { ObserverPageView } from "@/pages/observer"
import { UserSettingsPageView } from "@/pages/user-settings"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  resetAppStore()
})

const settings: AccountSettingsPage = {
  email: "lan@example.com",
  handle: "alice",
  displayName: "Alice",
  created: 1700000000,
  operator: true,
  hasPassword: true,
  otherSessions: 2,
  teams: [
    { slug: "studio", name: "Studio", role: "owner", memberCount: 3, canManage: true },
    { slug: "labs", name: "Labs", role: "viewer", memberCount: 5, canManage: false },
  ],
  projects: [
    { name: "storefront", level: "editor", via: "team", team: { slug: "studio", name: "Studio" } },
    { name: "docs", level: "viewer", via: "direct" },
  ],
  deleteBlockers: [],
}

function renderSettings(initial = "/settings") {
  return render(
    <MemoryRouter initialEntries={[initial]}>
      <Routes>
        <Route path="/settings" element={<UserSettingsPageView />} />
      </Routes>
    </MemoryRouter>,
  )
}

function mockSettings(page: AccountSettingsPage = settings) {
  vi.spyOn(api, "get").mockImplementation((async (path: string) => {
    if (path === "/api/account/settings") return page
    throw new Error(`unexpected GET ${path}`)
  }) as typeof api.get)
}

test("you group saves name and handle through /api/account/general", async () => {
  resetAppStore({ ...operatorUser, displayName: "Alice", handle: "alice" })
  mockSettings()
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "Account details saved.", displayName: "Alice B", handle: "alice-b" } as never)
  vi.spyOn(api, "session").mockResolvedValue({ ...operatorUser, displayName: "Alice B", handle: "alice-b" })

  renderSettings()

  expect(await screen.findByLabelText("Email")).toBeTruthy()
  expect((screen.getByLabelText("Email") as HTMLInputElement).value).toBe("lan@example.com")
  expect(screen.getByRole("link", { name: "Open connections" })).toBeTruthy()
  expect(screen.queryByRole("link", { name: /People/ })).toBeNull()

  const save = screen.getByRole("button", { name: "Save changes" }) as HTMLButtonElement
  expect(save.disabled).toBe(true)
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Alice B" } })
  fireEvent.change(screen.getByLabelText("Handle"), { target: { value: "@Alice-B" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/general", { displayName: "Alice B", handle: "alice-b" })
})

test("teams and projects groups list memberships with roles and levels", async () => {
  resetAppStore(operatorUser)
  mockSettings()
  renderSettings("/settings")

  const teams = await screen.findByRole("list", { name: "Your teams" })
  expect(teams.textContent).toContain("Studio")
  expect(teams.textContent).toContain("owner")
  expect(teams.textContent).toContain("Labs")
  expect(teams.textContent).toContain("viewer")
  expect(screen.getByRole("link", { name: "Manage people" }).getAttribute("href")).toBe("/t/studio/people")
  const projects = screen.getByRole("list", { name: "Your projects" })
  expect(projects.textContent).toContain("storefront")
  expect(projects.textContent).toContain("Through team Studio")
  expect(projects.textContent).toContain("docs")
  expect(projects.textContent).toContain("Shared with you directly")
})

test("signing-in group manages password, Tailscale and other sessions", async () => {
  const richOp = { ...operatorUser, hasPassword: false, tailscale: "", currentTailscale: "alice@github", displayName: "Alice" }
  resetAppStore(richOp)
  mockSettings({ ...settings, hasPassword: false })
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "Saved." } as never)
  vi.spyOn(api, "session")
    .mockResolvedValueOnce({ ...richOp, hasPassword: true })
    .mockResolvedValueOnce({ ...richOp, hasPassword: true, tailscale: "alice@github" })
    .mockResolvedValueOnce({ ...richOp, hasPassword: true, tailscale: "" })

  renderSettings()

  fireEvent.click(await screen.findByRole("button", { name: "Set a password" }))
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

  expect(screen.getByText(/also signed in on 2 other sessions/)).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Sign out other sessions" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Sign them out" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/sessions/revoke", {})
})

test("delete account asks for the handle and posts the confirmation", async () => {
  resetAppStore(operatorUser)
  mockSettings()
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "Your account was deleted." } as never)
  vi.spyOn(api, "session").mockResolvedValue({ signedIn: false, mail: false })

  renderSettings("/settings")

  fireEvent.click(await screen.findByRole("button", { name: "Delete account" }))
  fireEvent.change(await screen.findByLabelText("Type @alice to confirm"), { target: { value: "@alice" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Delete my account" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/delete", { confirm: "@alice" })
})

test("delete account is blocked with a clear message while the user is the last owner of a team", async () => {
  resetAppStore(operatorUser)
  const message = "You are the only owner of team Studio, which still has 2 other members. Make someone else an owner, or remove them, first."
  mockSettings({ ...settings, deleteBlockers: [message] })
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)

  renderSettings("/settings")

  expect(await screen.findByText(message)).toBeTruthy()
  const trigger = screen.getByRole("button", { name: "Delete account" }) as HTMLButtonElement
  expect(trigger.disabled).toBe(true)
  expect(screen.getByRole("link", { name: "Open Studio people" }).getAttribute("href")).toBe("/t/studio/people")
  fireEvent.click(trigger)
  expect(postSpy).not.toHaveBeenCalled()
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
        profile: { displayName: "Alice", tradeoffPriority: "Simple over feature-rich", riskTolerance: "careful" },
        limits: { short: 120, long: 600, learned: 240 },
      } as never
    }
    if (path === "/api/account/learned") return { confirmed: [], suggestions: [], answers: 0 } as never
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
  expect(((await screen.findByLabelText("When there is a trade-off, what wins?")) as HTMLInputElement).value).toBe("Simple over feature-rich")
  expect((screen.getByRole("radio", { name: /Careful/ }) as HTMLInputElement).checked).toBe(true)
  expect(await screen.findByRole("heading", { name: "Learned from your answers" })).toBeTruthy()
})

test("signing-in group offers Connect GitHub only when the factory has GitHub sign-in", async () => {
  resetAppStore(operatorUser)
  mockSettings({ ...settings, githubEnabled: true })
  const { unmount } = renderSettings("/settings")
  const connect = await screen.findByRole("link", { name: /Connect GitHub/ })
  expect(connect.getAttribute("href")).toBe("/api/signin/github?intent=link")
  expect(screen.queryByRole("button", { name: "Disconnect GitHub" })).toBeNull()
  unmount()

  vi.restoreAllMocks()
  mockSettings(settings)
  renderSettings("/settings")
  expect(await screen.findByText("Change password")).toBeTruthy()
  expect(screen.queryByRole("link", { name: /Connect GitHub/ })).toBeNull()
})

test("signing-in group disconnects GitHub through the CSRF-protected POST", async () => {
  resetAppStore(operatorUser)
  mockSettings({ ...settings, githubEnabled: true, githubLogin: "octo", githubLinked: 1700000000 })
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "Disconnected GitHub from lan@example.com." } as never)
  const success = vi.spyOn(toast, "success").mockImplementation((() => "") as never)

  renderSettings("/settings")

  expect(await screen.findByText("@octo")).toBeTruthy()
  expect(screen.queryByRole("link", { name: /Connect GitHub/ })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Disconnect GitHub" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Disconnect" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/github/disconnect", {})
  expect(success).toHaveBeenCalledWith("Disconnected GitHub from lan@example.com.")
})

test("signing-in group shows the refusal when GitHub is the last way to sign in", async () => {
  resetAppStore(operatorUser)
  mockSettings({ ...settings, hasPassword: false, githubEnabled: true, githubLogin: "octo" })
  const message = "GitHub is the only way this account can sign in; set a password or link Tailscale first"
  vi.spyOn(api, "post").mockRejectedValue(new Error(message))
  const error = vi.spyOn(toast, "error").mockImplementation((() => "") as never)

  renderSettings("/settings")

  fireEvent.click(await screen.findByRole("button", { name: "Disconnect GitHub" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Disconnect" }))
  })
  expect(error).toHaveBeenCalledWith(message)
})

test("coming back from GitHub reports the outcome in plain words", async () => {
  resetAppStore(operatorUser)
  mockSettings({ ...settings, githubEnabled: true, githubLogin: "octo" })
  const success = vi.spyOn(toast, "success").mockImplementation((() => "") as never)
  const error = vi.spyOn(toast, "error").mockImplementation((() => "") as never)

  const { unmount } = renderSettings("/settings?github=linked")
  await screen.findByText("@octo")
  expect(success).toHaveBeenCalledWith("GitHub is connected. You can now sign in with it.")
  unmount()

  renderSettings("/settings?github=claimed")
  await screen.findByText("@octo")
  expect(error).toHaveBeenCalledWith("That GitHub account is already linked to another account here.")
})
