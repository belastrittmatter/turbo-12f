import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { NotificationMenu } from "@/components/notification-menu"
import { resetAppStore, useApp } from "@/lib/store"
import { emptyHome, operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  teardownShellTestEnv()
})

test("a team admin is told who asks to join with the check code, and the notice leads to the team's people", async () => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
  const home = {
    ...emptyHome,
    notifications: [
      { id: "team-request:bakery:kim@example.com:K7QX3M", kind: "access" as const, request: "", title: "kim@example.com asks to join Bakery", what: "Check code K7QX3M", read: false, team: "bakery", email: "kim@example.com", code: "K7QX3M" },
    ],
  }
  useApp.getState().setHome(home)
  vi.spyOn(api, "get").mockResolvedValue(home as never)
  render(
    <MemoryRouter>
      <NotificationMenu />
    </MemoryRouter>,
  )

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /Notifications/ }))
  })
  expect(await screen.findByText("kim@example.com asks to join Bakery")).toBeTruthy()
  expect(screen.getByText("Check code K7QX3M")).toBeTruthy()
  expect(screen.getByRole("link", { name: /kim@example.com asks to join Bakery/ }).getAttribute("href")).toBe("/t/bakery/people")
})

test.each(["Accept", "Decline"] as const)("the recipient can %s a pending invitation from the bell", async (choice) => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
  const home = {
    ...emptyHome,
    notifications: [{ id: "team-invite:abc", kind: "team-invite" as const, request: "", title: "Invitation to join Bakery", what: "Developer · from ada@example.com", read: false, team: "bakery", invite: "abc" }],
  }
  useApp.getState().setHome(home)
  vi.spyOn(api, "get").mockResolvedValue(home)
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true })
  render(<MemoryRouter><NotificationMenu /></MemoryRouter>)

  fireEvent.click(screen.getByRole("button", { name: /Notifications/ }))
  expect(await screen.findByText("Invitation to join Bakery")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Clear all notifications" })).toBeNull()
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: choice }))
  })
  expect(post).toHaveBeenCalledWith("/api/t/bakery/invites/respond", { action: choice.toLowerCase(), invite: "abc" })
  expect(await screen.findByText("Nothing is waiting for you.")).toBeTruthy()
})
