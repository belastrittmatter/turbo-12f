import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { ApiError, api } from "@/api/client"
import { resetAppStore } from "@/lib/store"
import type { Home } from "@/api/types"
import { emptyHome, operatorUser, viewerUser } from "@/lib/test-utils"
import { OnboardingPage, ProfilePageView } from "@/pages/profile"

const homeWithTeam: Home = {
  ...emptyHome,
  teams: [{ slug: "studio", name: "Studio", role: "owner", canManage: true, memberCount: 1, projectCount: 0, projects: [] }],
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
          { kind: "claude", name: "Claude", connected: false },
        ],
      } as never)
    }
    return Promise.resolve({
      email: "lan@example.com",
      needsOnboarding: true,
      profileReady: Object.keys(profile).length > 0,
      profile,
      limits: { short: 120, long: 600, sample: 1200, colors: 8 },
    } as never)
  })
}

test("OnboardingPage offers every new user their own connections first, then walks 5 profile steps, validates hex colors, and saves the profile", async () => {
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
  expect(await screen.findByRole("button", { name: "Connect Claude" })).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: /Next: Your preferences/ }))

  fireEvent.change(await screen.findByLabelText("Display name"), { target: { value: "Lan Tran" } })
  fireEvent.change(screen.getByLabelText("Your role"), { target: { value: "Project lead" } })
  fireEvent.click(screen.getByRole("button", { name: "Next" }))

  fireEvent.change(await screen.findByLabelText("Writing tone"), { target: { value: "Direct and calm" } })
  fireEvent.click(screen.getByRole("button", { name: "Brief" }))
  fireEvent.click(screen.getByRole("button", { name: "Next" }))

  fireEvent.change(await screen.findByLabelText("Default tradeoff priority"), { target: { value: "Simplicity first" } })
  fireEvent.click(screen.getByRole("button", { name: "Next" }))

  const hexInput = await screen.findByLabelText("Favorite colors and accents")
  fireEvent.change(hexInput, { target: { value: "not-a-color" } })
  fireEvent.click(screen.getByRole("button", { name: "Add color" }))
  expect(screen.getByRole("alert").textContent).toMatch(/hex color/i)

  fireEvent.change(hexInput, { target: { value: "#059669" } })
  fireEvent.click(screen.getByRole("button", { name: "Add color" }))
  expect(screen.queryByRole("alert")).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Next" }))

  fireEvent.change(await screen.findByLabelText("Questions Observer may answer for you"), { target: { value: "Palette and headings" } })
  expect(getSpy).toHaveBeenCalledWith("/api/connections", expect.anything())
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Finish setup" }))
  })

  expect(postSpy).toHaveBeenCalledWith(
    "/api/account/profile",
    expect.objectContaining({
      displayName: "Lan Tran",
      role: "Project lead",
      writingTone: "Direct and calm",
      conciseness: "brief",
      tradeoffPriority: "Simplicity first",
      favoriteColors: ["#059669"],
      observerMayAnswer: "Palette and headings",
    }),
  )
  expect(sessSpy).toHaveBeenCalled()
  expect(await screen.findByTestId("home-landed")).toBeTruthy()
})

test("Operator sign-up opens straight on GitHub, agy, omp, and Claude Code connections before optional personal preferences", async () => {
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
  expect(await screen.findByRole("button", { name: "Connect GitHub" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Connect agy" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Connect omp" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Connect Claude" })).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /Next: Your preferences/ }))
  expect(await screen.findByRole("heading", { name: "Your preferences" })).toBeTruthy()
  expect(screen.getByText("Step 1 of 5")).toBeTruthy()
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

test("ProfilePageView loads only the 5 Observer profile steps with zero host setup requests", async () => {
  resetAppStore(operatorUser)
  const getSpy = stubProfileLoad({
    displayName: "Existing User",
    favoriteColors: ["#2563EB"],
    visualMood: "Minimal editorial",
  })
  const postSpy = vi
    .spyOn(api, "post")
    .mockRejectedValueOnce(new ApiError(400, "writingTone: keep under 120 characters.", { writingTone: "Keep under 120 characters." }))
    .mockResolvedValueOnce({ ok: true } as never)
  vi.spyOn(api, "session").mockResolvedValue({ ...operatorUser, needsOnboarding: false, profileReady: true, displayName: "Updated User" })

  render(
    <MemoryRouter initialEntries={["/profile"]}>
      <Routes>
        <Route path="/profile" element={<ProfilePageView />} />
      </Routes>
    </MemoryRouter>,
  )

  const nameInput = (await screen.findByLabelText("Display name")) as HTMLInputElement
  expect(nameInput.value).toBe("Existing User")
  expect(screen.getByText("Step 1 of 5")).toBeTruthy()
  expect(screen.queryByRole("button", { name: /Connections/i })).toBeNull()
  expect(getSpy).not.toHaveBeenCalledWith("/api/connections", expect.anything())

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  })
  expect(await screen.findByText("Keep under 120 characters.")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /Identity/i }))
  fireEvent.click(screen.getByRole("button", { name: /Engineering lead/ }))
  expect((screen.getByLabelText("Your role") as HTMLInputElement).value).toBe("Engineering lead")

  fireEvent.click(screen.getByRole("button", { name: /Visual taste/i }))
  fireEvent.click(screen.getByRole("button", { name: /Warm Bakery/ }))
  expect((screen.getByLabelText("Visual mood") as HTMLInputElement).value).toBe("Warm and tactile")

  fireEvent.click(screen.getByRole("button", { name: /Boundaries/i }))
  fireEvent.click(screen.getByRole("button", { name: /Pricing, billing, or plan copy/ }))

  fireEvent.click(screen.getByRole("button", { name: /Identity/i }))
  fireEvent.change(screen.getByLabelText("Display name"), { target: { value: "Updated User" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  })
  await waitFor(() =>
    expect(postSpy).toHaveBeenCalledWith(
      "/api/account/profile",
      expect.objectContaining({
        displayName: "Updated User",
        role: "Engineering lead",
        visualMood: "Warm and tactile",
        observerMustWait: "Pricing, billing, or plan copy",
      }),
    ),
  )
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
  expect(postSpy).toHaveBeenCalledWith("/api/t/studio/members/invite", { email: "ada@example.com", role: "member" })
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
