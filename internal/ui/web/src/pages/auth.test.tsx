import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { App } from "@/app"
import { useApp, resetAppStore } from "@/lib/store"
import { SignInPage } from "@/pages/auth"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
  resetAppStore()
})

test("defaults to email and password sign-in and submits credentials", async () => {
  resetAppStore({ signedIn: false, mail: false })
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true })
  const sessionSpy = vi.spyOn(api, "session").mockResolvedValue({
    signedIn: true,
    mail: false,
    email: "huy@gradion.com",
    operator: true,
    hasPassword: true,
    csrf: "tok",
  })

  render(
    <MemoryRouter>
      <SignInPage />
    </MemoryRouter>,
  )

  fireEvent.change(screen.getByLabelText("Your email"), { target: { value: "huy@gradion.com" } })
  fireEvent.change(screen.getByLabelText("Password"), { target: { value: "secret-123" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }))
  })

  expect(postSpy).toHaveBeenCalledWith("/api/signin/password", { email: "huy@gradion.com", password: "secret-123" })
  expect(sessionSpy).toHaveBeenCalled()
})

test("offers Tailscale sign-in when session exposes tailscale identity and switches modes", async () => {
  resetAppStore({ signedIn: false, mail: false, tailscale: "huy@gradion.com" })
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true })
  vi.spyOn(api, "session").mockResolvedValue({
    signedIn: true,
    mail: false,
    email: "huy@gradion.com",
    operator: true,
    hasPassword: false,
    csrf: "tok",
  })

  render(
    <MemoryRouter>
      <SignInPage />
    </MemoryRouter>,
  )

  fireEvent.click(screen.getByRole("button", { name: "No account? Ask for access" }))
  expect(screen.getByRole("heading", { name: "Ask for access" })).toBeTruthy()
  expect(screen.getByLabelText("Password (optional, 8+ characters)")).toBeTruthy()
  expect(screen.getByText(/Your Tailscale login \(huy@gradion\.com\) will be linked automatically once approved\./)).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: "Use a one-time link from the terminal" }))
  expect(screen.getByRole("heading", { name: "One-time link" })).toBeTruthy()

  const tsBtn = screen.getByRole("button", { name: /Continue with Tailscale \(huy@gradion\.com\)/ })
  await act(async () => {
    fireEvent.click(tsBtn)
  })
  expect(postSpy).toHaveBeenCalledWith("/api/signin/tailscale")
})

test("shows denial notice and switches to ask mode when pending request ends", async () => {
  vi.useFakeTimers()
  resetAppStore({ signedIn: false, mail: false, pending: { email: "waiter@example.com", code: "ABC123" } })
  vi.spyOn(api, "session").mockResolvedValue({ signedIn: false, mail: false })

  render(
    <MemoryRouter>
      <SignInPage />
    </MemoryRouter>,
  )

  expect(screen.getByRole("heading", { name: "Waiting for an Operator" })).toBeTruthy()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(3100)
  })

  expect(screen.getByRole("heading", { name: "Ask for access" })).toBeTruthy()
  expect(screen.getByText(/Your request is no longer waiting: an Operator did not let you in, or it expired\./)).toBeTruthy()
})

test("App triggers POST /api/signin/tailscale when session advertises tailscaleAutoSignIn", async () => {
  const sessionSpy = vi
    .spyOn(api, "session")
    .mockResolvedValueOnce({ signedIn: false, mail: false, tailscale: "lan@example.com", tailscaleAutoSignIn: true })
    .mockResolvedValueOnce({ signedIn: true, mail: false, email: "lan@example.com", operator: true, hasPassword: false, csrf: "tok" })
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true })
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/mode") return { mode: "default", by: "", at: "", canChange: false, error: "", modes: [] }
    if (path === "/api/observer") return { on: false, by: "", since: "", status: "off", current: null, log: [] }
    if (path === "/api/agent") return { harness: "agy", model: "gemini-4-neon", thinking: "medium", set: true, error: "", harnesses: ["agy"], models: { agy: ["gemini-4-neon"] }, thinkingLevels: { agy: ["low", "medium", "high", "xhigh"] } }
    return { requests: [], projects: [], seen: [], inbox: [], testing: [], projectStats: [] }
  })

  render(
    <MemoryRouter initialEntries={["/signin"]}>
      <App />
    </MemoryRouter>,
  )

  await act(async () => {
    await Promise.resolve()
    await Promise.resolve()
  })

  expect(postSpy).toHaveBeenCalledWith("/api/signin/tailscale")
  expect(sessionSpy).toHaveBeenCalledTimes(2)
  expect(useApp.getState().session?.signedIn).toBe(true)
})

test("SignInPage routes newly signed-in accounts needing onboarding directly to /onboarding", async () => {
  resetAppStore({
    signedIn: true,
    mail: false,
    email: "op@example.com",
    operator: true,
    hasPassword: false,
    needsOnboarding: true,
    csrf: "tok",
  })
  render(
    <MemoryRouter initialEntries={["/signin"]}>
      <Routes>
        <Route path="/signin" element={<SignInPage />} />
        <Route path="/onboarding" element={<div data-testid="onboarding-direct">Setup</div>} />
        <Route path="/" element={<div data-testid="home-direct">Home</div>} />
      </Routes>
    </MemoryRouter>,
  )
  expect(await screen.findByTestId("onboarding-direct")).toBeTruthy()
})

test("shows Continue with GitHub only when the factory has GitHub sign-in set up", () => {
  resetAppStore({ signedIn: false, mail: false })
  const { unmount } = render(
    <MemoryRouter>
      <SignInPage />
    </MemoryRouter>,
  )
  expect(screen.queryByRole("link", { name: "Continue with GitHub" })).toBeNull()
  unmount()

  resetAppStore({ signedIn: false, mail: false, github: true })
  render(
    <MemoryRouter>
      <SignInPage />
    </MemoryRouter>,
  )
  const link = screen.getByRole("link", { name: "Continue with GitHub" })
  expect(link.getAttribute("href")).toBe("/api/signin/github")
})

test("hides Continue with GitHub while becoming the first Operator", () => {
  resetAppStore({ signedIn: false, mail: false, github: true, bootstrap: true })
  render(
    <MemoryRouter>
      <SignInPage />
    </MemoryRouter>,
  )
  expect(screen.queryByRole("link", { name: "Continue with GitHub" })).toBeNull()
})

test.each([
  ["denied", /You cancelled the GitHub sign-in/],
  ["state", /did not start here or has expired/],
  ["no_email", /did not share a verified email address/],
  ["claimed", /already linked to another account/],
  ["failed", /did not complete the sign-in/],
])("explains GitHub error %s in plain words", (code, words) => {
  resetAppStore({ signedIn: false, mail: false, github: true })
  render(
    <MemoryRouter initialEntries={[`/signin?github=${code}`]}>
      <SignInPage />
    </MemoryRouter>,
  )
  expect(screen.getByText(words)).toBeTruthy()
})

test("a GitHub sign-in by someone not let in yet waits for an Operator and says why", () => {
  resetAppStore({ signedIn: false, mail: false, github: true, pending: { email: "new@example.com", code: "ABC123" } })
  render(
    <MemoryRouter initialEntries={["/signin?github=asked"]}>
      <SignInPage />
    </MemoryRouter>,
  )
  expect(screen.getByRole("heading", { name: "Waiting for an Operator" })).toBeTruthy()
  expect(screen.getByText(/No account here uses your GitHub email yet, so an Operator has to let you in first\./)).toBeTruthy()
})
