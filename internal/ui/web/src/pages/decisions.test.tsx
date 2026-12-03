import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter, Route, Routes, useLocation } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { DecisionsPage } from "@/api/types"
import { invalidateCache } from "@/lib/cache"
import { DecisionsTab } from "@/pages/decisions"

afterEach(() => {
  cleanup()
  invalidateCache()
  vi.restoreAllMocks()
})

const basePage: DecisionsPage = {
  id: "r1",
  project: "shop",
  access: { editor: true, acceptor: true, run: true, signOff: true, manage: true },
  detailed: false,
  title: "Add checkout",
  fullTitle: "Add checkout",
  now: "Building",
  state: "running",
  busy: false,
  failed: "",
  confirmed: "alice@example.com",
  decisions: [
    {
      id: "d-db",
      question: "Which database should store orders?",
      options: ["SQLite", "PostgreSQL"],
      choice: "SQLite",
      reason: "Simple default",
      by: "factory:context-creator",
      decidedForYou: true,
      changeable: true,
    },
  ],
}

function LocationProbe() {
  const loc = useLocation()
  return <div data-testid="location">{loc.pathname}</div>
}

function renderDecisions(page: DecisionsPage) {
  vi.spyOn(api, "get").mockResolvedValue(page as never)
  render(
    <MemoryRouter initialEntries={["/c/r1/decisions"]}>
      <LocationProbe />
      <Routes>
        <Route path="/c/:id/decisions" element={<DecisionsTab />} />
        <Route path="/c/:id" element={<div data-testid="conversation-view">Conversation</div>} />
      </Routes>
    </MemoryRouter>,
  )
}

test("submitting a decision change on a confirmed conversation navigates to the returned new_request without refetching the old page", async () => {
  const get = vi.spyOn(api, "get").mockResolvedValue(basePage as never)
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true, new_request: "r-followup-1" } as never)
  render(
    <MemoryRouter initialEntries={["/c/r1/decisions"]}>
      <LocationProbe />
      <Routes>
        <Route path="/c/:id/decisions" element={<DecisionsTab />} />
        <Route path="/c/:id" element={<div data-testid="conversation-view">Conversation</div>} />
      </Routes>
    </MemoryRouter>,
  )

  const changeBtn = await screen.findByRole("button", { name: "Change" })
  fireEvent.click(changeBtn)

  const input = await screen.findByLabelText("Change this to")
  fireEvent.change(input, { target: { value: "PostgreSQL" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Change it" }))
  })

  expect(post).toHaveBeenCalledWith("/api/c/r1/change", { decision: "d-db", to: "PostgreSQL" })
  await waitFor(() => {
    expect(screen.getByTestId("location").textContent).toBe("/c/r-followup-1")
  })
  expect(get).toHaveBeenCalledTimes(1)
})

test("disables the Change trigger with focusableWhenDisabled while the conversation is busy", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderDecisions({ ...basePage, busy: true })

  const changeBtn = await screen.findByRole("button", { name: "Change" })
  expect(changeBtn.getAttribute("aria-disabled")).toBe("true")
  fireEvent.click(changeBtn)
  expect(screen.queryByLabelText("Change this to")).toBeNull()
  expect(post).not.toHaveBeenCalled()
})

test("submitting a decision change on an unconfirmed draft stays on the current conversation when no new_request is returned", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  renderDecisions({ ...basePage, confirmed: "" })

  fireEvent.click(await screen.findByRole("button", { name: "Change" }))
  fireEvent.change(await screen.findByLabelText("Change this to"), { target: { value: "PostgreSQL" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Change it" }))
  })

  expect(post).toHaveBeenCalledWith("/api/c/r1/change", { decision: "d-db", to: "PostgreSQL" })
  expect(screen.getByTestId("location").textContent).toBe("/c/r1/decisions")
})
