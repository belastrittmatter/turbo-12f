import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import { FailedBanner } from "@/components/banners"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

test("FailedBanner hides Ask why when no conversationId is provided", () => {
  render(
    <MemoryRouter>
      <FailedBanner failed="Something broke" />
    </MemoryRouter>,
  )
  expect(screen.queryByRole("button", { name: "Ask why" })).toBeNull()
})

test("FailedBanner Ask why shows Cloud connection guidance on 409 without crashing the banner", async () => {
  vi.spyOn(api, "post").mockRejectedValue(
    new ApiError(409, "In the cloud, Ask why runs on your own Anthropic or Gemini API key. Add one under Your connections (agy or omp)."),
  )
  render(
    <MemoryRouter>
      <FailedBanner conversationId="r1" failed="confirm failed: exit status 1" phase="confirm" />
    </MemoryRouter>,
  )

  fireEvent.click(screen.getByRole("button", { name: "Ask why" }))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Why did this fail?" }))
  })
  expect(await screen.findByText(/Add one under Your connections/)).toBeTruthy()
  expect(screen.getByRole("link", { name: "Connect an AI" })).toBeTruthy()
  expect(screen.getByText("Technical details")).toBeTruthy()
})

test("FailedBanner resets Ask why disclosure and clears prior turns when the failure changes", async () => {
  vi.spyOn(api, "post").mockResolvedValue({ answer: "First failure explanation." } as never)
  const { rerender } = render(
    <MemoryRouter>
      <FailedBanner conversationId="r1" failed="first error" phase="ask" />
    </MemoryRouter>,
  )

  const trigger = screen.getByRole("button", { name: "Ask why" })
  fireEvent.click(trigger)
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Why did this fail?" }))
  })
  expect(await screen.findByText("First failure explanation.")).toBeTruthy()

  rerender(
    <MemoryRouter>
      <FailedBanner conversationId="r1" failed="second error" phase="build" />
    </MemoryRouter>,
  )
  expect(screen.getByRole("button", { name: "Ask why" }).getAttribute("aria-expanded")).toBe("false")
  expect(screen.queryByText("First failure explanation.")).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Ask why" }))
  expect(screen.queryByText("First failure explanation.")).toBeNull()
  expect(screen.getByRole("button", { name: "Why did this fail?" })).toBeTruthy()
})
