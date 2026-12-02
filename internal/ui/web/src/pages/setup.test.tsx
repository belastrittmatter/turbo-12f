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
  canDeploy: false,
  connections: [idle("github", "GitHub"), idle("agy", "agy"), idle("omp", "omp"), idle("cloudflare", "Cloudflare"), idle("vercel", "Vercel")],
}

const editor: ConnectionsPage = { ...none, canDeploy: true }

function renderPage(page: ConnectionsPage, url = "/connections", owners?: () => unknown) {
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/connections") return structuredClone(page) as never
    if (path === "/api/github/owners" && owners) return owners() as never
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
  expect(await screen.findByRole("heading", { level: 1, name: "Connections" })).toBeTruthy()
  expect(screen.queryAllByRole("heading", { level: 2 })).toHaveLength(0)
  expect(screen.queryByText("Operator access required")).toBeNull()
  const list = screen.getByRole("list", { name: "Your connections" })
  expect(within(list).getAllByRole("heading", { level: 3 }).map((h) => h.textContent)).toEqual(["GitHub", "agy", "omp"])
  expect(within(list).getAllByText("Not connected")).toHaveLength(3)
  expect(screen.queryByText("Claude")).toBeNull()
  const github = screen.getByText("Connect GitHub").closest("a")
  expect(github?.getAttribute("href")).toBe("/api/signin/github?intent=link&return=connections")
})

test("a connected GitHub whose own account lacks the App says GitHub will refuse a repository there, until installed", async () => {
  resetAppStore(viewerUser)
  let installed = false
  const page: ConnectionsPage = { ...none, connections: [{ kind: "github", name: "GitHub", connected: true, label: "huyhuyhuy8s" }, idle("agy", "agy"), idle("omp", "omp")] }
  renderPage(page, "/connections", () => ({
    login: "huyhuyhuy8s",
    login_ready: installed,
    install_url: "https://github.com/apps/turbo-12f/installations/new",
    orgs: ["cone-labs"],
  }))
  const notice = await screen.findByRole("alert")
  expect(notice.textContent).toContain("GitHub will refuse a new repository in huyhuyhuy8s")
  expect(within(notice).getByRole("link", { name: "Install the App on huyhuyhuy8s" }).getAttribute("href")).toBe(
    "https://github.com/apps/turbo-12f/installations/new",
  )
  installed = true
  fireEvent.click(within(notice).getByRole("button", { name: "I installed it, check again" }))
  await waitFor(() => expect(screen.queryByText(/GitHub will refuse a new repository/)).toBeNull())
})

test("an API key is sent once, sealed, and never shown back", async () => {
  resetAppStore(viewerUser)
  renderPage(none)
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "omp is connected to your account." } as never)
  fireEvent.click(await screen.findByRole("button", { name: "Connect omp" }))
  const dialog = await screen.findByRole("dialog")
  expect(within(dialog).getByText(/Sealed on the server/)).toBeTruthy()
  expect(within(dialog).getByText("Read how connections are secured").closest("a")?.getAttribute("href")).toContain("connections-security.md")
  const key = within(dialog).getByLabelText("Anthropic API key") as HTMLInputElement
  expect(key.type).toBe("password")
  fireEvent.change(key, { target: { value: "sk-ant-test-key-0123456789" } })
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/omp", { anthropicKey: "sk-ant-test-key-0123456789" }))
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  expect(document.body.textContent).not.toContain("sk-ant-test-key-0123456789")
})

test("agy offers an API key first and a sign-in file chosen from disk, not pasted base64", async () => {
  resetAppStore(viewerUser)
  renderPage(none)
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  fireEvent.click(await screen.findByRole("button", { name: "Connect agy" }))
  const dialog = await screen.findByRole("dialog")
  expect(within(dialog).getByLabelText("Gemini API key")).toBeTruthy()
  expect(dialog.textContent).not.toContain("base64")
  fireEvent.click(within(dialog).getByRole("button", { name: /Google sign-in/ }))
  const file = within(dialog).getByLabelText("agy sign-in file") as HTMLInputElement
  const token = new File([new Uint8Array([123, 34, 116, 34, 58, 49, 125])], "antigravity-oauth-token")
  fireEvent.change(file, { target: { files: [token] } })
  expect(await within(dialog).findByText(/ready to seal/)).toBeTruthy()
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/agy", { tokenFile: btoa('{"t":1}') }))
})

test("agy can run under a Google Cloud project's licence instead of the personal account", async () => {
  resetAppStore(viewerUser)
  renderPage(none)
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  fireEvent.click(await screen.findByRole("button", { name: "Connect agy" }))
  const dialog = await screen.findByRole("dialog")
  fireEvent.click(within(dialog).getByRole("button", { name: "Google Cloud project" }))
  const token = new File([new Uint8Array([123, 34, 116, 34, 58, 49, 125])], "antigravity-oauth-token")
  fireEvent.change(within(dialog).getByLabelText("agy sign-in file"), { target: { files: [token] } })
  expect(await within(dialog).findByText(/ready to seal/)).toBeTruthy()

  fireEvent.change(within(dialog).getByLabelText("Google Cloud project ID"), { target: { value: "My Project" } })
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  expect(await within(dialog).findByText(/Enter the Google Cloud project ID/)).toBeTruthy()
  expect(post).not.toHaveBeenCalled()

  fireEvent.change(within(dialog).getByLabelText("Google Cloud project ID"), { target: { value: "my-project-123" } })
  fireEvent.change(within(dialog).getByLabelText("Location (optional)"), { target: { value: "europe-west4" } })
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/agy", { tokenFile: btoa('{"t":1}'), gcpProject: "my-project-123", gcpLocation: "europe-west4" }))
})

test("a Google Cloud project needs a sign-in, but a connected sign-in is kept when only the project changes", async () => {
  resetAppStore(viewerUser)
  renderPage(none)
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  fireEvent.click(await screen.findByRole("button", { name: "Connect agy" }))
  let dialog = await screen.findByRole("dialog")
  fireEvent.click(within(dialog).getByRole("button", { name: "Google Cloud project" }))
  fireEvent.change(within(dialog).getByLabelText("Google Cloud project ID"), { target: { value: "my-project-123" } })
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  expect(await within(dialog).findByText(/Choose your Google sign-in file as well/)).toBeTruthy()
  expect(post).not.toHaveBeenCalled()
  cleanup()

  renderPage({
    ...none,
    connections: [idle("github", "GitHub"), { kind: "agy", name: "agy", connected: true, licence: "Personal Google account", provides: [{ field: "oauth_token", title: "Google sign-in" }] }, idle("omp", "omp")],
  })
  expect(await screen.findByText(/Licence: Personal Google account/)).toBeTruthy()
  fireEvent.click(screen.getByRole("button", { name: "Manage agy" }))
  dialog = await screen.findByRole("dialog")
  fireEvent.click(within(dialog).getByRole("button", { name: "Google Cloud project" }))
  expect(within(dialog).getByText(/Your Google sign-in stays as it is/)).toBeTruthy()
  fireEvent.change(within(dialog).getByLabelText("Google Cloud project ID"), { target: { value: "my-project-123" } })
  fireEvent.click(within(dialog).getByRole("button", { name: "Save changes" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/agy", { gcpProject: "my-project-123" }))
})

test("a connected tool shows what it holds and when a run used it, and a single key can be removed or the whole connection dropped", async () => {
  resetAppStore(viewerUser)
  renderPage({
    ...none,
    connections: [
      { kind: "github", name: "GitHub", connected: true, label: "lan-dev", updatedAt: "2026-11-30T08:00:00Z", expiresAt: "2026-11-30T16:00:00Z" },
      idle("agy", "agy"),
      {
        kind: "omp",
        name: "omp",
        connected: true,
        updatedAt: "2026-11-30T08:00:00Z",
        lastUsedAt: new Date(Date.now() - 3 * 3600 * 1000).toISOString(),
        provides: [
          { field: "anthropic_api_key", title: "Anthropic API key" },
          { field: "openai_api_key", title: "OpenAI API key" },
        ],
      },
    ],
  })
  expect(await screen.findByText("@lan-dev")).toBeTruthy()
  expect(screen.getAllByText("Connected")).toHaveLength(2)
  expect(screen.getByText("Last used 3 hours ago")).toBeTruthy()
  expect(screen.getByText("Anthropic API key · OpenAI API key")).toBeTruthy()
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "done" } as never)
  fireEvent.click(screen.getByRole("button", { name: "Manage omp" }))
  const dialog = await screen.findByRole("dialog")
  fireEvent.click(within(dialog).getByRole("button", { name: "Remove OpenAI API key" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/omp/remove", { part: "openai_api_key" }))
  expect(screen.queryByRole("dialog")).not.toBeNull()
  fireEvent.click(within(dialog).getByRole("button", { name: "Disconnect omp" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/omp/remove", {}))
})

test("Test connection asks the provider and says what it found, in words", async () => {
  resetAppStore(viewerUser)
  renderPage({ ...none, connections: [idle("github", "GitHub"), idle("agy", "agy"), { kind: "omp", name: "omp", connected: true, provides: [{ field: "anthropic_api_key", title: "Anthropic API key" }] }] })
  const post = vi.spyOn(api, "post").mockResolvedValue({
    results: [
      { field: "anthropic_api_key", title: "Anthropic API key", ok: false, verified: true, message: "Anthropic refused it. Replace it with a working one." },
      { field: "auth_json", title: "omp sign-in", ok: true, verified: false, message: "The file looks complete." },
    ],
  } as never)
  fireEvent.click(await screen.findByRole("button", { name: "Test omp connection" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/omp/test"))
  const results = await screen.findByRole("list", { name: "Test results" })
  expect(within(results).getByText(/Anthropic refused it/)).toBeTruthy()
  expect(within(results).getByText(/looks complete/)).toBeTruthy()
})

test("an expired GitHub sign-in is called out with the way to fix it", async () => {
  resetAppStore(viewerUser)
  renderPage({ ...none, connections: [{ kind: "github", name: "GitHub", connected: true, reconnect: true }, idle("agy", "agy"), idle("omp", "omp")] })
  expect(await screen.findByText("Expired")).toBeTruthy()
  expect(screen.getByText("Sign in again", { selector: "a" })).toBeTruthy()
})

test("a factory without a sealing key says so and keeps the paste buttons off", async () => {
  resetAppStore(viewerUser)
  renderPage({ ...none, sealing: false })
  expect(await screen.findByText("Connections cannot be saved yet")).toBeTruthy()
  expect((screen.getByRole("button", { name: "Connect omp" }) as HTMLButtonElement).disabled).toBe(true)
})

test("the way back from GitHub is announced and the security note is said once", async () => {
  resetAppStore(viewerUser)
  renderPage(none, "/connections?view=detailed&github=denied")
  expect(await screen.findByText("You cancelled the GitHub sign-in, so nothing changed.")).toBeTruthy()
  expect(screen.getAllByText(/Sealed on the server/)).toHaveLength(1)
  expect(screen.queryByText(/How your credentials are protected/)).toBeNull()
  expect(screen.queryByText(/Used for/)).toBeNull()
  expect(screen.queryByText(/Runs fall back to the factory/)).toBeNull()
})

test("an Operator on a factory that lends its GitHub account is told exactly what falls back", async () => {
  resetAppStore(viewerUser)
  renderPage({ ...none, shared: true })
  expect(await screen.findByText(/your runs fall back to the factory's GitHub account when yours is missing\. agy and omp always run on your own/)).toBeTruthy()
})

test("the team prompt sits on the same card padding as the connection rows", async () => {
  resetAppStore(viewerUser)
  useApp.getState().setHome({ ...emptyHome, teams: [] })
  renderPage(none)
  const prompt = await screen.findByRole("heading", { name: "Team" })
  const promptRow = prompt.closest("li") as HTMLElement
  const connectionRow = screen.getByRole("heading", { name: "GitHub" }).closest("li") as HTMLElement
  expect(promptRow.className).toBe(connectionRow.className)
  expect(promptRow.parentElement?.className).toBe(connectionRow.parentElement?.className)
  expect(screen.getByText("Set up a team").closest("a")?.getAttribute("href")).toBe("/welcome/team")
})

test("a person who edits no project is not offered hosting accounts", async () => {
  resetAppStore(viewerUser)
  renderPage(none)
  await screen.findByRole("list", { name: "Your connections" })
  expect(screen.queryByRole("list", { name: "Deploy" })).toBeNull()
  expect(screen.queryByRole("heading", { name: "Deploy" })).toBeNull()
})

test("an Editor sees a Deploy section with a Cloudflare and a Vercel card, apart from the credentials runs use", async () => {
  resetAppStore(viewerUser)
  renderPage(editor)
  expect(await screen.findByRole("heading", { level: 2, name: "Deploy" })).toBeTruthy()
  const own = screen.getByRole("list", { name: "Your connections" })
  expect(within(own).getAllByRole("heading", { level: 3 }).map((h) => h.textContent)).toEqual(["GitHub", "agy", "omp"])
  const deploy = screen.getByRole("list", { name: "Deploy" })
  expect(within(deploy).getAllByRole("heading", { level: 3 }).map((h) => h.textContent)).toEqual(["Cloudflare", "Vercel"])
  expect(within(deploy).getAllByText("Not connected")).toHaveLength(2)
})

test("Cloudflare: the guide says the factory cannot sign you up, links the account and the token, and names the least a token needs", async () => {
  resetAppStore(viewerUser)
  renderPage(editor)
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "Cloudflare is connected to your account." } as never)
  fireEvent.click(await screen.findByRole("button", { name: "Connect Cloudflare" }))
  const dialog = await screen.findByRole("dialog")
  expect(within(dialog).getByText(/The factory cannot open a Cloudflare account for you/)).toBeTruthy()
  expect(within(dialog).getByRole("link", { name: /Create a Cloudflare account/ }).getAttribute("href")).toBe("https://dash.cloudflare.com/sign-up")
  expect(within(dialog).getByRole("link", { name: /Create a custom API token/ }).getAttribute("href")).toBe("https://dash.cloudflare.com/profile/api-tokens")
  for (const scope of [/Workers Scripts · Edit/, /D1 · Edit/, /Account Settings · Read/]) expect(dialog.textContent).toMatch(scope)

  const token = within(dialog).getByLabelText("Cloudflare API token") as HTMLInputElement
  expect(token.type).toBe("password")
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  expect(await within(dialog).findByText("Paste your Cloudflare API token first.")).toBeTruthy()
  fireEvent.change(token, { target: { value: "cf-token-0123456789-abcdef" } })
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  expect(await within(dialog).findByText("Paste your Cloudflare account id too.")).toBeTruthy()
  fireEvent.change(within(dialog).getByLabelText("Account id"), { target: { value: "my-account" } })
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  expect(await within(dialog).findByText(/32 letters and digits/)).toBeTruthy()
  expect(post).not.toHaveBeenCalled()

  fireEvent.change(within(dialog).getByLabelText("Account id"), { target: { value: "0123456789abcdef0123456789abcdef" } })
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/cloudflare", { cloudflareToken: "cf-token-0123456789-abcdef", cloudflareAccount: "0123456789abcdef0123456789abcdef" }))
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  expect(document.body.textContent).not.toContain("cf-token-0123456789-abcdef")
})

test("Vercel: a token scoped to the team, with the team's short name optional", async () => {
  resetAppStore(viewerUser)
  renderPage(editor)
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  fireEvent.click(await screen.findByRole("button", { name: "Connect Vercel" }))
  const dialog = await screen.findByRole("dialog")
  expect(within(dialog).getByRole("link", { name: /Create a Vercel account/ }).getAttribute("href")).toBe("https://vercel.com/signup")
  expect(within(dialog).getByRole("link", { name: /Create a token/ }).getAttribute("href")).toBe("https://vercel.com/account/tokens")
  expect(dialog.textContent).toMatch(/scope it to your team/)
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  expect(await within(dialog).findByText("Paste your Vercel token first.")).toBeTruthy()
  fireEvent.change(within(dialog).getByLabelText("Vercel token"), { target: { value: "vercel-token-0123456789" } })
  fireEvent.click(within(dialog).getByRole("button", { name: "Connect" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/vercel", { vercelToken: "vercel-token-0123456789" }))

  cleanup()
  post.mockClear()
  renderPage(editor)
  fireEvent.click(await screen.findByRole("button", { name: "Connect Vercel" }))
  const again = await screen.findByRole("dialog")
  fireEvent.change(within(again).getByLabelText("Vercel token"), { target: { value: "vercel-token-0123456789" } })
  fireEvent.change(within(again).getByLabelText("Team (optional)"), { target: { value: "cone-labs" } })
  fireEvent.click(within(again).getByRole("button", { name: "Connect" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/vercel", { vercelToken: "vercel-token-0123456789", vercelTeam: "cone-labs" }))
})

test("a connected hosting account keeps its token when only the team changes, and can drop the team on its own", async () => {
  resetAppStore(viewerUser)
  const connected: ConnectionsPage = {
    ...editor,
    connections: [
      ...editor.connections.filter((c) => c.kind !== "vercel"),
      { kind: "vercel", name: "Vercel", connected: true, provides: [{ field: "vercel_token", title: "Vercel token" }, { field: "vercel_team", title: "Vercel team" }] },
    ],
  }
  renderPage(connected)
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true } as never)
  fireEvent.click(await screen.findByRole("button", { name: "Manage Vercel" }))
  const dialog = await screen.findByRole("dialog")
  expect(within(dialog).queryByRole("button", { name: "Remove Vercel token" })).toBeNull()
  fireEvent.change(within(dialog).getByLabelText("Team (optional)"), { target: { value: "other-team" } })
  fireEvent.click(within(dialog).getByRole("button", { name: "Save changes" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/vercel", { vercelTeam: "other-team" }))
  cleanup()
  renderPage(connected)
  fireEvent.click(await screen.findByRole("button", { name: "Manage Vercel" }))
  fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Remove Vercel team" }))
  await waitFor(() => expect(post).toHaveBeenCalledWith("/api/connections/vercel/remove", { part: "vercel_team" }))
})
