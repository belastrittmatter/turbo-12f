import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes, useNavigate } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { Home } from "@/api/types"
import type { Agent } from "@/components/agent-tile"
import { AppShell } from "@/components/app-shell"
import { ensureFreshHome, fetchHome, HOME_FRESH_MS } from "@/lib/home"
import { resetAppStore, useApp } from "@/lib/store"
import { deferred, emptyHome, observerOff, operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser, type SignedIn } from "@/lib/test-utils"
import { HomePage } from "@/pages/home"

const sampleHome: Home = {
  requests: [
    {
      id: "r-20261122-100000-aaaa",
      title: "Bakery blog: comments",
      fullTitle: "Bakery blog: reader comments",
      project: "bakery-blog",
      now: "Ready to review",
      state: "confirmed",
      tasksDone: 1,
      tasksTotal: 2,
      updated: 1700000000,
    },
  ],
  projects: ["bakery-blog"],
  seen: [],
  inbox: [],
  testing: [],
  projectStats: [{ name: "bakery-blog", requests: 1, active: 1, role: "admin", healthy: true }],
}

const sampleAgent: Agent = {
  harness: "omp",
  model: "claude-sonnet-5-5",
  thinking: "",
  set: true,
  error: "",
  harnesses: ["omp"],
  models: { omp: ["claude-sonnet-5-5"] },
  thinkingLevels: { omp: ["off", "minimal", "low", "medium", "high", "xhigh", "max"] },
}

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
})

afterEach(() => {
  teardownShellTestEnv()
})

function stubApi(onHome: (signal?: AbortSignal) => Promise<Home>) {
  return vi.spyOn(api, "get").mockImplementation((path: string, signal?: AbortSignal) => {
    if (path === "/api/home") return onHome(signal) as never
    if (path === "/api/agent") return Promise.resolve(sampleAgent as never)
    if (path === "/api/observer") return Promise.resolve(observerOff as never)
    if (path === "/api/approvals") return Promise.resolve({ pending: [], recent: [] } as never)
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
}

function homeCalls(spy: ReturnType<typeof stubApi>) {
  return spy.mock.calls.filter(([p]) => p === "/api/home").length
}

function NavProbe() {
  const navigate = useNavigate()
  return (
    <div>
      <button type="button" onClick={() => navigate("/scorecard")}>
        Go away
      </button>
      <button type="button" onClick={() => navigate("/")}>
        Back home
      </button>
    </div>
  )
}

function ShellWithRoutes({ user }: { user: SignedIn }) {
  return (
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route element={<AppShell user={user} />}>
          <Route
            path="/"
            element={
              <>
                <NavProbe />
                <HomePage />
              </>
            }
          />
          <Route path="/scorecard" element={<NavProbe />} />
        </Route>
      </Routes>
    </MemoryRouter>
  )
}

test("deduplicates initial /api/home fetch across AppSidebar, HomePage, and CommandMenu", async () => {
  const first = deferred<Home>()
  const second = deferred<Home>()
  let count = 0
  const spy = stubApi(() => {
    count++
    return count === 1 ? first.promise : second.promise
  })

  render(<ShellWithRoutes user={operatorUser} />)
  await act(async () => {})
  expect(homeCalls(spy)).toBe(1)

  act(() => {
    useApp.getState().setCommandOpen(true)
  })
  await act(async () => {})
  expect(homeCalls(spy)).toBe(1)

  await act(async () => {
    first.resolve(sampleHome)
  })
  expect(screen.getAllByText("Bakery blog: comments").length).toBeGreaterThanOrEqual(1)

  act(() => {
    useApp.getState().setCommandOpen(false)
  })
  act(() => {
    useApp.getState().setCommandOpen(true)
  })
  await act(async () => {})
  expect(homeCalls(spy)).toBe(1)

  act(() => {
    useApp.getState().setCommandOpen(false)
  })
  vi.advanceTimersByTime(HOME_FRESH_MS + 100)
  act(() => {
    useApp.getState().setCommandOpen(true)
  })
  await act(async () => {})
  expect(homeCalls(spy)).toBe(2)

  await act(async () => {
    second.resolve({
      ...sampleHome,
      requests: [{ ...sampleHome.requests[0]!, id: "r-20261122-100001-bbbb", title: "Refreshed title", fullTitle: "Refreshed title" }],
    })
  })
  expect(screen.getAllByText("Refreshed title").length).toBeGreaterThanOrEqual(1)
})

test("renders cached home immediately on return navigation, keeps content on refresh error, and recovers on retry", async () => {
  let mode: "ok" | "fail" | "recover" = "ok"
  const updated: Home = {
    ...sampleHome,
    projects: ["updated-bakery"],
    requests: [{ ...sampleHome.requests[0]!, title: "Updated bakery feature", fullTitle: "Updated bakery feature" }],
  }
  const spy = stubApi(() => {
    if (mode === "ok") return Promise.resolve(sampleHome)
    if (mode === "fail") return Promise.reject(new ApiError(503, "Factory offline"))
    return Promise.resolve(updated)
  })

  render(<ShellWithRoutes user={operatorUser} />)
  await act(async () => {})
  expect(screen.getByLabelText("What do you want?")).toBeTruthy()
  expect(screen.getByRole("combobox", { name: "Project" }).textContent).toContain("New project")
  expect(screen.queryByPlaceholderText("Search conversations")).toBeNull()
  expect(homeCalls(spy)).toBe(1)

  fireEvent.click(screen.getByRole("button", { name: "Go away" }))
  await act(async () => {})

  mode = "fail"
  fireEvent.click(screen.getByRole("button", { name: "Back home" }))
  expect(screen.queryByLabelText("Loading")).toBeNull()
  expect(screen.getByLabelText("What do you want?")).toBeTruthy()

  await act(async () => {})
  expect(homeCalls(spy)).toBe(2)
  expect(screen.getByText(/The page could not be refreshed: Factory offline/)).toBeTruthy()
  expect(screen.getByLabelText("What do you want?")).toBeTruthy()

  mode = "recover"
  fireEvent.click(screen.getByRole("button", { name: "Try again" }))
  await act(async () => {})
  expect(homeCalls(spy)).toBe(3)
  expect(screen.queryByText(/The page could not be refreshed/)).toBeNull()
  fireEvent.click(screen.getByRole("combobox", { name: "Project" }))
  await act(async () => {})
  expect(screen.getByRole("option", { name: /updated-bakery/ })).toBeTruthy()
})

test("preselects the project named in the ?project= param and ignores unknown names", async () => {
  vi.useRealTimers()
  resetAppStore({ ...operatorUser, mail: false, email: "op@example.com", operator: true })
  stubApi(() => Promise.resolve(sampleHome))
  const view = render(
    <MemoryRouter initialEntries={["/?project=bakery-blog"]}>
      <HomePage />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect(screen.getByRole("combobox", { name: "Project" }).textContent).toContain("bakery-blog")

  view.unmount()
  render(
    <MemoryRouter initialEntries={["/?project=nope"]}>
      <HomePage />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect(screen.getByRole("combobox", { name: "Project" }).textContent).toContain("New project")
})

test("the composer is off with a one-line reason when the team role cannot run the factory", async () => {
  vi.useRealTimers()
  const pm = { slug: "studio", name: "Studio", role: "pm" as const, caps: { run: false, answer: true, notes: true, signOff: true, manage: false }, canManage: false, memberCount: 2, projectCount: 1, projects: ["bakery-blog"] }
  const can = { startConversation: { allowed: true }, createProject: { allowed: true }, send: { allowed: true }, teams: { studio: { role: "pm" as const, run: false, answer: true, notes: true, signOff: true, manage: false, reason: "Your role (PM) can't send to the factory. Ask an admin for Developer." } } }
  resetAppStore({ ...viewerUser, can })
  stubApi(() => Promise.resolve({ ...sampleHome, teams: [pm], projectTeams: { "bakery-blog": "studio" } }))
  render(
    <MemoryRouter initialEntries={["/"]}>
      <HomePage />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect(screen.getByText("Your role (PM) can't send to the factory. Ask an admin for Developer.")).toBeTruthy()
  expect((screen.getByRole("textbox", { name: "What do you want?" }) as HTMLInputElement).disabled).toBe(true)
  expect((screen.getByRole("button", { name: /Send|Start/ }) as HTMLButtonElement).disabled).toBe(true)

  cleanup()
  resetAppStore({ ...viewerUser, can: { ...can, teams: { studio: { ...can.teams.studio, role: "developer" as const, run: true, reason: undefined } } } })
  render(
    <MemoryRouter initialEntries={["/"]}>
      <HomePage />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect(screen.queryByText(/can't send to the factory/)).toBeNull()
  expect((screen.getByRole("textbox", { name: "What do you want?" }) as HTMLInputElement).disabled).toBe(false)
})

test("aborts underlying fetchHome only after all waiters abort and resets across user switch", async () => {
  const flight = deferred<Home>()
  let capturedSignal: AbortSignal | undefined
  stubApi((signal) => {
    capturedSignal = signal
    return flight.promise
  })

  const c1 = new AbortController()
  const c2 = new AbortController()
  const p1 = fetchHome(c1.signal)
  const p2 = ensureFreshHome(c2.signal)

  c1.abort()
  await expect(p1).rejects.toMatchObject({ name: "AbortError" })
  expect(capturedSignal?.aborted).toBe(false)

  await act(async () => {
    flight.resolve(sampleHome)
  })
  await expect(p2).resolves.toEqual(sampleHome)

  useApp.getState().setSession(viewerUser)
  expect(useApp.getState().home).toBeNull()
  expect(useApp.getState().homeAt).toBe(0)

  const flight2 = deferred<Home>()
  let signal2: AbortSignal | undefined
  stubApi((signal) => {
    signal2 = signal
    return flight2.promise
  })
  const c3 = new AbortController()
  const p3 = fetchHome(c3.signal)
  c3.abort()
  await expect(p3).rejects.toMatchObject({ name: "AbortError" })
  expect(signal2?.aborted).toBe(true)
})

test("renders empty home cleanly for operator and non-operator viewer", async () => {
  stubApi(() => Promise.resolve(emptyHome))

  const view = render(
    <MemoryRouter>
      <HomePage />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect(screen.queryByText("Connect your first repository")).toBeNull()
  expect(screen.queryByText(/No project selected/)).toBeNull()
  expect(screen.queryByRole("button", { name: "Connect GitHub repo" })).toBeNull()
  expect(screen.getByRole("combobox", { name: "Project" }).textContent).toContain("New project")
  expect(screen.getByText("What would you like to build?")).toBeTruthy()
  expect(screen.getByLabelText("What do you want?")).toBeTruthy()
  expect(screen.queryByPlaceholderText("Search conversations")).toBeNull()
  expect(screen.queryByText("Start a conversation")).toBeNull()
  expect(screen.queryByText("Nothing is waiting for you.")).toBeNull()

  view.unmount()
  resetAppStore(viewerUser)
  render(
    <MemoryRouter>
      <HomePage />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect(screen.queryByText("No project access yet")).toBeNull()
  expect(screen.getByLabelText("What do you want?")).toBeTruthy()
})

test("New conversation is the composer alone: no needs-you, in-progress or finished lists, no pointer to All projects", async () => {
  stubApi(() => Promise.resolve({ ...sampleHome, inbox: [{ request: "r-20261122-100000-aaaa", title: "Bakery blog: comments", what: "Waiting for your OK", kind: "signoff", lane: "L1" }] }))

  render(
    <MemoryRouter>
      <HomePage />
    </MemoryRouter>,
  )
  await act(async () => {})
  expect(screen.getByLabelText("What do you want?")).toBeTruthy()
  expect(screen.queryByRole("heading", { name: /Needs you|In progress|Finished/ })).toBeNull()
  expect(screen.queryByText("Bakery blog: comments")).toBeNull()
  expect(screen.queryByText(/Already started something/)).toBeNull()
})

const homeData: Home = {
  requests: [
    {
      id: "r-20261125-100000-aaaa",
      title: "Add wishlist",
      fullTitle: "Add wishlist",
      project: "shop",
      now: "Talking it through",
      state: "asking",
      tasksDone: 0,
      tasksTotal: 0,
      updated: 1700000000,
      source: {
        ref: "acme/shop#42",
        url: "https://github.com/acme/shop/issues/42",
        title: "Add wishlist",
        state: "open",
      },
    },
  ],
  projects: ["shop"],
  seen: ["shop"],
  inbox: [],
  testing: [],
  projectStats: [{ name: "shop", requests: 1, active: 1, role: "developer", healthy: true }],
}

function mountHome(operator = true) {
  vi.useRealTimers()
  resetAppStore({ ...operatorUser, mail: false, email: "op@example.com", operator })
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/agent") {
      return { harness: "agy", model: "gemini-4-neon", thinking: "medium", set: true, error: "", harnesses: ["agy"], models: { agy: ["gemini-4-neon"] }, thinkingLevels: { agy: ["low", "medium", "high", "xhigh"] } }
    }
    return homeData
  })
  render(
    <MemoryRouter initialEntries={["/?project=shop"]}>
      <Routes>
        <Route path="/" element={<HomePage />} />
        <Route path="/c/:id" element={<div data-testid="conv-route">Conversation</div>} />
      </Routes>
    </MemoryRouter>,
  )
}

function openIssueTray() {
  fireEvent.click(screen.getByRole("button", { name: "Add attachment" }))
  return screen.findByRole("menuitem", { name: "Add GitHub issue" }).then((item) => {
    fireEvent.click(item)
    return screen.findByLabelText("GitHub issue (optional)")
  })
}

test("starts a request from a GitHub issue URL without typed text and displays source badge", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ id: "r-new-1" })
  mountHome(true)

  expect(await screen.findByLabelText("What do you want?")).toBeTruthy()
  expect(screen.queryByRole("heading", { name: "Agent" })).toBeNull()
  const issueInput = await openIssueTray()

  fireEvent.change(issueInput, { target: { value: "https://github.com/acme/shop/issues/99" } })
  const startBtn = screen.getByRole("button", { name: "Start" }) as HTMLButtonElement
  expect(startBtn.disabled).toBe(false)

  await act(async () => {
    fireEvent.click(startBtn)
  })

  expect(postSpy).toHaveBeenCalledWith("/api/conversations", {
    text: "",
    project: "shop",
    issue: "https://github.com/acme/shop/issues/99",
  })
  expect(await screen.findByTestId("conv-route")).toBeTruthy()
})

test("rejects pull request URLs client-side and shows upstream auth errors inline", async () => {
  const postSpy = vi.spyOn(api, "post").mockRejectedValue(new ApiError(502, "GitHub authentication is missing or expired; run `gh auth login`."))
  mountHome(true)

  await screen.findByLabelText("What do you want?")
  const issueInput = await openIssueTray()
  fireEvent.change(issueInput, { target: { value: "https://github.com/acme/shop/pull/99" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start" }))
  })

  expect(postSpy).not.toHaveBeenCalled()
  expect(await screen.findByText(/Pull requests are not supported/)).toBeTruthy()

  fireEvent.change(issueInput, { target: { value: "acme/shop#99" } })
  fireEvent.change(screen.getByLabelText("What do you want?"), { target: { value: "Keep checkout brief" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start" }))
  })

  expect(postSpy).toHaveBeenCalledWith("/api/conversations", {
    text: "Keep checkout brief",
    project: "shop",
    issue: "acme/shop#99",
  })
  expect(await screen.findByText(/GitHub authentication is missing or expired/)).toBeTruthy()
})

test("preserves existing free-text submission when GitHub issue input is blank", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ id: "r-new-2" })
  mountHome(true)

  const textarea = await screen.findByLabelText("What do you want?")
  fireEvent.change(textarea, { target: { value: "A blog for my bakery" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start" }))
  })

  expect(postSpy).toHaveBeenCalledWith("/api/conversations", {
    text: "A blog for my bakery",
    project: "shop",
  })
})

test("Start a request supports picker, remove, drag-drop, image-only submit, and preserves text on error", async () => {
  const postSpy = vi.spyOn(api, "post").mockRejectedValueOnce(new Error("server rejected")).mockResolvedValueOnce({ id: "r-new-1" } as never)
  mountHome(true)
  await act(async () => {})

  const startBtn = await screen.findByRole("button", { name: "Start" })
  expect((startBtn as HTMLButtonElement).disabled).toBe(true)

  const fileInput = screen.getByLabelText("Choose image files")
  const png = new File([new Uint8Array([1, 2, 3])], "wireframe.png", { type: "image/png" })
  fireEvent.change(fileInput, { target: { files: [png] } })

  expect(await screen.findByRole("button", { name: "Remove wireframe.png" })).toBeTruthy()
  expect((startBtn as HTMLButtonElement).disabled).toBe(false)

  const textarea = screen.getByLabelText("What do you want?") as HTMLTextAreaElement
  fireEvent.change(textarea, { target: { value: "Keep my typed prompt" } })

  const svg = new File(["<svg/>"], "bad.svg", { type: "image/svg+xml" })
  fireEvent.drop(textarea.closest("form")!, { dataTransfer: { files: [svg], types: ["Files"] } })
  expect(screen.queryByRole("button", { name: "Remove bad.svg" })).toBeNull()
  expect(textarea.value).toBe("Keep my typed prompt")

  fireEvent.click(startBtn)
  await act(async () => {})
  expect(postSpy).toHaveBeenCalledTimes(1)
  expect(textarea.value).toBe("Keep my typed prompt")

  fireEvent.click(screen.getByRole("button", { name: "Remove wireframe.png" }))
  expect(screen.queryByRole("button", { name: "Remove wireframe.png" })).toBeNull()

  const webp = new File([new Uint8Array([4, 5, 6])], "drop.webp", { type: "image/webp" })
  fireEvent.drop(textarea.closest("form")!, { dataTransfer: { files: [webp], types: ["Files"] } })
  fireEvent.change(textarea, { target: { value: "" } })
  expect((startBtn as HTMLButtonElement).disabled).toBe(false)

  fireEvent.click(startBtn)
  await act(async () => {})
  expect(postSpy).toHaveBeenCalledTimes(2)
  const sentBody = postSpy.mock.calls[1]?.[1]
  expect(sentBody).toBeInstanceOf(FormData)
  if (sentBody instanceof FormData) {
    expect(sentBody.getAll("images")).toHaveLength(1)
  }
})

test("rapid double-clicks on Start submit only once", async () => {
  let resolvePost!: (v: { id: string }) => void
  const postSpy = vi.spyOn(api, "post").mockImplementation(
    () =>
      new Promise<{ id: string }>((r) => {
        resolvePost = r
      }) as never,
  )
  mountHome(true)
  await act(async () => {})

  const textarea = await screen.findByLabelText("What do you want?")
  fireEvent.change(textarea, { target: { value: "Build a blog" } })
  const startBtn = screen.getByRole("button", { name: "Start" })
  fireEvent.click(startBtn)
  fireEvent.click(startBtn)
  expect(postSpy).toHaveBeenCalledTimes(1)

  resolvePost({ id: "r-new-2" })
  await act(async () => {})
})

test("submits FormData carrying both issue ref and attached images, and preserves both when validation fails", async () => {
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ id: "r-new-3" } as never)
  mountHome(true)

  await screen.findByLabelText("What do you want?")
  const issueInput = await openIssueTray()
  const fileInput = screen.getByLabelText("Choose image files")
  const png = new File([new Uint8Array([1, 2, 3])], "wireframe.png", { type: "image/png" })
  fireEvent.change(fileInput, { target: { files: [png] } })
  expect(await screen.findByRole("button", { name: "Remove wireframe.png" })).toBeTruthy()

  fireEvent.change(issueInput, { target: { value: "https://github.com/acme/shop/pull/99" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start" }))
  })
  expect(postSpy).not.toHaveBeenCalled()
  expect(await screen.findByText(/Pull requests are not supported/)).toBeTruthy()
  expect(screen.getByRole("button", { name: "Remove wireframe.png" })).toBeTruthy()

  fireEvent.change(issueInput, { target: { value: "https://github.com/acme/shop/issues/99" } })
  fireEvent.change(screen.getByLabelText("What do you want?"), { target: { value: "Use dark header" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start" }))
  })

  expect(postSpy).toHaveBeenCalledTimes(1)
  const sentBody = postSpy.mock.calls[0]?.[1]
  expect(sentBody).toBeInstanceOf(FormData)
  if (sentBody instanceof FormData) {
    expect(sentBody.get("issue")).toBe("https://github.com/acme/shop/issues/99")
    expect(sentBody.get("text")).toBe("Use dark header")
    expect(sentBody.get("project")).toBe("shop")
    expect(sentBody.getAll("images")).toHaveLength(1)
  }
  expect(await screen.findByTestId("conv-route")).toBeTruthy()
})

test("RepoPicker selects GitHub repo from dropdown, supports paste, shows auth notice, and renders repo badges", async () => {
  vi.useRealTimers()
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ id: "r-repo-1" } as never)
  resetAppStore({ ...operatorUser, mail: false, email: "op@example.com", operator: true })
  let authed = true
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/agent") return sampleAgent as never
    if (path === "/api/github/repos") {
      if (!authed) {
        return { authenticated: false, error: "Run gh auth login to list your repositories.", repos: [] } as never
      }
      return {
        authenticated: true,
        repos: [
          {
            fullName: "acme/external-app",
            owner: "acme",
            name: "external-app",
            defaultBranch: "main",
            htmlUrl: "https://github.com/acme/external-app",
            language: "TypeScript",
            private: true,
            description: "Existing SaaS app",
          },
        ],
      } as never
    }
    return {
      ...homeData,
      requests: [
        ...homeData.requests,
        {
          id: "r-20261125-100001-bbbb",
          title: "Improve footer",
          fullTitle: "Improve footer",
          project: "external-app",
          repository: { slug: "acme/external-app", url: "https://github.com/acme/external-app" },
          now: "Talking it through",
          state: "asking",
          tasksDone: 0,
          tasksTotal: 0,
          updated: 1700000100,
        },
      ],
      projectRepos: { "external-app": "acme/external-app" },
      projectStats: [
        ...homeData.projectStats,
        { name: "external-app", repository: "acme/external-app", requests: 1, active: 1, role: "admin", healthy: true },
      ],
    } as never
  })

  render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route path="/" element={<HomePage />} />
        <Route path="/c/:id" element={<div data-testid="conv-route">Conversation</div>} />
      </Routes>
    </MemoryRouter>,
  )

  const trigger = await screen.findByRole("combobox", { name: "Project" })
  expect(screen.queryByRole("heading", { name: "Projects" })).toBeNull()
  expect(screen.queryByRole("link", { name: /Monitor project/ })).toBeNull()
  fireEvent.click(trigger)
  const repoOption = await screen.findByRole("option", { name: /acme\/external-app/ })
  fireEvent.click(repoOption)

  fireEvent.change(screen.getByLabelText("What do you want?"), { target: { value: "Add billing settings" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/conversations", {
    text: "Add billing settings",
    project: "",
    repo: "acme/external-app",
  })

  cleanup()
  resetAppStore({ ...operatorUser, mail: false, email: "op@example.com", operator: true })
  postSpy.mockClear()
  authed = false
  render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route path="/" element={<HomePage />} />
        <Route path="/c/:id" element={<div data-testid="conv-route">Conversation</div>} />
      </Routes>
    </MemoryRouter>,
  )

  fireEvent.click(await screen.findByRole("combobox", { name: "Project" }))
  const pasteInput = await screen.findByLabelText("Paste GitHub repository")
  fireEvent.change(pasteInput, { target: { value: "https://github.com/acme/shop/issues/1" } })
  fireEvent.click(screen.getByRole("button", { name: "Use repo" }))
  expect(await screen.findByText(/not an issue or pull request/)).toBeTruthy()

  fireEvent.change(pasteInput, { target: { value: "https://github.com/acme/pasted-repo" } })
  fireEvent.click(screen.getByRole("button", { name: "Use repo" }))
  expect((await screen.findAllByText("acme/pasted-repo")).length).toBeGreaterThanOrEqual(1)

  fireEvent.click(screen.getByRole("combobox", { name: "Project" }))
  expect(await screen.findByText(/Run gh auth login/)).toBeTruthy()
  expect(screen.queryByRole("option", { name: "New Project" })).toBeNull()
  expect(screen.getByRole("button", { name: /Create new project/ })).toBeTruthy()
  expect(screen.getByRole("button", { name: /Connect repo/ })).toBeTruthy()
  fireEvent.click(screen.getByRole("option", { name: /shop/ }))

  fireEvent.change(screen.getByLabelText("What do you want?"), { target: { value: "Shop follow-up" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/conversations", {
    text: "Shop follow-up",
    project: "shop",
  })

  cleanup()
  postSpy.mockClear()
  resetAppStore({ ...operatorUser, mail: false, email: "op@example.com", operator: true })
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/agent") return sampleAgent as never
    return emptyHome as never
  })
  render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route path="/" element={<HomePage />} />
        <Route path="/c/:id" element={<div data-testid="draft-started">Started draft</div>} />
      </Routes>
    </MemoryRouter>,
  )
  fireEvent.change(await screen.findByLabelText("What do you want?"), { target: { value: "Greenfield starter" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/conversations", {
    text: "Greenfield starter",
    project: "",
  })
  expect(await screen.findByTestId("draft-started")).toBeTruthy()
})

test("connects GitHub repository and initializes local repository via ConnectProjectDialog", async () => {
  vi.useRealTimers()
  resetAppStore(operatorUser)
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/home") return emptyHome as never
    if (path === "/api/agent") return sampleAgent as never
    if (path === "/api/observer") return observerOff as never
    if (path === "/api/approvals") return { pending: [], recent: [] } as never
    if (path === "/api/projects") return { seen: [] } as never
    if (path.startsWith("/api/github/repos")) {
      return {
        authenticated: true,
        repos: [
          { fullName: "acme/storefront", owner: "acme", name: "storefront", defaultBranch: "main", htmlUrl: "https://github.com/acme/storefront", private: false },
        ],
      } as never
    }
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({
    ok: true,
    project: { name: "bakery-blog", defaultBranch: "main", stagingBranch: "staging", created: true, projectType: "web-app" },
  } as never)

  render(
    <MemoryRouter>
      <HomePage />
    </MemoryRouter>,
  )

  fireEvent.click(await screen.findByRole("combobox", { name: "Project" }))
  fireEvent.click(await screen.findByRole("button", { name: /Create new project/ }))
  fireEvent.change(await screen.findByLabelText("Name"), { target: { value: "bakery-blog" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Create repository" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/projects", { name: "bakery-blog", type: "web-app" })

  postSpy.mockResolvedValueOnce({
    ok: true,
    project: { name: "shop", repository: "acme/storefront", defaultBranch: "main", stagingBranch: "staging", projectType: "web-app" },
  } as never)
  fireEvent.click(await screen.findByRole("combobox", { name: "Project" }))
  fireEvent.click(await screen.findByRole("button", { name: /Connect repo/ }))
  fireEvent.change(await screen.findByLabelText("GitHub repository"), { target: { value: "acme/storefront" } })
  fireEvent.change(screen.getByLabelText("Name (optional)"), { target: { value: "shop" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Connect repository" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/projects", { repo: "acme/storefront", name: "shop" })
})

test("supports multi-issue selection up to limit and drops mismatched issues when switching repositories", async () => {
  vi.useRealTimers()
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ id: "r-multi-1" } as never)
  resetAppStore({ ...operatorUser, mail: false, email: "op@example.com", operator: true })
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/agent") return sampleAgent as never
    if (path.startsWith("/api/github/repos")) {
      return {
        authenticated: true,
        repos: [
          { fullName: "acme/app-one", owner: "acme", name: "app-one", defaultBranch: "main", htmlUrl: "https://github.com/acme/app-one", private: false },
          { fullName: "acme/app-two", owner: "acme", name: "app-two", defaultBranch: "main", htmlUrl: "https://github.com/acme/app-two", private: false },
        ],
      } as never
    }
    if (path.startsWith("/api/github/issues")) {
      return {
        authenticated: true,
        repository: "acme/app-one",
        maxIssues: 5,
        issues: [
          { owner: "acme", repo: "app-one", number: 1, ref: "acme/app-one#1", url: "https://github.com/acme/app-one/issues/1", title: "First issue", state: "open" },
          { owner: "acme", repo: "app-one", number: 2, ref: "acme/app-one#2", url: "https://github.com/acme/app-one/issues/2", title: "Second issue", state: "open" },
          { owner: "acme", repo: "app-one", number: 3, ref: "acme/app-one#3", url: "https://github.com/acme/app-one/issues/3", title: "Third issue", state: "open" },
        ],
      } as never
    }
    return {
      ...homeData,
      maxIssues: 5,
      requests: [
        {
          id: "r-multi-existing",
          title: "Combined batch",
          fullTitle: "Combined batch",
          project: "shop",
          now: "Waiting its turn",
          state: "waiting",
          tasksDone: 0,
          tasksTotal: 0,
          updated: 1700000000,
          sources: [
            { ref: "acme/shop#1", title: "One" },
            { ref: "acme/shop#2", title: "Two" },
            { ref: "acme/shop#3", title: "Three" },
          ],
        },
      ],
    } as never
  })

  render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route path="/" element={<HomePage />} />
        <Route path="/c/:id" element={<div data-testid="conv-route">Conversation</div>} />
      </Routes>
    </MemoryRouter>,
  )

  fireEvent.click(await screen.findByRole("combobox", { name: "Project" }))
  fireEvent.click(await screen.findByRole("option", { name: /acme\/app-one/ }))

  await openIssueTray()
  fireEvent.click(await screen.findByRole("combobox", { name: "Browse repository issues" }))
  fireEvent.click(await screen.findByRole("option", { name: /#1.*First issue/ }))
  fireEvent.click(screen.getByRole("option", { name: /#2.*Second issue/ }))
  expect(screen.getByText("2 of 5 issues")).toBeTruthy()

  fireEvent.click(screen.getByRole("combobox", { name: "Project" }))
  fireEvent.click(await screen.findByRole("option", { name: /acme\/app-two/ }))
  expect(screen.getByText("0 of 5 issues")).toBeTruthy()

  const issueInput = screen.getByLabelText("GitHub issue (optional)")
  const addBtn = screen.getByRole("button", { name: "Add issue" })
  for (let n = 1; n <= 5; n++) {
    fireEvent.change(issueInput, { target: { value: `#${n}` } })
    fireEvent.click(addBtn)
  }
  expect(screen.getByText("5 of 5 issues")).toBeTruthy()
  fireEvent.change(issueInput, { target: { value: "#6" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start" }))
  })
  expect(postSpy).not.toHaveBeenCalled()
  expect(await screen.findByText(/up to 5 GitHub issues/i)).toBeTruthy()

  fireEvent.change(issueInput, { target: { value: "" } })
  fireEvent.click(screen.getByRole("button", { name: "Remove acme/app-two#5" }))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/conversations", {
    text: "",
    project: "",
    repo: "acme/app-two",
    issue: ["acme/app-two#1", "acme/app-two#2", "acme/app-two#3", "acme/app-two#4"],
  })
})

test("respects per-project projectMaxIssues cap above default 5 in StartRequest", async () => {
  vi.useRealTimers()
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ id: "r-cap-8" } as never)
  resetAppStore({ ...operatorUser, mail: false, email: "op@example.com", operator: true })
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/agent") return sampleAgent as never
    return {
      ...homeData,
      maxIssues: 5,
      projectRepos: { shop: "acme/shop" },
      projectMaxIssues: { shop: 8 },
    } as never
  })

  render(
    <MemoryRouter initialEntries={["/?project=shop"]}>
      <Routes>
        <Route path="/" element={<HomePage />} />
        <Route path="/c/:id" element={<div data-testid="conv-route">Conversation</div>} />
      </Routes>
    </MemoryRouter>,
  )

  await screen.findByLabelText("What do you want?")
  const issueInput = await openIssueTray()
  expect(await screen.findByText("0 of 8 issues")).toBeTruthy()
  const addBtn = screen.getByRole("button", { name: "Add issue" })
  for (let n = 1; n <= 6; n++) {
    fireEvent.change(issueInput, { target: { value: `#${n}` } })
    fireEvent.click(addBtn)
  }
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/conversations", {
    text: "",
    project: "shop",
    issue: ["acme/shop#1", "acme/shop#2", "acme/shop#3", "acme/shop#4", "acme/shop#5", "acme/shop#6"],
  })

  cleanup()
  postSpy.mockClear()
  resetAppStore(operatorUser)
  render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route path="/" element={<HomePage />} />
        <Route path="/c/:id" element={<div data-testid="conv-route">Conversation</div>} />
      </Routes>
    </MemoryRouter>,
  )

  fireEvent.click(await screen.findByRole("combobox", { name: "Project" }))
  fireEvent.change(await screen.findByLabelText("Paste GitHub repository"), { target: { value: "acme/other-repo" } })
  fireEvent.click(screen.getByRole("button", { name: "Use repo" }))

  const issueInput2 = await openIssueTray()
  fireEvent.change(issueInput2, { target: { value: "acme/shop#1" } })
  fireEvent.click(screen.getByRole("button", { name: "Add issue" }))
  expect(postSpy).not.toHaveBeenCalled()
  const alert = await screen.findByText(
    /Issue acme\/shop#1 belongs to a different repository than acme\/other-repo/,
  )
  expect(alert.getAttribute('role')).toBe('alert')
})

test("a signed-in operator with no team sees the composer while /api/home is still slow, built from the light project list, and the full home when it lands", async () => {
  const slow = deferred<Home>()
  vi.spyOn(api, "get").mockImplementation((path: string) => {
    if (path === "/api/home") return slow.promise as never
    if (path === "/api/projects") return Promise.resolve({ seen: ["bakery-blog", "shop"] } as never)
    if (path === "/api/agent") return Promise.resolve(sampleAgent as never)
    if (path === "/api/observer") return Promise.resolve(observerOff as never)
    if (path === "/api/approvals") return Promise.resolve({ pending: [], recent: [] } as never)
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  const { container } = render(<ShellWithRoutes user={operatorUser} />)
  await act(async () => {})
  expect(screen.queryByText("What would you like to build?")).toBeNull()

  await act(async () => {
    await vi.advanceTimersByTimeAsync(1100)
  })
  const nav = container.querySelector('[aria-label="Main"]') as HTMLElement
  expect(screen.getByRole("button", { name: "Create team" })).toBeTruthy()
  expect(within(nav).getByRole("link", { name: "All projects" }).getAttribute("href")).toBe("/projects")
  expect(useApp.getState().seen).toEqual(["bakery-blog", "shop"])
  expect(screen.getByText("What would you like to build?")).toBeTruthy()
  expect(screen.getByLabelText("What do you want?")).toBeTruthy()

  await act(async () => {
    slow.resolve(sampleHome)
  })
  expect(screen.getByLabelText("What do you want?")).toBeTruthy()
  expect(useApp.getState().home?.requests).toHaveLength(1)
})

test("without GitHub the New project dialog says so once, with the way to connect, and cannot submit", async () => {
  vi.useRealTimers()
  resetAppStore({ ...operatorUser, can: { send: { allowed: true }, startConversation: { allowed: true }, createProject: { allowed: false, reason: "Connect GitHub under Your connections to create the project." } } })
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/home") return emptyHome as never
    if (path === "/api/agent") return sampleAgent as never
    if (path === "/api/observer") return observerOff as never
    if (path === "/api/approvals") return { pending: [], recent: [] } as never
    if (path === "/api/projects") return { seen: [] } as never
    if (path.startsWith("/api/github/repos")) throw new ApiError(409, "Connect GitHub under Your connections first: runs use your own credentials.")
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  render(
    <MemoryRouter>
      <HomePage />
    </MemoryRouter>,
  )
  fireEvent.click(await screen.findByRole("combobox", { name: "Project" }))
  fireEvent.click(await screen.findByRole("button", { name: /Connect repo/ }))
  const dialog = await screen.findByRole("dialog")
  await within(dialog).findByLabelText("GitHub repository")
  await act(async () => {})
  const lines = within(dialog).getAllByRole("status")
  expect(lines).toHaveLength(1)
  expect(lines[0]!.textContent).toContain("GitHub is not connected")
  expect(within(lines[0]!).getByRole("link", { name: "Connect" }).getAttribute("href")).toBe("/connections")
  expect(within(dialog).queryByRole("button", { name: "Retry" })).toBeNull()
  expect((within(dialog).getByRole("button", { name: "Connect repository" }) as HTMLButtonElement).disabled).toBe(true)
})
