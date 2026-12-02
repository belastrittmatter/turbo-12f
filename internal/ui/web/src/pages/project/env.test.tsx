import { act, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { EnvPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
import { ProjectEnvPage } from "@/pages/project/env"

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

const page: EnvPage = {
  project: "bakery-blog",
  canEdit: true,
  environments: ["development", "preview", "production"],
  maxVars: 100,
  maxBytes: 32768,
  vars: [{ name: "STRIPE_SANDBOX_KEY", environments: ["development", "preview"], updatedAt: "2026-11-22T19:00:00Z", updatedBy: "op@example.com" }],
  keyEnvironments: ["preview", "production"],
  integrations: [],
}

function renderPage() {
  return render(
    <MemoryRouter initialEntries={["/p/bakery-blog/env"]}>
      <Routes>
        <Route path="/p/:project/env" element={<ProjectEnvPage />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("ProjectEnvPage lists variables masked, saves a new one with its environments, and deletes one", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(page)) as typeof api.get)
  const postSpy = vi.spyOn(api, "post").mockImplementation((() => Promise.resolve({ ok: true })) as typeof api.post)

  renderPage()

  expect(await screen.findByText("STRIPE_SANDBOX_KEY")).toBeTruthy()
  expect(screen.getByText("Development, Preview")).toBeTruthy()
  expect(screen.getByLabelText("Values are write-only")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: "Add variable" }))
  fireEvent.change(await screen.findByLabelText("Name"), { target: { value: "FEATURE_FLAG" } })
  fireEvent.change(screen.getByLabelText("Value"), { target: { value: "enabled-123" } })
  fireEvent.click(screen.getByLabelText(/Production/))
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save variable" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/bakery-blog/env", { name: "FEATURE_FLAG", value: "enabled-123", environments: ["development", "preview"] })

  fireEvent.click(screen.getByRole("button", { name: "Delete STRIPE_SANDBOX_KEY" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Delete variable" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/bakery-blog/env/delete", { name: "STRIPE_SANDBOX_KEY" })
})

test("ProjectEnvPage is read-only for people who cannot edit the project", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve({ ...page, canEdit: false })) as typeof api.get)
  renderPage()

  expect(await screen.findByText("STRIPE_SANDBOX_KEY")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Add variable" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Delete STRIPE_SANDBOX_KEY" })).toBeNull()
})

const google: EnvPage["integrations"][number] = {
  provider: "google",
  name: "Google",
  use: "People sign in with their Google account",
  auth: "oauth_app",
  ready: false,
  vars: [
    { name: "GOOGLE_CLIENT_ID", set: [], missing: ["preview", "production"] },
    { name: "GOOGLE_CLIENT_SECRET", set: ["preview", "production"], missing: [] },
  ],
  keysUrl: "https://console.cloud.google.com/apis/credentials",
  keysHint: "Google Cloud console: create an OAuth client ID.",
  path: "/api/auth/google/callback",
  callbacks: [{ label: "Test site", url: "https://bakery-blog.try.example.test/api/auth/google/callback" }],
}

test("ProjectEnvPage lists each integration with its missing key, its addresses to register and where to get the keys", async () => {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve({ ...page, integrations: [google] })) as typeof api.get)
  const postSpy = vi.spyOn(api, "post").mockImplementation((() => Promise.resolve({ ok: true })) as typeof api.post)
  renderPage()

  expect(await screen.findByRole("heading", { name: "Integrations" })).toBeTruthy()
  expect(screen.getByText("Missing key")).toBeTruthy()
  expect(screen.getByText("Missing in Preview, Production")).toBeTruthy()
  expect(screen.getByText("Set in Preview, Production")).toBeTruthy()
  expect(screen.getByText("https://bakery-blog.try.example.test/api/auth/google/callback")).toBeTruthy()
  expect(screen.getByLabelText("Copy the test site address")).toBeTruthy()
  expect(screen.getByText("Shown once it is online")).toBeTruthy()
  expect(screen.getByRole("link", { name: /Get the keys/ }).getAttribute("href")).toBe("https://console.cloud.google.com/apis/credentials")

  fireEvent.click(screen.getByRole("button", { name: "Add GOOGLE_CLIENT_ID" }))
  expect(await screen.findByRole("heading", { name: "Add GOOGLE_CLIENT_ID" })).toBeTruthy()
  expect((screen.getByLabelText("Name") as HTMLInputElement).disabled).toBe(true)
  fireEvent.change(screen.getByLabelText("Value"), { target: { value: "client-id-value" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save variable" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/bakery-blog/env", { name: "GOOGLE_CLIENT_ID", value: "client-id-value", environments: ["preview", "production"] })
})

test("ProjectEnvPage shows a ready integration without an add-key button and hides the section when there is none", async () => {
  const ready = { ...google, ready: true, vars: google.vars.map((v) => ({ ...v, set: ["preview", "production" as const], missing: [] })) }
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve({ ...page, integrations: [ready] })) as typeof api.get)
  const first = renderPage()
  expect(await screen.findByText("Ready")).toBeTruthy()
  expect(screen.queryByRole("button", { name: /^Add GOOGLE/ })).toBeNull()
  first.unmount()

  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(page)) as typeof api.get)
  renderPage()
  expect(await screen.findByText("STRIPE_SANDBOX_KEY")).toBeTruthy()
  expect(screen.queryByRole("heading", { name: "Integrations" })).toBeNull()
})
