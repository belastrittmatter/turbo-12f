import { act, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes, useParams } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { AppShell } from "@/components/app-shell"
import type { Home } from "@/api/types"
import { useApp } from "@/lib/store"
import { emptyHome, observerOff, operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser, type SignedIn } from "@/lib/test-utils"

const originalInnerWidth = window.innerWidth
const originalMatchMedia = window.matchMedia

function ProjectRouteProbe() {
  const { project } = useParams()
  return <div data-testid="project-route">{project}</div>
}

function ConversationRouteProbe() {
  const { id } = useParams()
  return <div data-testid="conv-route">{id}</div>
}

const row = { project: "", now: "Discussing", state: "draft", tasksDone: 0, tasksTotal: 0, updated: 1 }

const richHome: Home = {
  ...emptyHome,
  projects: ["bakery-blog", "shop"],
  seen: ["bakery-blog", "shop"],
  requests: [
    { ...row, id: "c-1", title: "Add sourdough menu", fullTitle: "Add sourdough menu", project: "bakery-blog", now: "Building", state: "building", updated: 200 },
    { ...row, id: "c-2", title: "Fix checkout tax", fullTitle: "Fix checkout tax", project: "shop", now: "Being built", state: "building", updated: 100, running: true },
    { ...row, id: "c-3", title: "Gift cards", fullTitle: "Gift cards", project: "shop", now: "Done", state: "done:released", updated: 50, pinned: true },
  ],
  archivedRequests: [{ ...row, id: "c-4", title: "Old banner", fullTitle: "Old banner", project: "shop", updated: 10 }],
}

function stubApi(home: Home, seen: string[]) {
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/home") return home as never
    if (path === "/api/projects") return { seen } as never
    if (path === "/api/observer") return observerOff as never
    if (path === "/api/mode") return { mode: "default", by: "", at: "", canChange: true, error: "", modes: [] } as never
    if (path === "/api/approvals") return { pending: [], recent: [] } as never
    if (path.startsWith("/api/github/repos")) return { authenticated: false, repos: [] } as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
}

function mountShell(initialRoute: string, user: SignedIn = operatorUser, seen: string[] = ["bakery-blog", "shop"], home: Home = { ...emptyHome, projects: seen, seen }) {
  useApp.setState({ session: user, home, homeAt: Date.now(), seen, seenSeq: 1 })
  stubApi(home, seen)
  return render(
    <MemoryRouter initialEntries={[initialRoute]}>
      <Routes>
        <Route element={<AppShell user={user} />}>
          <Route path="/" element={<div data-testid="home-route">Home</div>} />
          <Route path="/observer" element={<div data-testid="observer-route">Observer</div>} />
          <Route path="/settings" element={<div data-testid="settings-route">Settings</div>} />
          <Route path="/p/:project/*" element={<ProjectRouteProbe />} />
          <Route path="/c/:id/*" element={<ConversationRouteProbe />} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )
}

const mainNav = (container: HTMLElement) => container.querySelector('[aria-label="Main"]') as HTMLElement

beforeEach(() => {
  document.cookie = "sidebar_state=true; path=/"
  setupShellTestEnv("2026-11-26T10:00:00Z")
  vi.useRealTimers()
})

afterEach(() => {
  document.cookie = "sidebar_state=true; path=/"
  Object.defineProperty(window, "innerWidth", { configurable: true, writable: true, value: originalInnerWidth })
  window.matchMedia = originalMatchMedia
  teardownShellTestEnv()
})

test("the sidebar lists the workspace links, then projects collapsed with their conversations one caret away", async () => {
  const view = mountShell("/", operatorUser, ["bakery-blog", "shop"], richHome)
  const nav = mainNav(view.container)

  expect(within(nav).getByRole("link", { name: "New conversation" }).getAttribute("href")).toBe("/")
  expect(within(nav).getByRole("link", { name: "Usage" }).getAttribute("href")).toBe("/usage")
  expect(within(nav).getByRole("link", { name: "Observer" }).getAttribute("href")).toBe("/observer")
  expect(within(nav).getByRole("link", { name: "Connections" }).getAttribute("href")).toBe("/connections")
  expect(within(nav).queryByRole("link", { name: "Teams" })).toBeNull()
  expect(within(nav).queryByLabelText("Search sidebar")).toBeNull()

  expect(within(nav).getByText("Projects")).toBeTruthy()
  expect(within(nav).getByRole("link", { name: "shop" }).getAttribute("href")).toBe("/p/shop")
  expect(within(nav).queryByRole("link", { name: "Fix checkout tax" })).toBeNull()
  fireEvent.click(within(nav).getByRole("button", { name: "Expand shop conversations" }))
  expect(within(nav).getByRole("link", { name: "Fix checkout tax" }).getAttribute("href")).toBe("/c/c-2")
  expect(within(nav).queryByRole("link", { name: "Add sourdough menu" })).toBeNull()
  fireEvent.click(within(nav).getByRole("button", { name: "Collapse shop conversations" }))
  expect(within(nav).queryByRole("link", { name: "Fix checkout tax" })).toBeNull()
})

test("top bar names the project, has no breadcrumb, and the account menu lives there", async () => {
  const home = mountShell("/", operatorUser, ["bakery-blog", "shop"], richHome)
  expect(screen.getByRole("button", { name: /All projects/ })).toBeTruthy()
  expect(screen.queryByRole("navigation", { name: /breadcrumb/i })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: /All projects/ }))
  fireEvent.click(await screen.findByRole("menuitem", { name: "shop" }))
  expect((await screen.findByTestId("project-route")).textContent).toBe("shop")
  expect(screen.getByRole("button", { name: /Project: shop/ })).toBeTruthy()
  home.unmount()

  const conv = mountShell("/c/c-1/overview", operatorUser, ["bakery-blog", "shop"], richHome)
  expect(screen.getByRole("button", { name: /Project: bakery-blog/ })).toBeTruthy()
  expect(within(mainNav(conv.container)).queryByRole("button", { name: "Account menu" })).toBeNull()
  expect(screen.getByRole("button", { name: "Account menu" })).toBeTruthy()
})

test("inside a project the sidebar opens its pages and conversations, with row actions in a menu", async () => {
  const view = mountShell("/p/shop", operatorUser, ["bakery-blog", "shop"], richHome)
  const nav = mainNav(view.container)

  const sections: [string, string][] = [
    ["Overview", "/p/shop"],
    ["Board", "/p/shop/board"],
    ["Deployment", "/p/shop/deployments"],
    ["CI", "/p/shop/ci"],
    ["Logs", "/p/shop/logs"],
    ["Analytics", "/p/shop/analytics"],
    ["Environment Variables", "/p/shop/env"],
    ["Storage", "/p/shop/storage"],
    ["Usage", "/p/shop/usage"],
    ["Settings", "/p/shop/settings"],
  ]
  for (const [name, href] of sections) {
    const links = within(nav).getAllByRole("link", { name })
    expect(links.some((a) => a.getAttribute("href") === href)).toBe(true)
  }
  expect(within(nav).getByRole("link", { name: "Overview" }).getAttribute("aria-current")).toBe("page")
  expect(within(nav).getByRole("link", { name: "Fix checkout tax" })).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "Add sourdough menu" })).toBeNull()
  const labels = within(nav).getAllByRole("link").map((a) => a.textContent)
  expect(labels.indexOf("Gift cards")).toBeLessThan(labels.indexOf("Fix checkout tax"))
  const here = within(nav).getAllByRole("link", { name: "New conversation" }).map((a) => a.getAttribute("href"))
  expect(here).toContain("/?project=shop")

  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  fireEvent.click(within(nav).getByRole("button", { name: "More actions for Fix checkout tax" }))
  expect(screen.queryByRole("menuitem", { name: "Archive" })).toBeNull()
  await act(async () => {
    fireEvent.click(await screen.findByRole("menuitem", { name: "Stop the factory" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/c-2/stop", {})

  fireEvent.click(within(nav).getByRole("button", { name: "More actions for Gift cards" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("menuitem", { name: "Archive" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/c-3/archive", { archived: "1" })

  fireEvent.click(within(nav).getByRole("button", { name: "More actions for Gift cards" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("menuitem", { name: "Unpin" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/c-3/pin", { pinned: "0" })

  fireEvent.click(within(nav).getByRole("button", { name: /Archived \(1\)/ }))
  await act(async () => {
    fireEvent.click(within(nav).getByRole("button", { name: "Restore Old banner" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/c/c-4/archive", { archived: "0" })
})

test("inside a conversation the sidebar keeps the workspace and project levels and opens the conversation's pages under it", async () => {
  const view = mountShell("/c/c-2", operatorUser, ["bakery-blog", "shop"], richHome)
  const nav = mainNav(view.container)

  expect(within(nav).getByRole("link", { name: "Usage" })).toBeTruthy()
  expect(within(nav).getByRole("link", { name: "shop" })).toBeTruthy()
  const pages = within(nav).getByRole("list", { name: "Conversation pages" })
  expect(within(pages).getByRole("link", { name: "Overview" }).getAttribute("href")).toBe("/c/c-2/overview")
  expect(within(pages).getByRole("link", { name: "Conversation" }).getAttribute("aria-current")).toBe("page")
  expect(within(pages).getByRole("link", { name: "Sign-off" }).getAttribute("href")).toBe("/c/c-2/signoff")
  expect(within(nav).getByRole("link", { name: "Gift cards" })).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "Deployment" })).toBeNull()
})

test("the Evidence and Settings pages open inline under the conversation and mark where you are", () => {
  const evidence = mountShell("/c/c-1/evidence/decisions", operatorUser, ["bakery-blog", "shop"], richHome)
  const evidenceNav = mainNav(evidence.container)
  const expected: [string, string][] = [
    ["Questions", "/c/c-1/evidence/questions"],
    ["Decisions", "/c/c-1/evidence/decisions"],
    ["Plan", "/c/c-1/evidence/plan"],
    ["What happened inside the factory", "/c/c-1/evidence/factory"],
    ["Logs", "/c/c-1/evidence/logs"],
  ]
  for (const [name, href] of expected) {
    expect(within(evidenceNav).getByRole("link", { name }).getAttribute("href")).toBe(href)
  }
  expect(within(evidenceNav).getByRole("link", { name: "Decisions" }).getAttribute("aria-current")).toBe("page")
  expect(within(evidenceNav).getByRole("link", { name: "Sign-off" })).toBeTruthy()
  expect(within(evidenceNav).queryByRole("link", { name: "General" })).toBeNull()
  evidence.unmount()

  const settings = mountShell("/c/c-1/settings/actions", operatorUser, ["bakery-blog", "shop"], richHome)
  const settingsNav = mainNav(settings.container)
  expect(within(settingsNav).getByRole("link", { name: "General" }).getAttribute("href")).toBe("/c/c-1/settings/general")
  expect(within(settingsNav).getByRole("link", { name: "Actions" }).getAttribute("aria-current")).toBe("page")
  expect(within(settingsNav).getByRole("link", { name: "Preferences" }).getAttribute("href")).toBe("/c/c-1/settings/preferences")
  expect(within(settingsNav).queryByRole("link", { name: "Questions" })).toBeNull()
})

test("moving from the workspace to a project to a conversation keeps one tree", async () => {
  const view = mountShell("/", operatorUser, ["bakery-blog", "shop"], richHome)
  const nav = mainNav(view.container)

  fireEvent.click(within(nav).getByRole("link", { name: "shop" }))
  expect((await screen.findByTestId("project-route")).textContent).toBe("shop")
  expect(await within(nav).findByRole("link", { name: "Deployment" })).toBeTruthy()

  fireEvent.click(within(nav).getByRole("link", { name: "Fix checkout tax" }))
  expect((await screen.findByTestId("conv-route")).textContent).toBe("c-2")
  expect(within(nav).getByRole("link", { name: "Usage" })).toBeTruthy()
  expect(await within(nav).findByRole("link", { name: "Sign-off" })).toBeTruthy()
  expect(within(nav).getByRole("link", { name: "Gift cards" })).toBeTruthy()
})

const needsHome: Home = {
  ...richHome,
  inbox: [{ request: "c-1", title: "Add sourdough menu", what: "Waiting for your OK", kind: "signoff", lane: "L1" }],
}

test("what waits on you shows beside the conversation, and as a count on a closed project", () => {
  const view = mountShell("/", operatorUser, ["bakery-blog", "shop"], needsHome)
  const nav = mainNav(view.container)
  const project = within(nav).getByRole("link", { name: /^bakery-blog/ })
  expect(project.textContent).toContain("1")
  expect(within(project).getByText("waiting on you")).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "shop" })?.textContent).not.toContain("waiting on you")

  fireEvent.click(within(nav).getByRole("button", { name: "Expand bakery-blog conversations" }))
  expect(within(nav).getByRole("link", { name: /Add sourdough menu/ }).textContent).toContain("Waiting for your OK")
  expect(within(project).queryByText("waiting on you")).toBeNull()
})

const draftHome: Home = {
  ...richHome,
  requests: [...richHome.requests, { ...row, id: "c-9", title: "Bakery orders planner", fullTitle: "Bakery orders planner", project: "", draftProject: "bakery-orders", now: "Asking", state: "draft", updated: 300 }],
}

test("a conversation with no project yet is listed under its temporary project, marked as a draft", async () => {
  const view = mountShell("/", operatorUser, ["bakery-blog", "shop"], draftHome)
  const nav = mainNav(view.container)

  const draft = within(nav).getByRole("link", { name: /bakery-orders/ })
  expect(draft.getAttribute("href")).toBe("/c/c-9")
  expect(within(draft).getByText("Draft")).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "Bakery orders planner" })).toBeNull()
  fireEvent.click(within(nav).getByRole("button", { name: "Expand bakery-orders conversations" }))
  expect(within(nav).getByRole("link", { name: "Bakery orders planner" }).getAttribute("href")).toBe("/c/c-9")
  expect(within(nav).getAllByText("Draft")).toHaveLength(1)
})

test("inside such a conversation the top bar names the draft; once the project exists the conversation moves under it", async () => {
  const view = mountShell("/c/c-9", operatorUser, ["bakery-blog", "shop"], draftHome)
  const nav = mainNav(view.container)

  const trigger = screen.getByRole("button", { name: /Draft project: bakery-orders/ })
  expect(trigger.textContent).toContain("bakery-orders")
  expect(trigger.textContent).toContain("Draft")
  expect(within(nav).getByRole("list", { name: "Conversation pages" })).toBeTruthy()

  const confirmed: Home = {
    ...draftHome,
    projects: ["bakery-blog", "shop", "bakery-orders"],
    seen: ["bakery-blog", "shop", "bakery-orders"],
    requests: draftHome.requests.map((r) => (r.id === "c-9" ? { ...r, project: "bakery-orders", draftProject: undefined } : r)),
  }
  act(() => {
    useApp.setState({ home: confirmed, homeAt: Date.now(), seen: confirmed.seen, seenSeq: 2 })
  })
  expect(screen.getByRole("button", { name: /^Project: bakery-orders/ })).toBeTruthy()
  expect(screen.queryByRole("button", { name: /Draft project/ })).toBeNull()
  expect(within(nav).queryByText("Draft")).toBeNull()
  expect(within(nav).getAllByRole("link", { name: "bakery-orders" })).toHaveLength(1)
  expect(within(nav).getByRole("link", { name: "Bakery orders planner" }).getAttribute("href")).toBe("/c/c-9")
})

test("truncates long project names, exposes title and collapsed aria-label", async () => {
  const longName = "very-long-enterprise-commerce-project-name"
  const view = mountShell("/", operatorUser, [longName])

  const nav = mainNav(view.container)
  const link = await within(nav).findByRole("link", { name: longName })
  expect(link.getAttribute("title")).toBe(longName)
  expect(within(nav).getByText(longName).className).toContain("truncate")

  fireEvent.click(within(nav).getByRole("button", { name: "Collapse sidebar" }))
  const collapsedLink = await within(nav).findByRole("link", { name: longName })
  expect(collapsedLink.getAttribute("aria-label")).toBe(longName)
})

test("omits the empty Projects section for non-operators and offers Connect project to operators", async () => {
  const memberView = mountShell("/", viewerUser, [])
  const memberNav = mainNav(memberView.container)
  expect(within(memberNav).queryByText("Projects")).toBeNull()
  expect(within(memberNav).queryByRole("button", { name: "Connect project" })).toBeNull()
  expect(within(memberNav).queryByRole("link", { name: "Usage" })).toBeNull()
  memberView.unmount()

  const opView = mountShell("/", operatorUser, [])
  const opNav = mainNav(opView.container)
  expect(within(opNav).getByText("Projects")).toBeTruthy()
  fireEvent.click(within(opNav).getByRole("button", { name: "Connect project" }))
  expect(await screen.findByRole("dialog")).toBeTruthy()
})

test("navigates to /p/:project and closes mobile sidebar drawer on selection", async () => {
  Object.defineProperty(window, "innerWidth", { configurable: true, writable: true, value: 375 })
  window.matchMedia = ((query: string) => ({
    matches: query.includes("1023px"),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  })) as unknown as typeof window.matchMedia

  mountShell("/")
  fireEvent.click(await screen.findByRole("button", { name: "Open menu" }))

  const drawerLink = await screen.findByRole("link", { name: "shop" })
  fireEvent.click(drawerLink)

  expect((await screen.findByTestId("project-route")).textContent).toBe("shop")
  expect(screen.queryByRole("dialog")).toBeNull()
})

test("at 939px width hides desktop sidebar and still renders Open menu trigger without lg:hidden, while desktop keeps sidebar visible", async () => {
  Object.defineProperty(window, "innerWidth", { configurable: true, writable: true, value: 939 })
  window.matchMedia = ((query: string) => ({
    matches: query.includes("1023px"),
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  })) as unknown as typeof window.matchMedia

  const mobileView = mountShell("/")
  const openBtn = await screen.findByRole("button", { name: "Open menu" })
  expect(openBtn.className).not.toContain("lg:hidden")
  expect(mobileView.container.querySelector('[data-slot="sidebar-container"]')).toBeNull()

  fireEvent.click(openBtn)
  expect(await screen.findByRole("link", { name: "shop" })).toBeTruthy()
  mobileView.unmount()

  Object.defineProperty(window, "innerWidth", { configurable: true, writable: true, value: 1280 })
  window.matchMedia = ((query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  })) as unknown as typeof window.matchMedia

  const desktopView = mountShell("/")
  const sidebarContainer = desktopView.container.querySelector('[data-slot="sidebar-container"]') as HTMLElement
  expect(sidebarContainer).toBeTruthy()
  expect(sidebarContainer.className).toContain("flex")
  expect(sidebarContainer.className).not.toContain("hidden")
  expect(screen.queryByRole("button", { name: "Open menu" })).toBeNull()
})

test("command palette searches projects and conversations", async () => {
  mountShell("/", operatorUser, ["bakery-blog", "shop"], richHome)

  act(() => {
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true }))
  })

  fireEvent.click(await screen.findByRole("option", { name: /Fix checkout tax/ }))
  expect((await screen.findByTestId("conv-route")).textContent).toBe("c-2")

  act(() => {
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true }))
  })
  fireEvent.click(await screen.findByRole("option", { name: "shop" }))
  expect((await screen.findByTestId("project-route")).textContent).toBe("shop")
})

test("renders top-right notification bell and controls inbox and bug bash notifications", async () => {
  const homeWithNotifications: Home = {
    ...emptyHome,
    projects: ["shop"],
    seen: ["shop"],
    inbox: [{ request: "c-101", title: "Add checkout", what: "Needs your OK", kind: "part", lane: "L1" }],
    testing: ["c-202"],
  }
  useApp.setState({
    session: operatorUser,
    home: homeWithNotifications,
    homeAt: Date.now(),
    seen: ["shop"],
    seenSeq: 1,
  })
  stubApi(homeWithNotifications, ["shop"])

  render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route element={<AppShell user={operatorUser} />}>
          <Route path="/" element={<div data-testid="home-route">Home</div>} />
          <Route path="/c/:id/signoff" element={<div data-testid="signoff-route">Sign-off</div>} />
          <Route path="/c/:id/bugbash" element={<div data-testid="bugbash-route">Bugbash</div>} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )

  const bell = await screen.findByRole("button", { name: /Notifications \(2 unread\)/ })
  fireEvent.click(bell)

  expect(await screen.findByText("Needs your OK")).toBeTruthy()
  expect(screen.getByText("Help test c-202")).toBeTruthy()

  fireEvent.click(screen.getByRole("tab", { name: "Bug bash (1)" }))
  expect(screen.queryByText("Needs your OK")).toBeNull()
  expect(screen.getByText("Help test c-202")).toBeTruthy()

  fireEvent.click(screen.getByRole("tab", { name: "Needs you (1)" }))
  expect(screen.getByText("Needs your OK")).toBeTruthy()

  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Mark Needs your OK as read" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/notifications/state", {
    action: "read",
    id: "inbox:c-101:Needs your OK",
  })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Mark Needs your OK as unread" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/notifications/state", {
    action: "unread",
    id: "inbox:c-101:Needs your OK",
  })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Remove Needs your OK notification" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/notifications/state", {
    action: "remove",
    id: "inbox:c-101:Needs your OK",
  })

  fireEvent.click(screen.getByRole("tab", { name: /^All/ }))
  fireEvent.click(screen.getByText("Help test c-202"))
  expect((await screen.findByTestId("bugbash-route")).textContent).toBe("Bugbash")
})

test("the account menu in the top bar holds the theme switch; no factory mode switch there", async () => {
  const view = mountShell("/", operatorUser, ["bakery-blog", "shop"], richHome)

  expect(screen.queryByRole("button", { name: /Factory mode:|Conversation permission:/ })).toBeNull()
  const nav = mainNav(view.container)
  expect(within(nav).queryByRole("group", { name: "Theme" })).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Account menu" }))
  const themeGroup = await screen.findByRole("group", { name: "Theme" })
  fireEvent.click(within(themeGroup).getByRole("button", { name: "Dark" }))
  expect(useApp.getState().themePref).toBe("dark")
  expect(screen.queryByRole("menuitem", { name: "Observer profile" })).toBeNull()
  expect(screen.queryByRole("menuitem", { name: "Connections" })).toBeNull()
})

test("restores an archived project from the home sidebar", async () => {
  const archivedHome: Home = {
    ...emptyHome,
    projects: ["shop"],
    seen: ["shop"],
    archivedProjects: [{ name: "legacy-site", repository: "acme/legacy-site", archivedAt: "2026-11-26T08:00:00Z", requests: 1 }],
  }
  const view = mountShell("/", operatorUser, ["shop"], archivedHome)
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, archived: false, notice: "Restored." } as never)
  const nav = mainNav(view.container)

  fireEvent.click(within(nav).getByRole("button", { name: /Archived \(1\)/ }))
  expect(within(nav).getByRole("link", { name: "legacy-site" })).toBeTruthy()
  await act(async () => {
    fireEvent.click(within(nav).getByRole("button", { name: "Restore legacy-site" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/legacy-site/archive", { archived: "0" })
})

const alpha = { slug: "alpha", name: "Alpha", role: "owner", canManage: true, memberCount: 1, projectCount: 1, projects: ["shop"] }
const beta = { slug: "beta", name: "Beta", role: "member", canManage: false, memberCount: 2, projectCount: 1, projects: ["bakery-blog"] }

test("the team switcher has no All Teams option and always has a team selected; unassigned projects stay listed under Not in a team", async () => {
  localStorage.removeItem("t12:active-team")
  const teamHome: Home = {
    ...emptyHome,
    projects: ["shop", "bakery-blog", "loose-one"],
    seen: ["shop", "bakery-blog", "loose-one"],
    teams: [alpha, beta],
    projectTeams: { shop: "alpha", "bakery-blog": "beta" },
  }
  const view = mountShell("/", operatorUser, ["shop", "bakery-blog", "loose-one"], teamHome)
  const nav = mainNav(view.container)

  expect(within(nav).getByRole("button", { name: "Switch team workspace" }).textContent).toContain("Alpha")
  expect(within(nav).getByRole("link", { name: "shop" })).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "bakery-blog" })).toBeNull()
  expect(within(nav).getByText("Not in a team")).toBeTruthy()
  expect(within(nav).getByRole("link", { name: "loose-one" })).toBeTruthy()

  fireEvent.click(within(nav).getByRole("button", { name: "Switch team workspace" }))
  expect(screen.queryByRole("menuitem", { name: /All Teams/ })).toBeNull()
  fireEvent.click(await screen.findByRole("menuitem", { name: /Beta/ }))
  expect(localStorage.getItem("t12:active-team")).toBe("beta")
  expect(within(nav).getByRole("link", { name: "bakery-blog" })).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "shop" })).toBeNull()
  expect(within(nav).getByRole("link", { name: "loose-one" })).toBeTruthy()
})

test("with no team the switcher offers Create team and the sidebar lists every project", () => {
  localStorage.removeItem("t12:active-team")
  const view = mountShell("/", operatorUser, ["shop", "loose-one"])
  const nav = mainNav(view.container)
  expect(within(nav).getByRole("button", { name: "Create team" })).toBeTruthy()
  expect(within(nav).queryByRole("button", { name: "Switch team workspace" })).toBeNull()
  expect(within(nav).getByRole("link", { name: "shop" })).toBeTruthy()
  expect(within(nav).getByRole("link", { name: "loose-one" })).toBeTruthy()
  expect(within(nav).queryByText("Not in a team")).toBeNull()
})
