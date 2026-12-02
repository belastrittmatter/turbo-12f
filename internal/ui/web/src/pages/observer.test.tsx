import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { ApiError, api } from "@/api/client"
import type { Approval, LearnedPage, ObserverPage, UserProfile } from "@/api/types"
import { observerOff, operatorUser } from "@/lib/test-utils"
import { resetAppStore } from "@/lib/store"
import { ObserverPageView } from "@/pages/observer"

Element.prototype.scrollIntoView = vi.fn()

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

type Extras = { profile?: UserProfile; learned?: LearnedPage }

const noLearned: LearnedPage = { confirmed: [], suggestions: [], answers: 0 }

function mount(observer: ObserverPage, pending: Approval[], { profile = {}, learned = noLearned }: Extras = {}) {
  const getSpy = vi.spyOn(api, "get").mockImplementation((async (path: string) => {
    if (path === "/api/observer") return observer
    if (path === "/api/approvals") return { pending, recent: [] }
    if (path === "/api/account/profile") {
      return { email: "lan@example.com", needsOnboarding: false, profileReady: Object.keys(profile).length > 0, profile, limits: { short: 120, long: 600, learned: 240 } }
    }
    if (path === "/api/account/learned") return learned
    throw new Error(`unexpected GET ${path}`)
  }) as typeof api.get)
  render(
    <MemoryRouter initialEntries={["/observer"]}>
      <Routes>
        <Route path="/observer" element={<ObserverPageView />} />
      </Routes>
    </MemoryRouter>,
  )
  return getSpy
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

test("your profile lists what the Observer is sent: only what was said, one row each", async () => {
  resetAppStore(operatorUser)
  mount(observerOff, [], { profile: { tradeoffPriority: "Simple over feature-rich", riskTolerance: "careful", nonNegotiables: "Losing data." } })

  const tile = (await screen.findByRole("heading", { name: "Your profile" })).closest("section")!
  expect(await within(tile).findByText("Simple over feature-rich")).toBeTruthy()
  expect(within(tile).getByText("Careful")).toBeTruthy()
  expect(within(tile).getByText("Losing data.")).toBeTruthy()
  expect(within(tile).getByText("What you never accept")).toBeTruthy()
  expect(within(tile).queryByText("What you always accept")).toBeNull()
  expect(within(tile).queryByText("Being asked")).toBeNull()
})

test("Edit opens the form on the saved answers; saving closes it on the new answer", async () => {
  resetAppStore(operatorUser)
  const profile: UserProfile = { riskTolerance: "careful" }
  mount(observerOff, [], { profile })
  const postSpy = vi.spyOn(api, "post").mockImplementation((async (_path: string, body: UserProfile) => {
    Object.assign(profile, body)
    return { ok: true }
  }) as typeof api.post)
  vi.spyOn(api, "session").mockResolvedValue({ ...operatorUser, needsOnboarding: false, profileReady: true })

  fireEvent.click(await screen.findByRole("button", { name: "Edit" }))
  expect((await screen.findByRole("radio", { name: /Careful/ })) as HTMLInputElement).toHaveProperty("checked", true)
  fireEvent.click(screen.getByRole("radio", { name: /Bold/ }))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  })

  expect(postSpy).toHaveBeenCalledWith("/api/account/profile", expect.objectContaining({ riskTolerance: "bold" }))
  await waitFor(() => expect(screen.queryByRole("button", { name: "Save profile" })).toBeNull())
  expect(await screen.findByText("Bold")).toBeTruthy()
  expect(screen.queryByText("Careful")).toBeNull()
})

test("Cancel leaves the profile as it was", async () => {
  resetAppStore(operatorUser)
  const postSpy = vi.spyOn(api, "post")
  mount(observerOff, [], { profile: { riskTolerance: "careful" } })

  fireEvent.click(await screen.findByRole("button", { name: "Edit" }))
  fireEvent.click(await screen.findByRole("radio", { name: /Bold/ }))
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }))

  expect(await screen.findByText("Careful")).toBeTruthy()
  expect(postSpy).not.toHaveBeenCalled()
})

test("with no profile it says what it does instead and offers to start", async () => {
  resetAppStore(operatorUser)
  mount(observerOff, [])

  expect(await screen.findByText(/It uses its own judgement/)).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Edit" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: "Tell it how you decide" }))
  expect(await screen.findByRole("radio", { name: /Careful/ })).toBeTruthy()
})

test("what the Observer learned waits for the person: confirm as written, edit before confirming, not me, forget", async () => {
  resetAppStore(operatorUser)
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  mount(observerOff, [], {
    learned: {
      confirmed: [{ id: "follows-recommendation", text: "You usually go with the recommended option (5 of 6 times).", at: "2026-11-30T10:00:00Z" }],
      suggestions: [
        { id: "ex-aaa", text: "When asked “Which palette?”, you chose “Warm”.", request: "r-1" },
        { id: "ex-bbb", text: "When asked “How many posts per page?”, you chose “10”.", request: "r-2" },
        { id: "ex-ccc", text: "When asked “Dark mode?”, you chose “No”." },
      ],
      answers: 9,
    },
  })

  const first = (await screen.findByText(/Which palette/)).closest("li")!
  expect(within(first).getByRole("link", { name: "r-1" }).getAttribute("href")).toContain("r-1")
  expect(postSpy).not.toHaveBeenCalled()
  await act(async () => {
    fireEvent.click(within(first).getByRole("button", { name: "Confirm" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/learned", { action: "confirm", id: "ex-aaa", text: "When asked “Which palette?”, you chose “Warm”." })

  const second = screen.getByText(/How many posts/).closest("li")!
  fireEvent.click(within(second).getByRole("button", { name: "Edit" }))
  fireEvent.change(screen.getByLabelText("What the Observer remembers"), { target: { value: "I like 12 posts per page." } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/learned", { action: "confirm", id: "ex-bbb", text: "I like 12 posts per page." })

  const third = screen.getByText(/Dark mode/).closest("li")!
  expect(within(third).queryByRole("link")).toBeNull()
  await act(async () => {
    fireEvent.click(within(third).getByRole("button", { name: "Not me" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/learned", { action: "dismiss", id: "ex-ccc", text: "" })

  const kept = screen.getByText(/5 of 6 times/).closest("li")!
  expect(within(kept).queryByRole("button", { name: "Confirm" })).toBeNull()
  await act(async () => {
    fireEvent.click(within(kept).getByRole("button", { name: "Forget" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/account/learned", { action: "dismiss", id: "follows-recommendation", text: "" })
})

test("with no answers yet it says what to do instead of showing an empty list", async () => {
  resetAppStore(operatorUser)
  mount(observerOff, [])
  expect(await screen.findByText(/It learns from the questions you answer/)).toBeTruthy()
})

test("a refused save keeps the form open with the server's message under the field, and a retry goes through", async () => {
  resetAppStore(operatorUser)
  mount(observerOff, [], { profile: { tradeoffPriority: "Fast over polished", riskTolerance: "bold" } })
  const postSpy = vi
    .spyOn(api, "post")
    .mockRejectedValueOnce(new ApiError(400, "askStyle: choose one.", { askStyle: "Choose one of: recommend, options, rarely." }))
    .mockResolvedValueOnce({ ok: true } as never)
  vi.spyOn(api, "session").mockResolvedValue({ ...operatorUser, needsOnboarding: false, profileReady: true })

  fireEvent.click(await screen.findByRole("button", { name: "Edit" }))
  expect(((await screen.findByLabelText("When there is a trade-off, what wins?")) as HTMLInputElement).value).toBe("Fast over polished")
  expect(screen.getByText("Your rules").closest("details")?.hasAttribute("open")).toBe(false)

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  })
  expect(await screen.findByText("Choose one of: recommend, options, rarely.")).toBeTruthy()

  fireEvent.click(screen.getByRole("radio", { name: /Only when it matters/ }))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save profile" }))
  })
  await waitFor(() => expect(postSpy).toHaveBeenLastCalledWith("/api/account/profile", expect.objectContaining({ tradeoffPriority: "Fast over polished", riskTolerance: "bold", askStyle: "rarely" })))
})
