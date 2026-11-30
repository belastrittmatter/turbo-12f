import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { ApiError, api } from "@/api/client"
import { resetAppStore } from "@/lib/store"
import type { Home, LearnedPage } from "@/api/types"
import { emptyHome, operatorUser, viewerUser } from "@/lib/test-utils"
import { OnboardingPage, ProfilePageView } from "@/pages/profile"

// The connections themselves are tested with their page; onboarding only has to show them.
vi.mock("@/pages/setup", () => ({ ConnectionsPanel: () => <div data-testid="connections-panel" /> }))

const homeWithTeam: Home = {
  ...emptyHome,
  teams: [{ slug: "studio", name: "Studio", role: "owner", canManage: true, memberCount: 1, projectCount: 0, projects: [] }],
}

afterEach(() => {
  learned = { confirmed: [], suggestions: [], answers: 0 }
  cleanup()
  vi.restoreAllMocks()
  resetAppStore()
})

let learned: LearnedPage = { confirmed: [], suggestions: [], answers: 0 }

function stubProfileLoad(profile: Record<string, unknown> = {}, home: Home = homeWithTeam) {
  return vi.spyOn(api, "get").mockImplementation((path: string) => {
    if (path === "/api/home") return Promise.resolve(home as never)
    if (path === "/api/account/learned") return Promise.resolve(learned as never)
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

test("ProfilePageView keeps the form short, folds the optional lines away, and keeps what the person already said", async () => {
  resetAppStore(operatorUser)
  const getSpy = stubProfileLoad({ displayName: "Existing User", tradeoffPriority: "Fast over polished", riskTolerance: "bold" })
  const postSpy = vi
    .spyOn(api, "post")
    .mockRejectedValueOnce(new ApiError(400, "askStyle: choose one.", { askStyle: "Choose one of: recommend, options, rarely." }))
    .mockResolvedValueOnce({ ok: true } as never)
  vi.spyOn(api, "session").mockResolvedValue({ ...operatorUser, needsOnboarding: false, profileReady: true, displayName: "Existing User" })

  render(
    <MemoryRouter initialEntries={["/profile"]}>
      <Routes>
        <Route path="/profile" element={<ProfilePageView />} />
      </Routes>
    </MemoryRouter>,
  )

  const tradeoff = (await screen.findByLabelText("When there is a trade-off, what wins?")) as HTMLInputElement
  expect(tradeoff.value).toBe("Fast over polished")
  expect((screen.getByRole("radio", { name: /Bold/ }) as HTMLInputElement).checked).toBe(true)
  expect(screen.getAllByRole("radio")).toHaveLength(6)
  expect(screen.queryByRole("button", { name: /Connections/i })).toBeNull()
  expect(getSpy).not.toHaveBeenCalledWith("/api/connections", expect.anything())
  expect(screen.getByText("Your rules").closest("details")?.hasAttribute("open")).toBe(false)

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  })
  expect(await screen.findByText("Choose one of: recommend, options, rarely.")).toBeTruthy()

  fireEvent.click(screen.getByRole("radio", { name: /Only when it matters/ }))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  })
  await waitFor(() =>
    expect(postSpy).toHaveBeenLastCalledWith(
      "/api/account/profile",
      expect.objectContaining({ displayName: "Existing User", tradeoffPriority: "Fast over polished", riskTolerance: "bold", askStyle: "rarely" }),
    ),
  )
})

test("what the Observer learned waits for the person: confirm as written, edit before confirming, dismiss, forget", async () => {
  resetAppStore(operatorUser)
  learned = {
    confirmed: [{ id: "follows-recommendation", text: "You usually go with the recommended option (5 of 6 times).", at: "2026-11-30T10:00:00Z" }],
    suggestions: [
      { id: "ex-aaa", text: "When asked “Which palette?”, you chose “Warm”.", request: "r-1" },
      { id: "ex-bbb", text: "When asked “How many posts per page?”, you chose “10”.", request: "r-1" },
    ],
    answers: 9,
  }
  stubProfileLoad()
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)

  render(
    <MemoryRouter initialEntries={["/profile"]}>
      <Routes>
        <Route path="/profile" element={<ProfilePageView />} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByRole("heading", { name: "Learned from your answers" })).toBeTruthy()
  expect(await screen.findByText("The Observer remembers")).toBeTruthy()
  expect(postSpy).not.toHaveBeenCalled()

  const first = screen.getByText(/Which palette/).closest("li")!
  await act(async () => {
    fireEvent.click(within(first).getByRole("button", { name: "Confirm" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/learned", { action: "confirm", id: "ex-aaa", text: "When asked “Which palette?”, you chose “Warm”." })

  const second = screen.getByText(/How many posts/).closest("li")!
  fireEvent.click(within(second).getByRole("button", { name: "Edit" }))
  fireEvent.change(screen.getByLabelText("What the Observer remembers"), { target: { value: "I like 12 posts per page." } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/learned", { action: "confirm", id: "ex-bbb", text: "I like 12 posts per page." })

  await act(async () => {
    fireEvent.click(within(screen.getByText(/5 of 6 times/).closest("li")!).getByRole("button", { name: "Forget" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/learned", { action: "dismiss", id: "follows-recommendation", text: "" })
})

test("with no answers yet the Observer says what to do instead of showing an empty list", async () => {
  resetAppStore(operatorUser)
  stubProfileLoad()
  render(
    <MemoryRouter initialEntries={["/profile"]}>
      <Routes>
        <Route path="/profile" element={<ProfilePageView />} />
      </Routes>
    </MemoryRouter>,
  )
  expect(await screen.findByText(/Answer a few questions in your conversations/)).toBeTruthy()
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
