import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { Approval, ObserverPage } from "@/api/types"
import { observerOff, operatorUser } from "@/lib/test-utils"
import { resetAppStore } from "@/lib/store"
import { ObserverPageView } from "@/pages/observer"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  resetAppStore()
})

const command: Approval = {
  id: "1700000000-abc123",
  request: "r1",
  lane: "L2",
  role: "engineer",
  harness: "omp",
  command: "npm publish",
  cwd: "/work",
  asked_at: new Date().toISOString(),
  canDecide: true,
}

function mount(observer: ObserverPage, pending: Approval[]) {
  vi.spyOn(api, "get").mockImplementation((async (path: string) => {
    if (path === "/api/observer") return observer
    if (path === "/api/approvals") return { pending, recent: [] }
    throw new Error(`unexpected GET ${path}`)
  }) as typeof api.get)
  render(
    <MemoryRouter initialEntries={["/observer"]}>
      <Routes>
        <Route path="/observer" element={<ObserverPageView />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("commands waiting for an OK come first, each with Approve and Deny beside it", async () => {
  resetAppStore(operatorUser)
  mount(observerOff, [command])

  const waiting = await screen.findByRole("heading", { name: /Waiting for your OK/ })
  const watching = screen.getByRole("heading", { name: "Watching" })
  expect(waiting.compareDocumentPosition(watching) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  expect(screen.getByText("npm publish")).toBeTruthy()
  expect(screen.getByRole("button", { name: "Approve" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Deny" })).toBeTruthy()
})

test("with nothing waiting the page opens on what Observer watches and its decisions", async () => {
  resetAppStore(operatorUser)
  mount(observerOff, [])

  expect(await screen.findByRole("heading", { name: "Watching" })).toBeTruthy()
  expect(screen.queryByRole("heading", { name: /Waiting for your OK/ })).toBeNull()
  expect(screen.getByText("No decisions yet")).toBeTruthy()
})

test("an Operator can open the scope editor and pick projects to watch", async () => {
  resetAppStore(operatorUser)
  mount({ ...observerOff, availableProjects: ["bakery-blog", "todo-app"] }, [])

  fireEvent.click(await screen.findByRole("button", { name: "Change what it watches" }))
  const project = await screen.findByRole("checkbox", { name: "bakery-blog" })
  await act(async () => {
    fireEvent.click(project)
  })
  expect(screen.getByRole("button", { name: "Start watching" })).toHaveProperty("disabled", false)
})

test("a decision that failed is history: a muted word, with the error left for hover and the project hidden when there is only one", async () => {
  resetAppStore(operatorUser)
  mount(
    {
      ...observerOff,
      log: [
        {
          at: new Date().toISOString(),
          request: "r1",
          project: "bakery-blog",
          kind: "build",
          item: "L1",
          options: null,
          chosen: "build",
          text: "",
          reason: "The plan is ready.",
          evidence: null,
          result: "failed",
          error: "project gate did not pass",
          by: "observer",
          for: "op@x.io",
          enabled_by: "op@x.io",
        },
      ],
    },
    [],
  )

  const failed = await screen.findByText("Failed")
  expect(failed.className).toContain("text-muted-foreground")
  expect(screen.queryByText(/project gate did not pass/)).toBeNull()
  expect(screen.queryByText("bakery-blog")).toBeNull()
})
