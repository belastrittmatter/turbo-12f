import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { TeamAskPage } from "@/api/types"
import { AskAccess } from "@/components/account/team/ask-access"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
  teardownShellTestEnv()
})

function renderAsk(onJoined = () => {}) {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
  return render(
    <MemoryRouter>
      <AskAccess slug="bakery" onJoined={onJoined} />
    </MemoryRouter>,
  )
}

const none: TeamAskPage = { slug: "bakery", name: "Bakery", description: "Bread and rolls", state: "none" }

test("someone who is not on the team asks to join and then sees the check code to read out to an admin", async () => {
  let page: TeamAskPage = none
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(page)) as typeof api.get)
  const post = vi.spyOn(api, "post").mockImplementation((async (path: string) => {
    page = path.endsWith("/cancel") ? none : { ...none, state: "asked", code: "K7QX3M" }
    return { code: "K7QX3M" }
  }) as typeof api.post)
  renderAsk()

  expect(await screen.findByRole("heading", { name: "Bakery" })).toBeTruthy()
  expect(screen.queryByLabelText(/Your check code/)).toBeNull()
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Ask for access" }))
  })
  expect(post).toHaveBeenCalledWith("/api/t/bakery/request")
  expect(await screen.findByLabelText("Your check code is K7QX3M")).toBeTruthy()
  expect(screen.getByText(/Tell a team admin this code/)).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Withdraw my request" }))
  })
  expect(post).toHaveBeenCalledWith("/api/t/bakery/request/cancel")
  expect(await screen.findByRole("button", { name: "Ask for access" })).toBeTruthy()
})

test("a team that does not exist says so and leads back to the workspace", async () => {
  vi.spyOn(api, "get").mockRejectedValue(new ApiError(404, "not found"))
  renderAsk()
  expect(await screen.findByRole("heading", { name: "No team here" })).toBeTruthy()
  expect(screen.getByRole("link", { name: /Back to your workspace/ }).getAttribute("href")).toBe("/")
})

test("while the request waits the page checks for an answer and opens the team once the person is on it", async () => {
  const onJoined = vi.fn()
  const get = vi.spyOn(api, "get")
  get.mockResolvedValueOnce({ ...none, state: "asked", code: "K7QX3M" })
  renderAsk(onJoined)
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] })
  expect(await screen.findByLabelText("Your check code is K7QX3M")).toBeTruthy()

  get.mockRejectedValue(new ApiError(409, "you are already on this team"))
  await act(async () => {
    vi.advanceTimersByTime(4100)
  })
  expect(onJoined).toHaveBeenCalled()
})
