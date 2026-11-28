import { act, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes, useParams } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { AppShell } from "@/components/app-shell"
import { useApp } from "@/lib/store"
import { emptyHome, observerOff, operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser, type SignedIn } from "@/lib/test-utils"

const originalInnerWidth = window.innerWidth
const originalMatchMedia = window.matchMedia

function ProductRouteProbe() {
  const { product } = useParams()
  return <div data-testid="product-route">{product}</div>
}

function PrefsRouteProbe() {
  const { product } = useParams()
  return <div data-testid="prefs-route">{product}</div>
}

function mountShell(initialRoute: string, user: SignedIn = operatorUser, seen: string[] = ["bakery-blog", "shop"]) {
  useApp.setState({
    session: user,
    home: { ...emptyHome, products: seen, seen },
    homeAt: Date.now(),
    seen,
    seenSeq: 1,
  })
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/home") return { ...emptyHome, products: seen, seen } as never
    if (path === "/api/products") return { seen } as never
    if (path === "/api/observer") return observerOff as never
    if (path === "/api/mode") return { mode: "default", by: "", at: "", canChange: true, error: "", modes: [] } as never
    if (path === "/api/approvals") return { pending: [], recent: [] } as never
    if (path.startsWith("/api/github/repos")) return { authenticated: false, repos: [] } as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  return render(
    <MemoryRouter initialEntries={[initialRoute]}>
      <Routes>
        <Route element={<AppShell user={user} />}>
          <Route path="/" element={<div data-testid="home-route">Home</div>} />
          <Route path="/p/:product" element={<ProductRouteProbe />} />
          <Route path="/p/:product/preferences" element={<PrefsRouteProbe />} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )
}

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

test("renders navigable Products list in sidebar, navigates to /p/:product, and highlights nested routes", async () => {
  const view1 = mountShell("/")

  const nav = view1.container.querySelector('[aria-label="Main"]') as HTMLElement
  expect(nav).toBeTruthy()
  expect(within(nav).getByText("Products")).toBeTruthy()
  expect(within(nav).queryByText("Product preferences")).toBeNull()

  const bakeryLink = within(nav).getByRole("link", { name: "bakery-blog" })
  expect(bakeryLink.getAttribute("href")).toBe("/p/bakery-blog")
  expect(bakeryLink.getAttribute("aria-current")).toBeNull()

  fireEvent.click(bakeryLink)
  expect((await within(view1.container).findByTestId("product-route")).textContent).toBe("bakery-blog")
  expect(within(nav).getByRole("link", { name: "bakery-blog" }).getAttribute("aria-current")).toBe("page")

  view1.unmount()
  const view2 = mountShell("/p/shop/preferences")
  const nav2 = view2.container.querySelector('[aria-label="Main"]') as HTMLElement
  expect(nav2).toBeTruthy()
  expect((await within(view2.container).findByTestId("prefs-route")).textContent).toBe("shop")
  expect(within(nav2).getByRole("link", { name: "shop" }).getAttribute("aria-current")).toBe("page")
})

test("shows both unbound conversations under Products", () => {
  mountShell("/", operatorUser, [])
  const row = {
    product: "",
    now: "Discussing",
    state: "draft",
    tasksDone: 0,
    tasksTotal: 0,
    updated: 1,
  }
  act(() => useApp.setState({
    home: {
      ...emptyHome,
      requests: [
        { ...row, id: "draft-1", title: "Countdown", fullTitle: "Countdown" },
        { ...row, id: "draft-2", title: "Bakery site", fullTitle: "Bakery site" },
      ],
    },
  }))

  const drafts = screen.getByText("Draft conversations").parentElement
  if (!drafts) throw new Error("Missing draft conversations group")
  expect(within(drafts).getByRole("link", { name: "Countdown" }).getAttribute("href")).toBe("/c/draft-1")
  expect(within(drafts).getByRole("link", { name: "Bakery site" }).getAttribute("href")).toBe("/c/draft-2")
})

test("truncates long product names, exposes title and collapsed aria-label", async () => {
  const longName = "very-long-enterprise-commerce-product-name"
  const view = mountShell("/", operatorUser, [longName])

  const nav = view.container.querySelector('[aria-label="Main"]') as HTMLElement
  const link = await within(nav).findByRole("link", { name: longName })
  expect(link.getAttribute("title")).toBe(longName)
  const labelSpan = within(nav).getByText(longName)
  expect(labelSpan.className).toContain("truncate")

  fireEvent.click(within(nav).getByRole("button", { name: "Collapse sidebar" }))
  const collapsedLink = await within(nav).findByRole("link", { name: longName })
  expect(collapsedLink.getAttribute("aria-label")).toBe(longName)
})

test("omits empty Products section for non-operators and offers Connect product for operators", async () => {
  const memberView = mountShell("/", viewerUser, [])
  const memberNav = memberView.container.querySelector('[aria-label="Main"]') as HTMLElement
  expect(within(memberNav).queryByText("Products")).toBeNull()
  expect(within(memberNav).queryByRole("button", { name: "Connect product" })).toBeNull()
  memberView.unmount()

  const opView = mountShell("/", operatorUser, [])
  const opNav = opView.container.querySelector('[aria-label="Main"]') as HTMLElement
  expect(within(opNav).getByText("Products")).toBeTruthy()
  const connectBtn = within(opNav).getByRole("button", { name: "Connect product" })
  fireEvent.click(connectBtn)
  expect(await screen.findByRole("dialog")).toBeTruthy()
})

test("navigates to /p/:product and closes mobile sidebar drawer on selection", async () => {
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

  expect((await screen.findByTestId("product-route")).textContent).toBe("shop")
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

test("command palette navigates product entries to /p/:product", async () => {
  mountShell("/")

  act(() => {
    window.dispatchEvent(new KeyboardEvent("keydown", { key: "k", ctrlKey: true, bubbles: true }))
  })

  const shopOption = await screen.findByRole("option", { name: "shop" })
  fireEvent.click(shopOption)
  expect((await screen.findByTestId("product-route")).textContent).toBe("shop")
})

test("renders top-right notification bell and controls inbox and bug bash notifications", async () => {
  const homeWithNotifications = {
    ...emptyHome,
    products: ["shop"],
    seen: ["shop"],
    inbox: [{ request: "c-101", title: "Add checkout", what: "Needs your OK" }],
    testing: ["c-202"],
  }
  useApp.setState({
    session: operatorUser,
    home: homeWithNotifications,
    homeAt: Date.now(),
    seen: ["shop"],
    seenSeq: 1,
  })
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/home") return homeWithNotifications as never
    if (path === "/api/products") return { seen: ["shop"] } as never
    if (path === "/api/observer") return observerOff as never
    if (path === "/api/mode") return { mode: "default", by: "", at: "", canChange: true, error: "", modes: [] } as never
    if (path === "/api/approvals") return { pending: [], recent: [] } as never
    if (path.startsWith("/api/github/repos")) return { authenticated: false, repos: [] } as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route element={<AppShell user={operatorUser} />}>
          <Route path="/" element={<div data-testid="home-route">Home</div>} />
          <Route path="/c/:id/release" element={<div data-testid="release-route">Release</div>} />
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

test("omits top-right factory mode switch, puts Light/Dark/System box switch inside Account menu, and manages product conversation dropdowns", async () => {
  const richHome = {
    ...emptyHome,
    products: ["bakery-blog", "shop"],
    seen: ["bakery-blog", "shop"],
    requests: [
      { id: "c-1", title: "Add sourdough menu", fullTitle: "Add sourdough menu", product: "bakery-blog", now: "Building", state: "building", tasksDone: 1, tasksTotal: 2, updated: 200 },
      { id: "c-2", title: "Fix checkout tax", fullTitle: "Fix checkout tax", product: "shop", now: "Done", state: "done:released", tasksDone: 1, tasksTotal: 1, updated: 100 },
    ],
  }
  useApp.setState({
    session: operatorUser,
    home: richHome,
    homeAt: Date.now(),
    seen: ["bakery-blog", "shop"],
    seenSeq: 1,
  })
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/home") return richHome as never
    if (path === "/api/products") return { seen: ["bakery-blog", "shop"] } as never
    if (path === "/api/observer") return observerOff as never
    if (path === "/api/mode") return { mode: "default", by: "", at: "", canChange: true, error: "", modes: [] } as never
    if (path === "/api/approvals") return { pending: [], recent: [] } as never
    if (path.startsWith("/api/github/repos")) return { authenticated: false, repos: [] } as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  const view = render(
    <MemoryRouter initialEntries={["/c/c-1"]}>
      <Routes>
        <Route element={<AppShell user={operatorUser} />}>
          <Route path="/" element={<div data-testid="home-route">Home</div>} />
          <Route path="/c/:id" element={<div data-testid="conv-route">Conversation</div>} />
          <Route path="/p/:product" element={<ProductRouteProbe />} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )

  expect(screen.queryByRole("button", { name: /Factory mode:|Conversation permission:/ })).toBeNull()

  const nav = view.container.querySelector('[aria-label="Main"]') as HTMLElement
  expect(within(nav).queryByRole("group", { name: "Theme" })).toBeNull()

  const activeConvLink = await within(nav).findByRole("link", { name: "Add sourdough menu" })
  expect(activeConvLink.getAttribute("aria-current")).toBe("page")

  fireEvent.click(within(nav).getByRole("button", { name: "Expand shop conversations" }))
  expect(await within(nav).findByRole("link", { name: "Fix checkout tax" })).toBeTruthy()

  fireEvent.click(within(nav).getByRole("button", { name: "Collapse all product conversations" }))
  expect(within(nav).queryByRole("link", { name: "Add sourdough menu" })).toBeNull()
  expect(within(nav).queryByRole("link", { name: "Fix checkout tax" })).toBeNull()

  fireEvent.click(within(nav).getByRole("button", { name: "Account menu" }))
  const themeGroup = await screen.findByRole("group", { name: "Theme" })
  const darkBtn = within(themeGroup).getByRole("button", { name: "Dark" })
  fireEvent.click(darkBtn)
  expect(useApp.getState().themePref).toBe("dark")
  expect(screen.queryByRole("menuitem", { name: "Observer profile" })).toBeNull()
  expect(screen.queryByRole("menuitem", { name: "Connections" })).toBeNull()
  expect(screen.queryByRole("menuitem", { name: /Change password|Set password/ })).toBeNull()
})

test("renames Conversations to New Conversation, shows Observer nav, filters sidebar, opens dropdown on project click, and restores archived projects", async () => {
  const archivedHome = {
    ...emptyHome,
    products: ["bakery-blog", "shop"],
    seen: ["bakery-blog", "shop"],
    archivedProducts: [{ name: "legacy-site", repository: "acme/legacy-site", archivedAt: "2026-11-26T08:00:00Z", requests: 1 }],
    requests: [
      { id: "c-1", title: "Add sourdough menu", fullTitle: "Add sourdough menu", product: "bakery-blog", now: "Building", state: "building", tasksDone: 1, tasksTotal: 2, updated: 200 },
      { id: "c-2", title: "Fix checkout tax", fullTitle: "Fix checkout tax", product: "shop", now: "Done", state: "done:released", tasksDone: 1, tasksTotal: 1, updated: 100 },
    ],
  }
  useApp.setState({
    session: operatorUser,
    home: archivedHome,
    homeAt: Date.now(),
    seen: ["bakery-blog", "shop"],
    seenSeq: 1,
  })
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/home") return archivedHome as never
    if (path === "/api/products") return { seen: ["bakery-blog", "shop"] } as never
    if (path === "/api/observer") return observerOff as never
    if (path === "/api/mode") return { mode: "default", by: "", at: "", canChange: true, error: "", modes: [] } as never
    if (path === "/api/approvals") return { pending: [], recent: [] } as never
    if (path.startsWith("/api/github/repos")) return { authenticated: false, repos: [] } as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, archived: false, notice: "Restored." } as never)

  const view = render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route element={<AppShell user={operatorUser} />}>
          <Route path="/" element={<div data-testid="home-route">Home</div>} />
          <Route path="/observer" element={<div data-testid="observer-route">Observer</div>} />
          <Route path="/settings" element={<div data-testid="settings-route">Settings</div>} />
          <Route path="/p/:product" element={<ProductRouteProbe />} />
          <Route path="/c/:id" element={<div data-testid="conv-route">Conversation</div>} />
        </Route>
      </Routes>
    </MemoryRouter>,
  )

  const nav = view.container.querySelector('[aria-label="Main"]') as HTMLElement
  expect(within(nav).getByRole("link", { name: "New Conversation" })).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "Conversations" })).toBeNull()
  expect(within(nav).getByRole("link", { name: "Observer" }).getAttribute("href")).toBe("/observer")

  fireEvent.click(within(nav).getByRole("link", { name: "bakery-blog" }))
  expect((await screen.findByTestId("product-route")).textContent).toBe("bakery-blog")
  expect(await within(nav).findByRole("link", { name: "Add sourdough menu" })).toBeTruthy()

  const searchInput = within(nav).getByLabelText("Search sidebar")
  fireEvent.change(searchInput, { target: { value: "checkout" } })
  expect(within(nav).getByRole("link", { name: "Fix checkout tax" })).toBeTruthy()
  expect(within(nav).queryByRole("link", { name: "bakery-blog" })).toBeNull()
  fireEvent.change(searchInput, { target: { value: "" } })

  fireEvent.click(within(nav).getByRole("button", { name: /Archived \(1\)/ }))
  expect(within(nav).getByRole("link", { name: "legacy-site" })).toBeTruthy()
  await act(async () => {
    fireEvent.click(within(nav).getByRole("button", { name: "Restore legacy-site" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/legacy-site/archive", { archived: "0" })

  fireEvent.click(within(nav).getByRole("button", { name: "Account menu" }))
  const settingsItem = await screen.findByRole("menuitem", { name: "Settings" })
  fireEvent.click(settingsItem)
  expect(await screen.findByTestId("settings-route")).toBeTruthy()
})
