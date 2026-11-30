import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { ConnectionsPage, ConnectionView } from "@/api/types"
import { resetAppStore, useApp } from "@/lib/store"
import { emptyHome, viewerUser } from "@/lib/test-utils"
import { ConnectionsPageView } from "@/pages/setup"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  resetAppStore()
})

const idle = (kind: ConnectionView["kind"], name: string): ConnectionView => ({ kind, name, connected: false })

const none: ConnectionsPage = {
  githubSignIn: true,
  sealing: true,
  shared: false,
  connections: [idle("github", "GitHub"), idle("agy", "agy"), idle("omp", "omp"), idle("claude", "Claude")],
}

function renderPage(page: ConnectionsPage, url = "/connections") {
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/connections") return structuredClone(page) as never
    throw new Error("unexpected " + path)
  })
  return render(
    <MemoryRouter initialEntries={[url]}>
      <ConnectionsPageView />
    </MemoryRouter>,
  )
}

test("every signed-in person sees their own connections, not an Operator gate", async () => {
  resetAppStore(viewerUser)
  renderPage(none)
  expect(await screen.findByText("Connect your accounts to run conversations")).toBeTruthy()
  expect(screen.queryByText("Operator access required")).toBeNull()
  const list = screen.getByRole("list", { name: "Your connections" })
  expect(within(list).getAllByRole("heading", { level: 3 }).map((h) => h.textContent)).toEqual(["GitHub", "agy", "omp", "Claude"])
  expect(within(list).getAllByText("Not connected")).toHaveLength(4)
  const github = screen.getByText("Connect GitHub").closest("a")
  expect(github?.getAttribute("href")).toBe("/api/signin/github?intent=link&return=connections")
})

test("a pasted credential is sent once and never shown back", async () => {
  resetAppStore(viewerUser)
  renderPage(none)
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "Claude is connected to your account." } as never)
  fireEvent.click(await screen.findByRole("button", { name: "Connect Claude" }))
  const dialog = await screen.findByRole("dialog")
  const key = within(dialog).getByLabelText("Anthropic API key") as HTMLInputElement
  expect(key.type).toBe("password")
  fireEvent.change(key, { target: { value: "sk-ant-test-key-0123456789" } })
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/claude", { apiKey: "sk-ant-test-key-0123456789" }))
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  expect(document.body.textContent).not.toContain("sk-ant-test-key-0123456789")
})

test("a connected tool shows its status, can be replaced or disconnected, and the sealed credential is not displayed", async () => {
  resetAppStore(viewerUser)
  renderPage({
    ...none,
    connections: [{ kind: "github", name: "GitHub", connected: true, label: "lan-dev", updatedAt: "2026-11-30T08:00:00Z", expiresAt: "2026-11-30T16:00:00Z" }, { ...idle("agy", "agy"), connected: true, updatedAt: "2026-11-30T08:00:00Z" }, idle("omp", "omp"), idle("claude", "Claude")],
  })
  expect(await screen.findByText("Your connections are ready")).toBeTruthy()
  expect(screen.getByText(/Signed in as @lan-dev/)).toBeTruthy()
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "agy is disconnected from your account." } as never)
  fireEvent.click(screen.getByRole("button", { name: "Replace agy" }))
  const dialog = await screen.findByRole("dialog")
  fireEvent.click(within(dialog).getByRole("button", { name: "Disconnect agy" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/agy/remove", {}))
})

test("an expired GitHub sign-in is called out with the way to fix it", async () => {
  resetAppStore(viewerUser)
  renderPage({ ...none, connections: [{ kind: "github", name: "GitHub", connected: true, reconnect: true }, idle("agy", "agy"), idle("omp", "omp"), idle("claude", "Claude")] })
  expect(await screen.findByText("Sign in with GitHub again")).toBeTruthy()
  expect(screen.getByText("Sign in again", { selector: "a" })).toBeTruthy()
})

test("a factory without a sealing key says so and keeps the paste buttons off", async () => {
  resetAppStore(viewerUser)
  renderPage({ ...none, sealing: false })
  expect(await screen.findByText("Connections cannot be saved yet")).toBeTruthy()
  expect((screen.getByRole("button", { name: "Connect Claude" }) as HTMLButtonElement).disabled).toBe(true)
})

test("the way back from GitHub is announced and the detailed view adds what is stored", async () => {
  resetAppStore(viewerUser)
  renderPage(none, "/connections?view=detailed&github=denied")
  expect(await screen.findByText("You cancelled the GitHub sign-in, so nothing changed.")).toBeTruthy()
  expect(screen.getAllByText("Sealed on the server, never shown again").length).toBe(4)
  expect(screen.getByText(/never lent to a run unless the Operator turns that on/)).toBeTruthy()
})

test("the team prompt sits on the same card padding as the connection rows", async () => {
  resetAppStore(viewerUser)
  useApp.getState().setHome({ ...emptyHome, teams: [] })
  renderPage(none)
  const prompt = await screen.findByText("Next: set up your team")
  const promptRow = prompt.closest("li") as HTMLElement
  const connectionRow = screen.getByRole("heading", { name: "GitHub" }).closest("li") as HTMLElement
  expect(promptRow.className).toBe(connectionRow.className)
  expect(promptRow.parentElement?.className).toBe(connectionRow.parentElement?.className)
  expect(screen.getByText("Set up a team").closest("a")?.getAttribute("href")).toBe("/welcome/team")
})
