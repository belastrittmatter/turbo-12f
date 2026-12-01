import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes, useLocation } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { ActivityPage, PersonProfile } from "@/api/types"
import { HeatLegend, HeatMap } from "@/components/person/heat-map"
import { PersonLink } from "@/components/person/person-link"
import { resetAppStore } from "@/lib/store"
import { operatorUser } from "@/lib/test-utils"
import { resetPeople } from "@/lib/people"
import { PersonPageView } from "@/pages/person"

beforeEach(() => {
  resetPeople()
  resetAppStore({ ...operatorUser, handle: "lan" })
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const activity = (over: Partial<ActivityPage> = {}): ActivityPage => ({
  handle: "ada",
  year: 0,
  start: "2025-12-07",
  end: "2026-11-30",
  total: 9,
  max: 7,
  days: [
    { date: "2026-03-10", count: 7, level: 4, kinds: { conversation: 3, answer: 4 } },
    { date: "2026-03-11", count: 2, level: 2, kinds: { plan: 2 } },
  ],
  kinds: { conversation: 3, answer: 4, plan: 2 },
  years: [2026, 2025],
  feed: [
    { date: "2026-03-11", at: "2026-03-11T09:00:00Z", kind: "plan", count: 1, project: "shop", ref: "c1", title: "Shop checkout" },
    { date: "2026-03-10", at: "2026-03-10T11:00:00Z", kind: "answer", count: 3, project: "shop", ref: "c1", title: "Shop checkout" },
    { date: "2026-02-02", at: "2026-02-02T11:00:00Z", kind: "ticket", count: 1, project: "shop", ref: "bi_1", title: "Gift wrap" },
  ],
  feedHasMore: false,
  ...over,
})

const profile = (over: Partial<PersonProfile> = {}): PersonProfile => ({
  handle: "ada",
  name: "Ada Lovelace",
  bio: "Ships shops.",
  joined: "2026-01-05",
  self: false,
  teams: [{ slug: "shop-crew", name: "Shop crew", role: "member" }],
  pinned: [{ name: "shop", repository: "acme/shop", team: "Shop crew" }],
  limits: { bio: 160, pinned: 6 },
  ...over,
})

function stubApi(p: PersonProfile, pages: Record<number, ActivityPage> = { 0: activity() }) {
  return vi.spyOn(api, "get").mockImplementation((path: string) => {
    if (path.startsWith("/api/people/nobody")) return Promise.reject(new ApiError(404, "not found"))
    if (path === "/api/people") return Promise.resolve({ people: [] })
    const year = path.match(/[?&]year=(\d+)/)?.[1]
    if (path.includes("/activity")) return Promise.resolve(pages[Number(year ?? 0)] ?? activity({ total: 0, days: [], kinds: {}, feed: [] }))
    return Promise.resolve(p)
  })
}

function Where() {
  return <span data-testid="where">{useLocation().pathname}</span>
}

const renderAt = (path: string) =>
  render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/u/:handle" element={<PersonPageView />} />
      </Routes>
      <Where />
    </MemoryRouter>,
  )

test("a profile shows who they are, their teams, pinned projects, the heat map and the feed by month", async () => {
  stubApi(profile())
  renderAt("/u/ada")
  expect(await screen.findByRole("heading", { level: 1, name: /Ada Lovelace/ })).toBeTruthy()
  expect(screen.getByText("@ada")).toBeTruthy()
  expect(screen.getByText("Ships shops.")).toBeTruthy()
  expect(within(screen.getByRole("region", { name: "Teams" })).getByRole("link", { name: /Shop crew/ }).getAttribute("href")).toBe("/t/shop-crew")
  expect(within(screen.getByRole("region", { name: "Pinned projects" })).getByRole("link", { name: /shop/ }).getAttribute("href")).toBe("/p/shop")
  expect(await screen.findByRole("heading", { name: "Activity" })).toBeTruthy()
  const counts = within(screen.getByRole("list", { name: "Counts" }))
  expect(counts.getAllByRole("listitem").map((c) => c.textContent)).toEqual(["Actions9", "Conversations3", "Answers4", "Plans2"])
  expect(screen.getByText("Less")).toBeTruthy()
  expect(screen.getByText("More")).toBeTruthy()

  const feed = screen.getByRole("region", { name: "Recent activity" })
  const months = within(feed).getAllByRole("heading", { level: 3 }).map((h) => h.textContent)
  expect(months).toEqual(["March 2026", "February 2026"])
  expect(within(feed).getByText(/Answered 3 times in/)).toBeTruthy()
  expect(within(feed).getAllByRole("link", { name: "Shop checkout" })[0]?.getAttribute("href")).toBe("/c/c1")
  // Not your page: no way to edit it.
  expect(screen.queryByRole("button", { name: "Edit profile" })).toBeNull()
})

test("the year switcher asks for that calendar year and marks it current", async () => {
  const get = stubApi(profile(), { 0: activity(), 2025: activity({ year: 2025, start: "2025-01-01", end: "2025-12-31", total: 1, days: [{ date: "2025-12-31", count: 1, level: 4, kinds: { answer: 1 } }], kinds: { answer: 1 }, feed: [] }) })
  renderAt("/u/ada")
  const nav = await screen.findByRole("navigation", { name: "Year" })
  expect(within(nav).getAllByRole("button").map((b) => b.textContent)).toEqual(["Last 52 weeks", "2026", "2025"])
  expect(within(nav).getByRole("button", { name: "Last 52 weeks" }).getAttribute("aria-current")).toBe("true")
  fireEvent.click(within(nav).getByRole("button", { name: "2025" }))
  await vi.waitFor(() => expect(within(screen.getByRole("list", { name: "Counts" })).getAllByRole("listitem").map((c) => c.textContent)).toEqual(["Actions1", "Answers1"]))
  expect(get).toHaveBeenCalledWith("/api/people/ada/activity?year=2025", expect.anything())
  expect(within(screen.getByRole("navigation", { name: "Year" })).getByRole("button", { name: "2025" }).getAttribute("aria-current")).toBe("true")
  expect(screen.queryByRole("region", { name: "Recent activity" })).toBeNull()
})

test("heat map cells are one tab stop, move with the arrow keys and say the count and date", () => {
  render(<HeatMap page={activity()} label="Activity of Ada" />)
  const grid = screen.getByRole("grid", { name: "Activity of Ada" })
  const cells = within(grid).getAllByRole("gridcell")
  expect(cells).toHaveLength(52 * 7 - 5) // the last week ends on Monday 30 Nov
  expect(cells.filter((c) => c.tabIndex === 0)).toHaveLength(1)
  const today = cells.find((c) => c.tabIndex === 0)
  expect(today?.getAttribute("data-date")).toBe("2026-11-30")

  const busy = within(grid).getByRole("gridcell", { name: /^7 actions on Tuesday, March 10, 2026: 3 conversations started, 4 answers$/ })
  act(() => busy.focus())
  expect(document.activeElement).toBe(busy)
  expect(busy.getAttribute("data-level")).toBe("4")
  // The tooltip appears with focus, says count and date, and goes with Escape.
  const tip = screen.getByRole("tooltip")
  expect(tip.textContent).toContain("7 actions")
  expect(tip.textContent).toContain("Mar 10, 2026")
  fireEvent.keyDown(busy, { key: "ArrowDown" })
  expect((document.activeElement as HTMLElement).getAttribute("data-date")).toBe("2026-03-11")
  expect((document.activeElement as HTMLElement).tabIndex).toBe(0)
  expect(busy.tabIndex).toBe(-1)
  fireEvent.keyDown(document.activeElement as HTMLElement, { key: "ArrowRight" })
  expect((document.activeElement as HTMLElement).getAttribute("data-date")).toBe("2026-03-18")
  fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Escape" })
  expect(screen.queryByRole("tooltip")).toBeNull()
})

test("choosing a day narrows the feed to it, and Show all brings the rest back", async () => {
  stubApi(profile())
  renderAt("/u/ada")
  const grid = await screen.findByRole("grid")
  fireEvent.click(within(grid).getByRole("gridcell", { name: /^2 actions on Wednesday, March 11, 2026/ }))
  const feed = screen.getByRole("region", { name: "Recent activity" })
  expect(within(feed).getByRole("heading", { level: 2 }).textContent).toBe("Recent activity")
  expect(feed.textContent).toContain("Mar 11, 2026")
  expect(within(feed).getAllByRole("listitem")).toHaveLength(1)
  fireEvent.click(within(feed).getByRole("button", { name: "Show all" }))
  expect(within(screen.getByRole("region", { name: "Recent activity" })).getAllByRole("listitem")).toHaveLength(3)
})

test("the legend has five shades between Less and More", () => {
  const { container } = render(<HeatLegend />)
  expect(container.querySelectorAll("span.size-3")).toHaveLength(5)
})

test("your own page can be edited: the bio and the pinned projects are posted", async () => {
  stubApi(profile({ self: true, handle: "lan", name: "Lan", bio: "", pinned: [], pinnable: ["shop", "vault"] }))
  const post = vi.spyOn(api, "post").mockResolvedValue({ notice: "Profile saved." })
  renderAt("/u/lan")
  await screen.findByRole("button", { name: "Edit profile" })
  expect(screen.queryByRole("region", { name: "Pinned projects" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Edit profile" }))
  fireEvent.change(await screen.findByLabelText("Bio"), { target: { value: "  Runs the pit wall " } })
  fireEvent.click(screen.getByRole("checkbox", { name: "vault" }))
  fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  await vi.waitFor(() => expect(post).toHaveBeenCalledWith("/api/account/public-profile", { bio: "Runs the pit wall", pinned: ["vault"] }))
})

test("the seventh pin is not offered", async () => {
  const names = ["a", "b", "c", "d", "e", "f", "g"]
  stubApi(profile({ self: true, handle: "lan", name: "Lan", pinned: names.slice(0, 6).map((name) => ({ name })), pinnable: names }))
  renderAt("/u/lan")
  fireEvent.click(await screen.findByRole("button", { name: "Edit profile" }))
  expect((await screen.findByRole("checkbox", { name: "g" })).hasAttribute("disabled")).toBe(true)
  expect(screen.getByRole("checkbox", { name: "a" }).hasAttribute("disabled")).toBe(false)
})

test("/u/me goes to your own handle", async () => {
  stubApi(profile({ self: true, handle: "lan", name: "Lan" }))
  renderAt("/u/me")
  await screen.findByRole("heading", { level: 1, name: /Lan/ })
  expect(screen.getByTestId("where").textContent).toBe("/u/lan")
})

test("an unknown handle says so and offers the way back", async () => {
  stubApi(profile())
  renderAt("/u/nobody")
  expect(await screen.findByText("No one has the handle @nobody")).toBeTruthy()
  expect(screen.getByRole("link", { name: "Back to conversations" })).toBeTruthy()
})

test("a person with no handle yet is asked to choose one, and their own activity is still read", async () => {
  const get = stubApi(profile({ self: true, handle: "", name: "lan", bio: "" }))
  resetAppStore({ ...operatorUser })
  renderAt("/u/me")
  expect(await screen.findByRole("link", { name: "Choose a handle" })).toBeTruthy()
  await vi.waitFor(() => expect(get).toHaveBeenCalledWith("/api/people/me/activity?year=0", expect.anything()))
})

test("a name links to a page only when the viewer may know the handle", async () => {
  vi.spyOn(api, "get").mockResolvedValue({ people: [{ email: "kim@example.com", handle: "kim" }] })
  render(
    <MemoryRouter>
      <PersonLink email="Kim@Example.com">Kim</PersonLink>
      <PersonLink email="stranger@example.com">Stranger</PersonLink>
    </MemoryRouter>,
  )
  expect((await screen.findByRole("link", { name: "Kim" })).getAttribute("href")).toBe("/u/kim")
  expect(screen.queryByRole("link", { name: "Stranger" })).toBeNull()
  expect(screen.getByText("Stranger")).toBeTruthy()
})
