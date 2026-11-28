import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import type { Approval } from "@/api/types"
import { CommandApprovals } from "@/components/command-approvals"
import { useApp } from "@/lib/store"

const fetchMock = vi.fn<typeof fetch>()

beforeEach(() => {
  vi.stubGlobal("fetch", fetchMock)
  fetchMock.mockResolvedValue(new Response(JSON.stringify({ ok: true }), { status: 200 }))
  useApp.setState({ session: { signedIn: true, mail: true, email: "a@b.c", operator: false, hasPassword: false, csrf: "tok" } })
})

afterEach(() => {
  cleanup()
  fetchMock.mockReset()
  vi.unstubAllGlobals()
})

const approval: Approval = {
  id: "1700000000-abc123",
  request: "r1",
  lane: "L2",
  role: "builder",
  harness: "omp",
  command: "npm publish",
  cwd: "/work",
  asked_at: new Date().toISOString(),
  canDecide: true,
}

function mount(a: Approval = approval) {
  render(
    <MemoryRouter>
      <CommandApprovals items={[a]} />
    </MemoryRouter>,
  )
}

test("Approve posts allow for that command with the csrf token", async () => {
  mount()
  fireEvent.click(screen.getByRole("button", { name: "Approve" }))
  await act(async () => {})
  const [path, init] = fetchMock.mock.calls[0] ?? []
  expect(path).toBe("/api/approvals/1700000000-abc123")
  expect(init?.method).toBe("POST")
  const headers = init?.headers as Record<string, string>
  expect(headers["X-CSRF-Token"]).toBe("tok")
  expect(init?.body).toBe("decision=allow&reason=")
})

test("Deny posts deny with the reason the agent sees", async () => {
  mount()
  fireEvent.click(screen.getByRole("button", { name: "Deny" }))
  fireEvent.change(screen.getByLabelText("Reason the agent sees (optional)"), { target: { value: "Not on main" } })
  fireEvent.submit(screen.getByLabelText("Reason the agent sees (optional)").closest("form") as HTMLFormElement)
  await act(async () => {})
  const [path, init] = fetchMock.mock.calls[0] ?? []
  expect(path).toBe("/api/approvals/1700000000-abc123")
  expect(init?.body).toBe("decision=deny&reason=Not+on+main")
})

test("people who cannot decide see no Approve or Deny", () => {
  mount({ ...approval, canDecide: false })
  expect(screen.queryByRole("button", { name: "Approve" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Deny" })).toBeNull()
  expect(screen.getByText("npm publish")).toBeTruthy()
})
