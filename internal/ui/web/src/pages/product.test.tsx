import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { ProductAccessPage, ProductPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser } from "@/lib/test-utils"
import { ProductPageView } from "@/pages/product"

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

const healthyProductPage: ProductPage = {
  product: "bakery-blog",
  level: "operator",
  canStart: true,
  canManageAccess: true,
  memberCount: 2,
  repository: {
    slug: "acme/bakery-blog",
    url: "https://github.com/acme/bakery-blog",
    defaultBranch: "main",
    stagingBranch: "staging",
    productType: "web-blog",
    stack: "React + Vite",
    healthy: true,
  },
  active: {
    conversations: 1,
    building: 1,
    needsYou: 1,
    approvals: 1,
  },
  inbox: [
    { request: "r-20261125-100000-aa01", title: "Menu filter", what: "Confirm release notes" },
  ],
  approvals: [
    {
      id: "apr-1",
      request: "r-20261125-100000-aa01",
      lane: "L1",
      role: "builder",
      harness: "omp",
      command: "npm run build",
      cwd: "/repo",
      asked_at: "2026-11-22T19:55:00Z",
      canDecide: true,
    },
  ],
  preview: {
    running: true,
    url: "http://127.0.0.1:8800",
    other: "",
    failed: "",
  },
  release: {
    state: "green",
    green: true,
    tree: "deadbeef1234",
    reasons: [],
    requests: [{ request: "r-20261125-100000-aa01", standing: "green" }],
    checks: [{ name: "unit", verdict: "pass" }],
  },
  observer: {
    on: true,
    watching: true,
    watchingProduct: true,
    conversations: [],
    status: "watching",
    current: null,
    recent: [],
  },
  requests: [
    {
      id: "r-20261125-100000-aa01",
      title: "Menu filter",
      now: "Building lane L1",
      state: "building",
      building: true,
      busy: true,
      needsYou: true,
      source: { ref: "acme/bakery-blog#12", url: "https://github.com/acme/bakery-blog/issues/12", title: "Filter", state: "open" },
      started: 1700000000,
      updated: 1700000500,
      lanes: 2,
      lanesDone: 1,
      criteriaMet: 1,
      criteriaTotal: 2,
      advisorySlop: 0,
      tokens: 1200,
      usd: 0.42,
      seconds: 40,
    },
    {
      id: "r-20261125-090000-aa00",
      title: "Initial setup",
      now: "Released",
      state: "done:released",
      building: false,
      busy: false,
      needsYou: false,
      started: 1699990000,
      updated: 1699995000,
      lanes: 1,
      lanesDone: 1,
      criteriaMet: 1,
      criteriaTotal: 1,
      advisorySlop: 0,
      tokens: 800,
      usd: 0.25,
      seconds: 25,
    },
  ],
  started: 1699990000,
  updated: 1700000500,
  elapsed: 600,
  waiting: 535,
  spend: { tokens: 2000, usd: 0.67, seconds: 65 },
  models: [{ harness: "omp", model: "claude-sonnet-5-5", thinking: "medium", runs: 2, tokens: 2000, usd: 0.67, seconds: 65 }],
  unreadable: 0,
  released: 1,
  tasksReady: 2,
  tasksTotal: 3,
  criteriaMet: 2,
  criteriaTotal: 3,
  found: 1,
  escaped: 0,
  catchRate: 1,
  questions: 1,
  advisorySlop: 0,
}

function renderProductPage(slug = "bakery-blog") {
  return render(
    <MemoryRouter initialEntries={[`/p/${slug}`]}>
      <Routes>
        <Route path="/p/:product" element={<ProductPageView />} />
        <Route path="/c/:id" element={<div data-testid="conv-route">Conversation</div>} />
      </Routes>
    </MemoryRouter>,
  )
}

test("renders repo metadata, monitoring cards, scoped approvals, and conversation filters", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(healthyProductPage)) as typeof api.get)
  renderProductPage()

  expect(await screen.findByText("acme/bakery-blog")).toBeTruthy()
  expect(screen.getByText("Repository ready")).toBeTruthy()
  expect(screen.getByText("React + Vite")).toBeTruthy()
  expect(screen.getByText("1 active")).toBeTruthy()
  expect(screen.getByText("Running locally")).toBeTruthy()
  expect(screen.getByText("Ready to release")).toBeTruthy()
  expect(screen.getByText("watching")).toBeTruthy()
  expect(screen.getByText("Confirm release notes")).toBeTruthy()
  expect(screen.getByText("npm run build")).toBeTruthy()
  expect(screen.getByRole("link", { name: "Menu filter" })).toBeTruthy()
  expect(screen.getByRole("link", { name: "Initial setup" })).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /^Done/ }))
  expect(screen.queryByRole("link", { name: "Menu filter" })).toBeNull()
  expect(screen.getByRole("link", { name: "Initial setup" })).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: /^All/ }))
  fireEvent.change(screen.getByLabelText("Search product conversations"), { target: { value: "Menu" } })
  expect(screen.getByRole("link", { name: "Menu filter" })).toBeTruthy()
  expect(screen.queryByRole("link", { name: "Initial setup" })).toBeNull()
})

test("renders zero-conversation empty state and starts an inline conversation on the product", async () => {
  const zeroPage: ProductPage = {
    ...healthyProductPage,
    active: { conversations: 0, building: 0, needsYou: 0, approvals: 0 },
    inbox: [],
    approvals: [],
    preview: { running: false, url: "", other: "", failed: "" },
    release: { state: "idle", green: false, reasons: [], requests: [], checks: [] },
    requests: [],
  }
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(zeroPage)) as typeof api.get)
  const postSpy = vi.spyOn(api, "post").mockImplementation((() => Promise.resolve({ id: "r-20261126-100000-new1" })) as typeof api.post)

  renderProductPage()

  expect(await screen.findByText("No conversations yet")).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Start first conversation" }))
  fireEvent.change(screen.getByLabelText("What do you want to change on bakery-blog?"), {
    target: { value: "Add sourdough pre-orders" },
  })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Start conversation" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/conversations", {
    product: "bakery-blog",
    text: "Add sourdough pre-orders",
  })
  expect(await screen.findByTestId("conv-route")).toBeTruthy()
})

test("shows repository unavailable alert while preserving historical conversations and hides composer for viewer", async () => {
  resetAppStore(viewerUser)
  const brokenPage: ProductPage = {
    ...healthyProductPage,
    level: "viewer",
    canStart: false,
    canManageAccess: false,
    memberCount: 2,
    repository: {
      slug: "acme/bakery-blog",
      defaultBranch: "main",
      stagingBranch: "staging",
      healthy: false,
      diagnostic: "Local repository directory is missing or could not be reached.",
    },
    release: {
      state: "unavailable",
      green: false,
      reasons: ["Local repository directory is missing or could not be reached."],
      requests: [],
      checks: [],
    },
  }
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(brokenPage)) as typeof api.get)

  renderProductPage()

  expect(await screen.findByText("Repository unavailable")).toBeTruthy()
  expect(screen.getByText("Repository issue")).toBeTruthy()
  expect(screen.getByRole("link", { name: "Menu filter" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Access" })).toBeTruthy()
  expect(screen.queryByRole("button", { name: "New conversation" })).toBeNull()
})

test("opens Share dialog from ProductPageView header", async () => {
  const accessPage: ProductAccessPage = {
    product: "bakery-blog",
    canManage: true,
    mail: false,
    operators: ["lan@example.com"],
    members: [
      { email: "alice@example.com", level: "editor" },
      { email: "bob@example.com", level: "viewer" },
    ],
  }
  vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/p/bakery-blog") return Promise.resolve(healthyProductPage)
    if (path === "/api/p/bakery-blog/access") return Promise.resolve(accessPage)
    return Promise.reject(new Error(`unexpected GET ${path}`))
  }) as typeof api.get)

  renderProductPage()

  fireEvent.click(await screen.findByRole("button", { name: "Share (2)" }))
  expect(await screen.findByText("alice@example.com")).toBeTruthy()
  expect(screen.getByText("bob@example.com")).toBeTruthy()
})

test("renders Not observing when Observer watches another project and shows conversation-scoped count when watching product conversations", async () => {
  const unscopedPage: ProductPage = {
    ...healthyProductPage,
    observer: {
      on: false,
      watching: false,
      watchingProduct: false,
      conversations: [],
      status: "off",
      current: null,
      recent: [],
    },
  }
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(unscopedPage)) as typeof api.get)
  renderProductPage()
  expect(await screen.findByText("Not observing")).toBeTruthy()
  cleanup()

  const convScopedPage: ProductPage = {
    ...healthyProductPage,
    observer: {
      on: true,
      watching: true,
      watchingProduct: false,
      conversations: ["r-20261125-100000-aa01"],
      status: "watching",
      current: null,
      recent: [],
    },
  }
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(convScopedPage)) as typeof api.get)
  renderProductPage()
  expect(await screen.findByText("Watching 1 conversation on this product.")).toBeTruthy()
  expect(screen.getByRole("img", { name: /catch rate: 100%/i })).toBeTruthy()
  expect(screen.getByRole("img", { name: /Working/i })).toBeTruthy()
})
