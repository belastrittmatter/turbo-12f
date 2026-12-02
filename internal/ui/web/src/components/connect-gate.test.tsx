import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { BoardCard, ConversationPage } from "@/api/types"
import { KanbanCard } from "@/components/kanban/card"
import { Plan } from "@/components/overview/actions/plan-card"
import { PromptBar } from "@/components/prompt-bar"
import { resetAppStore } from "@/lib/store"
import { operatorUser, viewerUser, type SignedIn } from "@/lib/test-utils"

const noAI = "Connect agy or omp under Your connections to start a conversation."
const noGitHub = "Connect GitHub under Your connections to create the project."

const allowed = { allowed: true }
const user = (can: Omit<NonNullable<SignedIn["can"]>, "send">): SignedIn => ({ ...viewerUser, can: { send: allowed, ...can } })
const denied = (reason: string) => ({ allowed: false, reason })

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  resetAppStore()
})

function inRouter(ui: React.ReactNode) {
  return render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route path="/" element={ui} />
        <Route path="/connections" element={<div data-testid="connections-page">Your connections</div>} />
      </Routes>
    </MemoryRouter>,
  )
}

test("the composer stays, but sending is off with the reason and a way to connect an AI", () => {
  resetAppStore(user({ startConversation: denied(noAI), createProject: allowed }))
  const post = vi.spyOn(api, "post").mockResolvedValue({ id: "r-1" } as never)
  inRouter(<PromptBar mode="new" projects={[]} operator={false} />)

  fireEvent.change(screen.getByLabelText("What do you want?"), { target: { value: "A to-do app" } })
  const send = screen.getByRole("button", { name: "Start" }) as HTMLButtonElement
  expect(send.disabled).toBe(true)
  fireEvent.keyDown(screen.getByLabelText("What do you want?"), { key: "Enter", ctrlKey: true })
  expect(post).not.toHaveBeenCalled()
  expect(screen.getByRole("status").textContent).toContain("No AI connected")

  fireEvent.click(screen.getByText("Connect"))
  expect(screen.getByTestId("connections-page")).toBeTruthy()
})

test("with an AI connected the composer sends and shows no gate", () => {
  resetAppStore(user({ startConversation: allowed, createProject: denied(noGitHub) }))
  inRouter(<PromptBar mode="new" projects={[]} operator={false} />)
  fireEvent.change(screen.getByLabelText("What do you want?"), { target: { value: "A to-do app" } })
  expect((screen.getByRole("button", { name: "Start" }) as HTMLButtonElement).disabled).toBe(false)
  expect(screen.queryByRole("status")).toBeNull()
})

const plan = (over: Partial<ConversationPage>): ConversationPage =>
  ({ plain: "The plan.", plan: undefined, needsName: true, project: "", bound: false, access: { editor: true, acceptor: true, run: true }, ...over }) as unknown as ConversationPage

function renderPlan(d: ConversationPage) {
  inRouter(<Plan d={d} id="r-1" pending={false} confirming={false} run={vi.fn().mockResolvedValue(true)} name="todo-app" onNameChange={() => {}} />)
}

test("confirming a new project is off without GitHub, says why and offers to connect it", () => {
  resetAppStore(user({ startConversation: allowed, createProject: denied(noGitHub) }))
  renderPlan(plan({}))
  expect((screen.getByRole("button", { name: /Confirm & start build/ }) as HTMLButtonElement).disabled).toBe(true)
  expect(screen.getByRole("status").textContent).toContain(noGitHub)
  fireEvent.click(screen.getByText("Connect GitHub"))
  expect(screen.getByTestId("connections-page")).toBeTruthy()
})

test("confirming a change in an existing project does not ask for GitHub", () => {
  resetAppStore(user({ startConversation: allowed, createProject: denied(noGitHub) }))
  renderPlan(plan({ needsName: false, project: "bakery-blog", bound: true }))
  expect((screen.getByRole("button", { name: /Confirm & start build/ }) as HTMLButtonElement).disabled).toBe(false)
  expect(screen.queryByRole("status")).toBeNull()
})

test("without an AI even an existing project's plan cannot start, and the server's words are shown", () => {
  resetAppStore(user({ startConversation: denied(noAI), createProject: allowed }))
  renderPlan(plan({ needsName: false, project: "bakery-blog", bound: true }))
  expect((screen.getByRole("button", { name: /Confirm & start build/ }) as HTMLButtonElement).disabled).toBe(true)
  expect(screen.getByRole("status").textContent).toContain(noAI)
})

test("an Operator on the factory's credentials, or a session that says nothing, is not gated", () => {
  resetAppStore(operatorUser)
  renderPlan(plan({}))
  expect((screen.getByRole("button", { name: /Confirm & start build/ }) as HTMLButtonElement).disabled).toBe(false)
})

const card: BoardCard = { id: "c1", number: 1, title: "Add search", excerpt: "", column: "backlog", confidence: 0, assignee: "", labels: [], createdAt: 0, updatedAt: 0 }

test("a board card's Start is off without an AI and says why", async () => {
  resetAppStore(user({ startConversation: denied(noAI), createProject: allowed }))
  const onStart = vi.fn()
  render(
    <MemoryRouter>
      <KanbanCard card={card} assignees={[]} view="factory" mode="idle" draggable canEdit onOpen={vi.fn()} onStart={onStart} onAct={vi.fn()} onReady={vi.fn()} onPointerDown={vi.fn()} onKeyDown={vi.fn()} consumeClick={() => false} />
    </MemoryRouter>,
  )
  const start = screen.getByRole("button", { name: "Start work on Add search" })
  expect(start.getAttribute("aria-disabled")).toBe("true")
  fireEvent.click(start)
  expect(onStart).not.toHaveBeenCalled()
  fireEvent.focus(start)
  expect(await screen.findByText(noAI)).toBeTruthy()
})
