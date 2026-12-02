import { act, cleanup, render, screen } from "@testing-library/react"
import { MemoryRouter, Outlet, useLocation } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { App } from "@/app"
import { resetAppStore } from "@/lib/store"

function LocationProbe({ tag }: { tag: string }) {
  const { pathname, search, hash } = useLocation()
  return (
    <div data-testid={tag}>
      {pathname}
      {search}
      {hash}
    </div>
  )
}

vi.mock("@/components/app-shell", () => ({
  AppShell: () => (
    <div data-testid="shell">
      <Outlet />
    </div>
  ),
}))

vi.mock("@/pages/conversation", () => ({
  ConversationTab: () => <LocationProbe tag="conversation-loc" />,
}))

vi.mock("@/pages/overview", () => ({
  OverviewTab: () => <LocationProbe tag="overview-loc" />,
}))

vi.mock("@/pages/decisions", () => ({
  DecisionsTab: () => <LocationProbe tag="decisions-loc" />,
}))

vi.mock("@/pages/release", () => ({
  SignoffTab: () => <LocationProbe tag="signoff-loc" />,
}))

vi.mock("@/pages/profile", () => ({
  OnboardingPage: () => <LocationProbe tag="onboarding-loc" />,
  ProfilePageView: () => <LocationProbe tag="profile-loc" />,
  ProfileWizard: () => <div data-testid="wizard-loc" />,
}))

vi.mock("@/pages/observer", () => ({
  ObserverPageView: () => <LocationProbe tag="observer-loc" />,
}))

vi.mock("@/pages/user-settings", () => ({
  UserSettingsPageView: () => <LocationProbe tag="settings-loc" />,
}))

vi.mock("@/pages/project/settings", () => ({
  ProjectSettingsPage: () => <LocationProbe tag="project-settings-loc" />,
}))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  resetAppStore()
})

function stubSignedInSession() {
  vi.spyOn(api, "session").mockResolvedValue({
    signedIn: true,
    mail: false,
    email: "op@example.com",
    operator: true,
    hasPassword: true,
    csrf: "tok",
  })
}

test("App serves /c/:id as Conversation, /c/:id/overview as Overview, redirects /c/:id/conversation and legacy /r/:id routes, and labels NotFound", async () => {
  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/c/r1"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("conversation-loc")).textContent).toBe("/c/r1")
  cleanup()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/c/r1/overview"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("overview-loc")).textContent).toBe("/c/r1/overview")
  cleanup()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/c/r1/conversation?view=detailed"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("conversation-loc")).textContent).toBe("/c/r1?view=detailed")
  cleanup()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/r/r1"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("conversation-loc")).textContent).toBe("/c/r1")
  cleanup()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/r/r1/report?section=decisions&view=detailed#flow"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("decisions-loc")).textContent).toBe("/c/r1/evidence/decisions?view=detailed#flow")
  cleanup()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/c/r1/progress"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("overview-loc")).textContent).toBe("/c/r1/overview")
  cleanup()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/c/r1/acceptance"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("signoff-loc")).textContent).toBe("/c/r1/signoff?section=checks")
  cleanup()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/no-such-route"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect(await screen.findByRole("link", { name: "Back to conversations" })).toBeTruthy()
})

test("App sends signed-in users with needsOnboarding to /onboarding and serves /profile once completed", async () => {
  vi.spyOn(api, "session").mockResolvedValue({
    signedIn: true,
    mail: false,
    email: "new@example.com",
    operator: false,
    hasPassword: false,
    needsOnboarding: true,
    csrf: "tok",
  })
  render(
    <MemoryRouter initialEntries={["/c/r1"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("onboarding-loc")).textContent).toBe("/onboarding")
  cleanup()
  resetAppStore()
  vi.restoreAllMocks()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/profile"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("profile-loc")).textContent).toBe("/profile")
  cleanup()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/observer"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("observer-loc")).textContent).toBe("/observer")
  cleanup()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/settings"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("settings-loc")).textContent).toBe("/settings")
  cleanup()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/p/shop/settings"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("project-settings-loc")).textContent).toBe("/p/shop/settings/general")
  cleanup()

  stubSignedInSession()
  render(
    <MemoryRouter initialEntries={["/p/shop/preferences?view=detailed"]}>
      <App />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect((await screen.findByTestId("project-settings-loc")).textContent).toBe("/p/shop/settings/preferences?view=detailed")
})
