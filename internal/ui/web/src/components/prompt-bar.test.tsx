import { act, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { type Agent } from "@/components/agent-tile"
import { PromptBar } from "@/components/prompt-bar"
import type { ModePage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"

const sampleAgent: Agent = {
  harness: "agy",
  model: "gemini-4-neon",
  thinking: "xhigh",
  set: true,
  error: "",
  harnesses: ["agy", "omp", "claude"],
  models: {
    agy: ["gemini-4-neon", "gemini-4-hydrogen"],
    omp: ["anthropic/claude-sonnet-5-5"],
    claude: ["claude-sonnet-5-5", "claude-opus-5-5"],
  },
  thinkingLevels: {
    agy: ["low", "medium", "high", "xhigh"],
    omp: ["off", "minimal", "low", "medium", "high", "xhigh", "max"],
    claude: ["low", "medium", "high", "xhigh", "max"],
  },
}

const sampleMode: ModePage = {
  mode: "turbo",
  by: "lan@example.com",
  at: "2026-11-26T09:50:00Z",
  canChange: true,
  error: "",
  modes: [
    { id: "review", label: "Request Review", description: "Every command requires approval" },
    { id: "default", label: "Default", description: "Ask before sensitive operations" },
    { id: "auto", label: "Auto", description: "Automatically decide if commands run" },
    { id: "turbo", label: "Turbo", description: "Run all commands without restrictions (the data-loss stop stays)" },
  ],
}

beforeEach(() => {
  setupShellTestEnv("2026-11-26T10:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

test("renders two-tier composer with project, + menu, agent picker, mode switch, and send button", async () => {
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/mode") return sampleMode as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ id: "r-new-10" } as never)

  render(
    <MemoryRouter initialEntries={["/"]}>
      <Routes>
        <Route
          path="/"
          element={
            <PromptBar
              mode="new"
              products={["factory", "shop"]}
              productRepos={{ factory: "acme/factory", shop: "acme/shop" }}
              initialProject="factory"
              operator
              agent={sampleAgent}
            />
          }
        />
        <Route path="/c/:id" element={<div data-testid="conv-route">Started</div>} />
      </Routes>
    </MemoryRouter>,
  )

  const projectTrigger = screen.getByRole("combobox", { name: "Project" })
  expect(projectTrigger.textContent).toContain("factory")
  expect(screen.queryByRole("combobox", { name: "Branch" })).toBeNull()
  expect(screen.queryByRole("combobox", { name: "Worktree" })).toBeNull()
  expect(await screen.findByRole("button", { name: "Conversation permission: Turbo" })).toBeTruthy()
  expect(screen.queryByLabelText("GitHub issue (optional)")).toBeNull()

  const startBtn = screen.getByRole("button", { name: "Start" }) as HTMLButtonElement
  expect(startBtn.disabled).toBe(true)

  fireEvent.click(screen.getByRole("button", { name: /Agent:/ }))
  fireEvent.click(await screen.findByRole("button", { name: "Claude Code" }))
  fireEvent.click(await screen.findByRole("option", { name: "Claude Opus 5 5" }))
  fireEvent.click(screen.getByRole("button", { name: "High" }))

  fireEvent.click(screen.getByRole("button", { name: "Add attachment" }))
  expect(await screen.findByRole("menuitem", { name: /Add files/ })).toBeTruthy()
  expect(screen.getByRole("menuitem", { name: /Add images/ })).toBeTruthy()
  fireEvent.click(screen.getByRole("menuitem", { name: "Add GitHub issue" }))
  const issueInput = await screen.findByLabelText("GitHub issue (optional)")
  fireEvent.change(issueInput, { target: { value: "#42" } })
  fireEvent.click(screen.getByRole("button", { name: "Add issue" }))
  expect(screen.getByText("acme/factory#42")).toBeTruthy()

  const textFile = new File(["Notes for context creator"], "spec.md", { type: "text/markdown" })
  Object.defineProperty(textFile, "text", { value: async () => "Notes for context creator" })
  await act(async () => {
    fireEvent.change(screen.getByLabelText("Choose text files"), { target: { files: [textFile] } })
  })
  expect(await screen.findByRole("button", { name: "Remove spec.md" })).toBeTruthy()

  fireEvent.click(projectTrigger)
  fireEvent.click(await screen.findByRole("option", { name: /shop/ }))
  expect(screen.queryByRole("button", { name: "Remove acme/factory#42" })).toBeNull()

  const textarea = screen.getByLabelText("What do you want?")
  fireEvent.change(textarea, { target: { value: "Improve checkout speed" } })
  fireEvent.keyDown(textarea, { key: "Enter", ctrlKey: true })
  fireEvent.click(startBtn)
  await act(async () => {})

  expect(postSpy).toHaveBeenCalledTimes(1)
  expect(postSpy).toHaveBeenCalledWith("/api/conversations", {
    text: "Improve checkout speed\n\nNotes for context creator",
    product: "shop",
    harness: "claude",
    model: "claude-opus-5-5",
    thinking: "high",
  })
  expect(await screen.findByTestId("conv-route")).toBeTruthy()
})

test("renders read-only agent for non-operator and validates agent model spaces", async () => {
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/mode") return { ...sampleMode, canChange: false } as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  const view = render(
    <MemoryRouter>
      <PromptBar
        mode="new"
        products={["factory"]}
        productRepos={{ factory: "acme/factory" }}
        operator={false}
        agent={sampleAgent}
      />
    </MemoryRouter>,
  )

  expect(await screen.findByLabelText("Agent: Agy · Gemini 4 Neon · Extra high")).toBeTruthy()
  expect(screen.getByLabelText("Agent: Agy · Gemini 4 Neon · Extra high").tagName).toBe("SPAN")

  view.unmount()
  render(
    <MemoryRouter>
      <PromptBar
        mode="new"
        products={["factory"]}
        productRepos={{ factory: "acme/factory" }}
        operator
        agent={sampleAgent}
      />
    </MemoryRouter>,
  )
  fireEvent.click(await screen.findByRole("button", { name: /Agent:/ }))
  const modelInput = await screen.findByLabelText("Model")
  fireEvent.change(modelInput, { target: { value: "bad model" } })
  expect(screen.getByText("Enter a model name with no spaces.")).toBeTruthy()
  expect((screen.getByRole("button", { name: "Save default" }) as HTMLButtonElement).disabled).toBe(true)
})

test("renders locked project context in reply mode", async () => {
  vi.spyOn(api, "get").mockResolvedValue({ ...sampleMode, canChange: true } as never)
  const onSubmitReply = vi.fn().mockResolvedValue(true)

  render(
    <MemoryRouter>
      <PromptBar
        mode="reply"
        operator={false}
        agent={sampleAgent}
        lockedProduct="bakery-blog"
        note="Only you can decide what remains."
        replyActions={<button type="button">Decide for me</button>}
        onEditIssues={vi.fn()}
        issueCount={1}
        issueCap={5}
        onSubmitReply={onSubmitReply}
      />
    </MemoryRouter>,
  )

  expect(screen.queryByRole("combobox", { name: "Project" })).toBeNull()
  expect(screen.getByText("bakery-blog")).toBeTruthy()
  expect(within(screen.getByRole("note")).getByText("Only you can decide what remains.")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: "Add attachment" }))
  expect(await screen.findByRole("menuitem", { name: "Edit issues (1/5)" })).toBeTruthy()

  fireEvent.change(screen.getByLabelText("Your answer"), { target: { value: "Keep header sticky" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Send" }))
  })
  expect(onSubmitReply).toHaveBeenCalledWith({ text: "Keep header sticky", images: [] })
})

test("project button reads New project until a project is chosen", () => {
  vi.spyOn(api, "get").mockResolvedValue({ ...sampleMode } as never)
  render(
    <MemoryRouter>
      <PromptBar mode="new" products={["factory"]} productRepos={{ factory: "acme/factory" }} operator agent={sampleAgent} />
    </MemoryRouter>,
  )
  expect(screen.getByRole("combobox", { name: "Project" }).textContent).toContain("New project")
})

test("locked composer keeps the textarea editable but disables every button and explains why", async () => {
  vi.spyOn(api, "get").mockResolvedValue({ ...sampleMode, canChange: true } as never)
  const onSubmitReply = vi.fn().mockResolvedValue(true)

  render(
    <MemoryRouter>
      <PromptBar
        mode="reply"
        operator
        agent={sampleAgent}
        lockedProduct="bakery-blog"
        locked
        lockedReason="The factory is working on this."
        replyActions={<button type="button" disabled>Decide for me</button>}
        onSubmitReply={onSubmitReply}
      />
    </MemoryRouter>,
  )

  const textarea = screen.getByLabelText("Your answer") as HTMLTextAreaElement
  expect(textarea.disabled).toBe(false)
  fireEvent.change(textarea, { target: { value: "Next thought" } })
  expect(textarea.value).toBe("Next thought")

  expect((screen.getByRole("button", { name: "Add attachment" }) as HTMLButtonElement).disabled).toBe(true)
  expect((await screen.findByRole("button", { name: /Conversation permission/ }) as HTMLButtonElement).disabled).toBe(true)
  expect(screen.getByLabelText(/Agent:/).tagName).toBe("SPAN")
  const send = screen.getByRole("button", { name: "Send" }) as HTMLButtonElement
  expect(send.disabled).toBe(true)

  fireEvent.keyDown(textarea, { key: "Enter", ctrlKey: true })
  await act(async () => {})
  expect(onSubmitReply).not.toHaveBeenCalled()
})
