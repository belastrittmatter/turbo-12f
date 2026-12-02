import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { resetAppStore } from "@/lib/store"
import type { Home } from "@/api/types"
import { emptyHome, operatorUser, viewerUser } from "@/lib/test-utils"
import { OnboardingPage, ProfilePageView } from "@/pages/profile"

vi.mock("@/pages/setup", () => ({ ConnectionsPanel: () => <div data-testid="connections-panel" /> }))

const homeWithTeam: Home = {
  ...emptyHome,
  teams: [{ slug: "studio", name: "Studio", role: "admin", caps: { run: true, answer: true, notes: true, signOff: true, manage: true }, canManage: true, memberCount: 1, projectCount: 0, projects: [] }],
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  resetAppStore()
})

function stubProfileLoad(profile: Record<string, unknown> = {}, home: Home = homeWithTeam) {
  return vi.spyOn(api, "get").mockImplementation((path: string) => {
    if (path === "/api/home") return Promise.resolve(home as never)
    if (path === "/api/connections") {
      return Promise.resolve({
        githubSignIn: true,
        sealing: true,
        shared: false,
        connections: [
          { kind: "github", name: "GitHub", connected: false },
          { kind: "agy", name: "agy", connected: false },
          { kind: "omp", name: "omp", connected: false },
        ],
      } as never)
    }
    return Promise.resolve({
      email: "lan@example.com",
      needsOnboarding: true,
      profileReady: Object.keys(profile).length > 0,
      profile,
      limits: { short: 120, long: 600, learned: 240 },
    } as never)
  })
}

test("OnboardingPage offers every new user their own connections first, then three quick questions, and saves the profile", async () => {
  resetAppStore(viewerUser)
  const getSpy = stubProfileLoad()
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  const sessSpy = vi.spyOn(api, "session").mockResolvedValue({ ...viewerUser, needsOnboarding: false, profileReady: true, displayName: "Lan Tran" })

  render(
    <MemoryRouter initialEntries={["/onboarding"]}>
      <Routes>
        <Route path="/onboarding" element={<OnboardingPage />} />
        <Route path="/" element={<div data-testid="home-landed">Home</div>} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByRole("heading", { name: "Connect your tools" })).toBeTruthy()
  expect(screen.getByText(/Runs need at least one agent connection/)).toBeTruthy()
  expect(await screen.findByTestId("connections-panel")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: /Next: Your preferences/ }))

  expect(await screen.findByRole("heading", { name: "How you decide" })).toBeTruthy()
  expect(screen.queryByText(/Step 1 of/)).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Simple over feature-rich" }))
  fireEvent.click(screen.getByRole("radio", { name: /Careful/ }))
  fireEvent.click(screen.getByRole("radio", { name: /One recommendation/ }))
  expect(screen.getByText(/The Observer also learns from the answers you give/)).toBeTruthy()
  expect(getSpy).not.toHaveBeenCalledWith("/api/account/learned", expect.anything())

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Finish setup" }))
  })
  expect(postSpy).toHaveBeenCalledWith(
    "/api/account/profile",
    expect.objectContaining({ tradeoffPriority: "Simple over feature-rich", riskTolerance: "careful", askStyle: "recommend" }),
  )
  expect(sessSpy).toHaveBeenCalled()
  expect(await screen.findByTestId("home-landed")).toBeTruthy()
})

test("Operator sign-up opens straight on the connections before the optional preferences", async () => {
  resetAppStore(operatorUser)
  stubProfileLoad()
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  vi.spyOn(api, "session").mockResolvedValue({ ...operatorUser, needsOnboarding: false, profileReady: false })

  render(
    <MemoryRouter initialEntries={["/onboarding"]}>
      <Routes>
        <Route path="/onboarding" element={<OnboardingPage />} />
        <Route path="/" element={<div data-testid="home-landed">Home</div>} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByRole("heading", { name: "Connect your tools" })).toBeTruthy()
  expect(await screen.findByTestId("connections-panel")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /Next: Your preferences/ }))
  expect(await screen.findByRole("heading", { name: "Your preferences" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Back to connections" })).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Back to connections" }))
  })
  expect(await screen.findByRole("heading", { name: "Connect your tools" })).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Finish setup" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/onboarding/skip")
  expect(await screen.findByTestId("home-landed")).toBeTruthy()
})

test("/profile is the Observer page now", async () => {
  resetAppStore(operatorUser)
  render(
    <MemoryRouter initialEntries={["/profile"]}>
      <Routes>
        <Route path="/profile" element={<ProfilePageView />} />
        <Route path="/observer" element={<div data-testid="observer-page">Observer</div>} />
      </Routes>
    </MemoryRouter>,
  )
  expect(await screen.findByTestId("observer-page")).toBeTruthy()
})

test("after onboarding a user without a team is asked to set one up, and the team is persisted and invited through the API", async () => {
  resetAppStore(viewerUser)
  stubProfileLoad({}, emptyHome)
  const postSpy = vi.spyOn(api, "post").mockImplementation((async (path: string) => {
    if (path === "/api/teams") return { ok: true, notice: "Created team Studio.", team: { slug: "studio", name: "Studio" } }
    if (path === "/api/t/studio/members/invite") return { ok: true, notice: "Invited ada@example.com to team studio as member." }
    return { ok: true }
  }) as typeof api.post)
  vi.spyOn(api, "session").mockResolvedValue({ ...viewerUser, needsOnboarding: false })

  render(
    <MemoryRouter initialEntries={["/onboarding"]}>
      <Routes>
        <Route path="/onboarding" element={<OnboardingPage />} />
        <Route path="/" element={<div data-testid="home-landed">Home</div>} />
        <Route path="/t/:team/people" element={<div data-testid="team-people">People</div>} />
      </Routes>
    </MemoryRouter>,
  )

  await screen.findByRole("heading", { name: "Connect your tools" })
  await act(async () => {
    fireEvent.click(screen.getAllByRole("button", { name: "Skip for now" })[0]!)
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/onboarding/skip")
  expect(await screen.findByRole("heading", { name: "Set up your team" })).toBeTruthy()

  fireEvent.change(screen.getByLabelText("Team name"), { target: { value: "Studio" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /Create team/ }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/teams", { name: "Studio", slug: "", description: "" })

  fireEvent.change(await screen.findByLabelText("Email or @handle"), { target: { value: "ada@example.com" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Send invite" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/t/studio/members/invite", { email: "ada@example.com", role: "developer" })
  expect(await screen.findByText("Invited ada@example.com to team studio as member.")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /Open Studio/ }))
  expect(await screen.findByTestId("team-people")).toBeTruthy()
})

test("the team step can be skipped and then lands on home without creating a team", async () => {
  resetAppStore(viewerUser)
  stubProfileLoad({}, emptyHome)
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  vi.spyOn(api, "session").mockResolvedValue({ ...viewerUser, needsOnboarding: false })

  render(
    <MemoryRouter initialEntries={["/onboarding"]}>
      <Routes>
        <Route path="/onboarding" element={<OnboardingPage />} />
        <Route path="/" element={<div data-testid="home-landed">Home</div>} />
      </Routes>
    </MemoryRouter>,
  )

  await screen.findByRole("heading", { name: "Connect your tools" })
  await act(async () => {
    fireEvent.click(screen.getAllByRole("button", { name: "Skip for now" })[0]!)
  })
  expect(await screen.findByRole("heading", { name: "Set up your team" })).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Skip for now" }))
  expect(await screen.findByTestId("home-landed")).toBeTruthy()
  expect(postSpy).not.toHaveBeenCalledWith("/api/teams", expect.anything())
})
