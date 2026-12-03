import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes, useLocation } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { ScorecardPage } from "@/api/types"
import { USAGE_POPOVER_POLL_MS, UsagePopover } from "@/components/usage-popover"
import { clearCache } from "@/lib/cache"
import { useApp } from "@/lib/store"

const sampleScorecard = (days: number): ScorecardPage => ({
  days,
  detailed: false,
  database: {
    todayBytes: 120_000_000,
    monthBytes: 2_500_000_000,
    monthLimitBytes: 5_000_000_000,
    todayCalls: 420,
    source: "measured",
    level: "ok",
  },
  from: 1700000000,
  to: 1702592000,
  requests: 3,
  released: 2,
  merged: 3,
  questions: 1,
  criteriaMet: 5,
  criteriaTotal: 6,
  foundDefects: 3,
  escapedDefects: 1,
  catchRate: 0.75,
  advisorySlop: 0,
  tokens: 50000,
  usd: 0.25,
  seconds: 120,
  models: [{ harness: "agy", model: "gemini-2.5-pro", thinking: "high", runs: 5, tokens: 50000, usd: 0.25, seconds: 120 }],
  roles: [{ role: "engineer", runs: 5, passed: 4, failed: 1, blocked: 0, findings: 0, tokens: 50000, seconds: 120 }],
  projects: [{ project: "bakery-blog", requests: 3, released: 2, tokens: 50000, usd: 0.25, seconds: 120 }],
  teamRoles: [],
  contributors: [],
  escalated: [],
  outcomes: [],
  proposals: [],
  proposalErrors: [],
  byDay: [{ date: "2026-11-26", requests: 3, tokens: 50000, usd: 0.25 }],
})

function stubResizeObserver() {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
}

function LocationProbe() {
  const { pathname, search } = useLocation()
  return (
    <div data-testid="current-location">
      {pathname}
      {search}
    </div>
  )
}

function renderPopover(initialRoute = "/p/shop") {
  return render(
    <MemoryRouter initialEntries={[initialRoute]}>
      <UsagePopover />
      <Routes>
        <Route path="*" element={<LocationProbe />} />
      </Routes>
    </MemoryRouter>,
  )
}

afterEach(() => {
  cleanup()
  clearCache()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  useApp.setState({ session: null })
})

test("does not fetch /api/scorecard while closed, opens on click, switches ranges locally without changing route, and links to Full view", async () => {
  stubResizeObserver()
  const getSpy = vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    const days = Number(new URL(path, "http://local").searchParams.get("days")) || 30
    return sampleScorecard(days) as never
  })

  renderPopover("/p/shop")
  const trigger = screen.getByRole("button", { name: "Usage" })
  expect(getSpy).not.toHaveBeenCalled()
  expect(screen.queryByRole("heading", { name: "Database" })).toBeNull()

  fireEvent.click(trigger)
  expect(await screen.findByRole("heading", { name: "Last 30 days" }, { timeout: 5000 })).toBeTruthy()

  expect(getSpy).toHaveBeenCalledWith("/api/scorecard?days=30", expect.anything())
  expect(trigger.className).toContain("bg-primary/15")

  // All core monitoring sections are visible inside the popover
  expect(screen.getByRole("heading", { name: "Database" })).toBeTruthy()
  const meter = screen.getByRole("progressbar", { name: "Monthly database transfer" }) as HTMLProgressElement
  expect(meter.tagName).toBe("PROGRESS")
  expect(meter.value).toBe(2_500_000_000)
  expect(meter.max).toBe(5_000_000_000)
  expect(screen.getByText(/2\.5 GB/)).toBeTruthy()
  expect(screen.getByText(/\/ 5\.0 GB · 50%/)).toBeTruthy()
  expect(screen.getByText("120 MB")).toBeTruthy()
  expect(screen.getByText("420")).toBeTruthy()
  expect(screen.getByRole("heading", { name: "Daily" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Conversations" })).toBeTruthy()
  expect(screen.getByRole("heading", { name: "Models" })).toBeTruthy()
  expect(screen.getByRole("heading", { name: "Runs" })).toBeTruthy()

  // Popover allows scrolling only as a viewport-height fallback (never clips with overflow-hidden)
  const pop = document.querySelector("[data-slot=popover-content]") as HTMLElement
  expect(pop.className).not.toContain("overflow-hidden")
  expect(pop.className).toContain("max-h-[calc(100dvh-4.5rem)]")
  expect(pop.className).toContain("overflow-y-auto")

  // Switching range uses local state without mutating the project route
  const rangeGroup = screen.getByRole("group", { name: "Time window" })
  fireEvent.click(within(rangeGroup).getByRole("button", { name: "7d" }))
  await act(async () => {})
  expect(getSpy).toHaveBeenCalledWith("/api/scorecard?days=7", expect.anything())
  expect(screen.getByRole("heading", { name: "This week" })).toBeTruthy()
  expect(screen.getByTestId("current-location").textContent).toBe("/p/shop")

  // Full view link tracks selected days and closes popover on navigation
  const fullView = screen.getByRole("link", { name: "Full view" })
  expect(fullView.getAttribute("href")).toBe("/usage?days=7")
  fireEvent.click(fullView)
  await act(async () => {})
  expect(screen.getByTestId("current-location").textContent).toBe("/usage?days=7")
  expect(screen.queryByRole("heading", { name: "Database" })).toBeNull()
})

test("closes via Escape and via clicking the trigger again", async () => {
  stubResizeObserver()
  vi.spyOn(api, "get").mockResolvedValue(sampleScorecard(30) as never)

  renderPopover("/p/shop")
  const trigger = screen.getByRole("button", { name: "Usage" })

  fireEvent.click(trigger)
  expect(await screen.findByRole("heading", { name: "Database" })).toBeTruthy()

  fireEvent.keyDown(document, { key: "Escape" })
  await act(async () => {})
  expect(screen.queryByRole("heading", { name: "Database" })).toBeNull()

  fireEvent.click(trigger)
  expect(await screen.findByRole("heading", { name: "Database" })).toBeTruthy()

  fireEvent.click(trigger)
  await act(async () => {})
  expect(screen.queryByRole("heading", { name: "Database" })).toBeNull()
})

test("auto-refreshes while open and visible, pauses when hidden, and stops polling when closed", async () => {
  vi.useFakeTimers()
  stubResizeObserver()
  let visibility: DocumentVisibilityState = "visible"
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => visibility })

  const getSpy = vi.spyOn(api, "get").mockResolvedValue(sampleScorecard(30) as never)
  renderPopover("/p/shop")
  const trigger = screen.getByRole("button", { name: "Usage" })

  // Closed: no polling even if timers advance
  await act(async () => {
    await vi.advanceTimersByTimeAsync(USAGE_POPOVER_POLL_MS * 3)
  })
  expect(getSpy).not.toHaveBeenCalled()

  // Open: fetches immediately and polls on interval
  fireEvent.click(trigger)
  await act(async () => {
    await vi.advanceTimersByTimeAsync(0)
  })
  expect(getSpy).toHaveBeenCalledTimes(1)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(USAGE_POPOVER_POLL_MS)
  })
  expect(getSpy).toHaveBeenCalledTimes(2)

  // Hidden: pauses polling, refreshes on return to visible
  visibility = "hidden"
  document.dispatchEvent(new Event("visibilitychange"))
  await act(async () => {
    await vi.advanceTimersByTimeAsync(USAGE_POPOVER_POLL_MS * 3)
  })
  expect(getSpy).toHaveBeenCalledTimes(2)

  visibility = "visible"
  await act(async () => {
    document.dispatchEvent(new Event("visibilitychange"))
  })
  expect(getSpy).toHaveBeenCalledTimes(3)

  // Close: stops polling completely
  fireEvent.click(trigger)
  await act(async () => {})
  await act(async () => {
    await vi.advanceTimersByTimeAsync(USAGE_POPOVER_POLL_MS * 4)
  })
  expect(getSpy).toHaveBeenCalledTimes(3)
})

test("renders loading skeleton while pending and recovers cleanly from fetch errors", async () => {
  stubResizeObserver()
  let resolveFirst: ((v: ScorecardPage) => void) | null = null
  const getSpy = vi
    .spyOn(api, "get")
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveFirst = resolve as (v: ScorecardPage) => void
        }),
    )
    .mockRejectedValueOnce(new ApiError(500, "Scorecard temporarily unavailable"))
    .mockResolvedValueOnce(sampleScorecard(7) as never)

  renderPopover("/p/shop")
  fireEvent.click(screen.getByRole("button", { name: "Usage" }))
  expect(screen.getByLabelText("Loading")).toBeTruthy()
  await vi.waitFor(() => expect(getSpy).toHaveBeenCalledTimes(1))

  await act(async () => {
    resolveFirst?.(sampleScorecard(30))
  })
  expect(await screen.findByRole("heading", { name: "Last 30 days" })).toBeTruthy()

  // Switch to 7d -> fails -> shows clean error UI with Try again
  fireEvent.click(screen.getByRole("button", { name: "7d" }))
  await act(async () => {})
  const retry = await screen.findByRole("button", { name: "Try again" })
  expect(retry).toBeTruthy()

  fireEvent.click(retry)
  await act(async () => {})
  expect(await screen.findByRole("heading", { name: "This week" })).toBeTruthy()
  expect(getSpy).toHaveBeenCalledTimes(3)
})

test("caps Models and Runs rows to top 3 each without overflow footer and renders crisp empty state when none ran", async () => {
  stubResizeObserver()
  const many: ScorecardPage = {
    ...sampleScorecard(30),
    models: [
      { harness: "agy", model: "gemini-1", thinking: "high", runs: 10, tokens: 50000, usd: 1.0, seconds: 60 },
      { harness: "agy", model: "gemini-2", thinking: "high", runs: 8, tokens: 40000, usd: 0.8, seconds: 50 },
      { harness: "agy", model: "gemini-3", thinking: "high", runs: 6, tokens: 30000, usd: 0.6, seconds: 40 },
      { harness: "agy", model: "gemini-4", thinking: "high", runs: 4, tokens: 20000, usd: 0.4, seconds: 30 },
      { harness: "agy", model: "gemini-5", thinking: "high", runs: 2, tokens: 10000, usd: 0.2, seconds: 20 },
    ],
    roles: [
      { role: "engineer", runs: 10, passed: 9, failed: 1, blocked: 0, findings: 0, tokens: 50000, seconds: 60 },
      { role: "analyzer", runs: 8, passed: 8, failed: 0, blocked: 0, findings: 0, tokens: 30000, seconds: 40 },
      { role: "qc", runs: 6, passed: 6, failed: 0, blocked: 0, findings: 0, tokens: 20000, seconds: 30 },
      { role: "deslop", runs: 4, passed: 4, failed: 0, blocked: 0, findings: 0, tokens: 10000, seconds: 20 },
      { role: "red-team", runs: 2, passed: 2, failed: 0, blocked: 0, findings: 0, tokens: 5000, seconds: 10 },
    ],
  }
  const empty: ScorecardPage = { ...sampleScorecard(7), models: [], roles: [] }
  vi.spyOn(api, "get").mockImplementation(async (path: string) => (path.includes("days=7") ? empty : many) as never)

  renderPopover("/p/shop")
  fireEvent.click(screen.getByRole("button", { name: "Usage" }))
  expect(await screen.findByRole("heading", { name: "Models" })).toBeTruthy()

  // Only top 3 models and top 3 roles rendered, with no extra "+N more in Full view" footer line
  expect(screen.getByText(/Gemini 1/i)).toBeTruthy()
  expect(screen.getByText(/Gemini 3/i)).toBeTruthy()
  expect(screen.queryByText(/Gemini 4/i)).toBeNull()
  expect(screen.queryByText(/more in Full view/i)).toBeNull()
  const lists = document.querySelectorAll("[data-slot=popover-content] ul")
  expect(lists).toHaveLength(2)
  expect(lists[0]?.querySelectorAll("li")).toHaveLength(3)
  expect(lists[1]?.querySelectorAll("li")).toHaveLength(3)

  // Switch to 7d (empty models & roles)
  fireEvent.click(screen.getByRole("button", { name: "7d" }))
  expect(await screen.findByText("No models or runs in this window")).toBeTruthy()
})

test("omits limit percentage and progress bar when database monthLimitBytes is 0", async () => {
  stubResizeObserver()
  const zeroLimit: ScorecardPage = {
    ...sampleScorecard(30),
    database: {
      todayBytes: 120_000_000,
      monthBytes: 2_500_000_000,
      monthLimitBytes: 0,
      todayCalls: 420,
      source: "measured",
      level: "ok",
    },
  }
  vi.spyOn(api, "get").mockResolvedValue(zeroLimit as never)

  renderPopover("/p/shop")
  fireEvent.click(screen.getByRole("button", { name: "Usage" }))
  expect(await screen.findByRole("heading", { name: "Database" })).toBeTruthy()
  expect(screen.getByText("2.5 GB")).toBeTruthy()
  expect(screen.queryByText(/NaN|∞/)).toBeNull()
  expect(screen.queryByRole("progressbar")).toBeNull()
})

test("renders kerb-danger refresh error banner with concise wording and Technical details toggle on network failure", async () => {
  vi.useFakeTimers()
  stubResizeObserver()
  vi.spyOn(api, "get")
    .mockResolvedValueOnce(sampleScorecard(30) as never)
    .mockRejectedValueOnce(new ApiError(0, "The factory could not be reached. Check the connection and try again."))

  renderPopover("/p/shop")
  fireEvent.click(screen.getByRole("button", { name: "Usage" }))
  await act(async () => {
    await vi.advanceTimersByTimeAsync(0)
  })
  expect(screen.getByRole("heading", { name: "Database" })).toBeTruthy()

  // Trigger a refresh failure while data is already displayed
  await act(async () => {
    await vi.advanceTimersByTimeAsync(USAGE_POPOVER_POLL_MS)
  })

  const alert = screen.getByRole("alert")
  expect(alert.querySelector(".kerb-danger")).toBeTruthy()
  expect(within(alert).getByText("The factory could not be reached")).toBeTruthy()
  expect(within(alert).getByText("Check the connection and try again.")).toBeTruthy()
  expect(within(alert).getByRole("button", { name: "Try again" })).toBeTruthy()
  const detailsBtn = within(alert).getByRole("button", { name: "Technical details" })
  expect(detailsBtn.getAttribute("aria-expanded")).toBe("false")
  expect(within(alert).queryByRole("button", { name: "Copy details" })).toBeNull()
  fireEvent.click(detailsBtn)
  expect(detailsBtn.getAttribute("aria-expanded")).toBe("true")
  const writeText = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } })
  fireEvent.click(within(alert).getByRole("button", { name: "Copy details" }))
  expect(writeText).toHaveBeenCalledTimes(1)
})
