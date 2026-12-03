import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { FeedbackItem, FeedbackPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { jsonResponse, operatorUser, setupShellTestEnv, stubFetch, teardownShellTestEnv } from "@/lib/test-utils"
import { FeedbackPageView } from "@/pages/feedback"

const original = Object.getOwnPropertyDescriptor(navigator, "clipboard")

beforeEach(() => {
  setupShellTestEnv("2026-12-02T10:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  cleanup()
  if (original) Object.defineProperty(navigator, "clipboard", original)
  else delete (navigator as { clipboard?: unknown }).clipboard
  teardownShellTestEnv()
})

const item = (over: Partial<FeedbackItem>): FeedbackItem => ({
  id: 1,
  status: "new",
  email: "ada@example.com",
  name: "Ada",
  team: "acme",
  page: "/c/r-1/conversation",
  conversation: "r-1",
  project: "bakery-blog",
  version: "abc1234",
  browser: "Chrome 150 · Linux · 390×844",
  detail: "",
  clientTime: "",
  at: "2026-12-02T09:30:00Z",
  wentWrong: "The Send button did nothing",
  goal: "Answer a question",
  suggestion: "",
  pictures: [],
  ...over,
})

const page = (status: FeedbackPage["status"], items: FeedbackItem[]): FeedbackPage => ({ status, counts: { new: 2, seen: 1, done: 0 }, items, more: false })

const show = () =>
  render(
    <MemoryRouter>
      <FeedbackPageView />
    </MemoryRouter>,
  )

test("reports are listed with their person, words, page link and pictures, and the filter asks the server for that status", async () => {
  const get = vi.spyOn(api, "get").mockImplementation(((path: string) => {
    if (path === "/api/feedback?status=seen") return Promise.resolve(page("seen", [item({ id: 3, status: "seen", wentWrong: "Seen one" })]))
    return Promise.resolve(
      page("new", [
        item({ id: 2, wentWrong: "Newest problem", suggestion: "Show a spinner", pictures: [{ name: "shot.png", mimeType: "image/png", bytes: 2048, url: "/api/feedback/2/images/0" }] }),
        item({ id: 1, wentWrong: "Older problem", email: "grace@example.com", name: "" }),
      ]),
    )
  }) as typeof api.get)
  show()
  const list = await screen.findByRole("list", { name: "Reports, newest first" })
  const rows = within(list).getAllByRole("listitem")
  expect(rows[0]!.textContent).toContain("Newest problem")
  expect(rows[0]!.textContent).toContain("Show a spinner")
  expect(rows[0]!.textContent).toContain("Ada")
  expect(rows[0]!.textContent).toContain("acme")
  expect(within(rows[0]!).getByRole("link", { name: "/c/r-1/conversation" }).getAttribute("href")).toBe("/c/r-1/conversation")
  expect(within(rows[0]!).getByRole("img", { name: "shot.png" }).getAttribute("src")).toBe("/api/feedback/2/images/0")
  expect(rows[1]!.textContent).toContain("grace@example.com")
  expect(screen.getByRole("tab", { name: /New/ }).getAttribute("aria-selected")).toBe("true")

  fireEvent.click(screen.getByRole("tab", { name: /Seen/ }))
  await screen.findByText("Seen one")
  expect(get).toHaveBeenCalledWith("/api/feedback?status=seen", expect.anything())
})

test("an empty status says so in one line", async () => {
  vi.spyOn(api, "get").mockResolvedValue(page("new", []))
  show()
  expect(await screen.findByText("Nothing new.")).toBeTruthy()
})

test("page errors show a safe cause and a reference, without the request query", async () => {
  vi.stubGlobal("fetch", stubFetch(() => jsonResponse({
    error: "the factory could not finish this request",
    detail: "A stored file referenced by this page is missing.",
    ref: "sample-request-ref",
  }, 500)))
  show()
  expect(await screen.findByText("Factory server error")).toBeTruthy()
  const summary = screen.getByText("Technical details")
  fireEvent.click(summary)
  const details = summary.parentElement?.querySelector("pre")?.textContent
  expect(details).toContain("GET /api/feedback → 500")
  expect(details).toContain("Reference: sample-request-ref")
  expect(details).toContain("Cause: A stored file referenced by this page is missing.")
  expect(details).not.toContain("?status=")
})

test("Copy as issue puts the report on the clipboard as Markdown", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined)
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } })
  vi.spyOn(api, "get").mockResolvedValue(page("new", [item({ wentWrong: "The Send button did nothing" })]))
  show()
  fireEvent.click(await screen.findByRole("button", { name: "Copy as issue" }))
  await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1))
  const md = writeText.mock.calls[0]![0] as string
  expect(md.startsWith("# The Send button did nothing\n")).toBe(true)
  expect(md).toContain(`- Page: ${window.location.origin}/c/r-1/conversation`)
})

test("changing a status posts it and reloads the list", async () => {
  let current: FeedbackItem = item({})
  const get = vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(page("new", current.status === "new" ? [current] : []))) as typeof api.get)
  const post = vi.spyOn(api, "post").mockImplementation((async () => {
    current = { ...current, status: "done" }
    return { ok: true }
  }) as typeof api.post)
  show()
  const trigger = await screen.findByRole("combobox", { name: /Status of the report from Ada/ })
  await act(async () => {
    fireEvent.mouseDown(trigger)
    fireEvent.click(trigger)
  })
  const done = await screen.findByRole("option", { name: "Done" })
  await act(async () => {
    fireEvent.pointerDown(done, { pointerType: "mouse" })
    fireEvent.click(done)
  })
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/feedback/1/status", { status: "done" }))
  await waitFor(() => expect(get.mock.calls.length).toBeGreaterThan(1))
  await screen.findByText("Nothing new.")
})
