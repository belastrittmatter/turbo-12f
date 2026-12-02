import { act, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { PrefsPage, SettingsPage } from "@/api/types"
import { useApp } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv, viewerUser, type SignedIn } from "@/lib/test-utils"
import { SettingsTab } from "@/pages/settings"

const baseSettings: SettingsPage = {
  id: "r-20261126-100000-aaaa",
  project: "shop",
  access: { editor: true, acceptor: true, run: true, signOff: true, manage: true },
  detailed: false,
  title: "Add customer reviews",
  fullTitle: "Add customer reviews to storefront",
  now: "Waiting for build",
  state: "confirmed",
  busy: false,
  failed: "",
  opener: "lan@example.com",
  created: 1700000000,
  repo: "acme/shop",
  bound: true,
  building: false,
  preview: { url: "", running: false, other: "", failed: "" },
  testers: [],
  canBuild: true,
  canPreview: true,
  canInviteTesters: true,
}

const basePrefs: PrefsPage = {
  busy: false,
  failed: "",
  project: "shop",
  detailed: false,
  fixed: ["All changes merge through staging first."],
  waiting: [],
  soleOperator: true,
  editableFile: ".t12/preferences.json",
  fields: [
    {
      key: "tools.docs",
      file: ".t12/preferences.json",
      kind: "choice",
      help: "Allow web documentation lookups",
      enum: ["on", "off"],
      min: 0,
      max: 0,
      safety: false,
      required: false,
      value: "on",
      set: true,
    },
    {
      key: "budgets.retry_tokens_per_task",
      file: ".t12/preferences.json",
      kind: "number",
      help: "Retry token budget per task",
      enum: [],
      min: 0,
      max: 100000,
      safety: true,
      required: false,
      value: "4000",
      set: true,
    },
  ],
}

function mountSettings(initialEntry = "/c/r-20261126-100000-aaaa/settings/preferences", user: SignedIn = operatorUser) {
  useApp.setState({ session: user })
  return render(
    <MemoryRouter initialEntries={[initialEntry]}>
      <Routes>
        <Route path="/c/:id/settings/:section" element={<SettingsTab />} />
      </Routes>
    </MemoryRouter>,
  )
}

beforeEach(() => {
  setupShellTestEnv("2026-11-26T10:00:00Z")
  vi.useRealTimers()
})

afterEach(() => {
  teardownShellTestEnv()
})

test("renders project preferences on the Preferences settings page and saves edits", async () => {
  let prefsState = structuredClone(basePrefs)
  const getSpy = vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/c/r-20261126-100000-aaaa/settings") return baseSettings as never
    if (path === "/api/p/shop/preferences") return prefsState as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
  const postSpy = vi.spyOn(api, "post").mockImplementation(async (path: string, form) => {
    if (path === "/api/p/shop/preferences" && form && !(form instanceof FormData)) {
      prefsState = {
        ...prefsState,
        fields: prefsState.fields.map((f) => (f.key === form.key ? { ...f, value: String(form.value) } : f)),
      }
      return {} as never
    }
    return {} as never
  })

  mountSettings()

  expect(await screen.findByText("Preferences for shop")).toBeTruthy()
  expect(screen.queryByRole("heading", { name: "Conversation" })).toBeNull()
  expect(screen.getByRole("link", { name: /Open full page/ }).getAttribute("href")).toBe("/p/shop/settings")

  fireEvent.click(await screen.findByRole("button", { name: "Change Extra tries after a blocking finding" }))
  const retryInput = (await screen.findByLabelText("New value", { selector: "input" })) as HTMLInputElement
  const retryWhy = retryInput.closest("form")!.querySelector("input[id$='-why']") as HTMLInputElement
  fireEvent.change(retryInput, { target: { value: "8000" } })
  fireEvent.change(retryWhy, { target: { value: "complex build" } })
  await act(async () => {
    fireEvent.click(within(retryInput.closest("form")!).getByRole("button", { name: "Save" }))
  })

  expect(postSpy).toHaveBeenCalledWith("/api/p/shop/preferences", {
    key: "budgets.retry_tokens_per_task",
    value: "8000",
    why: "complex build",
  })
  expect(getSpy.mock.calls.filter(([p]) => p === "/api/p/shop/preferences").length).toBeGreaterThanOrEqual(2)
})

test("renders waiting safety-group proposals on the Preferences settings page and posts approval decision", async () => {
  let prefsState: PrefsPage = {
    ...basePrefs,
    waiting: [
      {
        name: "config-budgets-retry_tokens_per_task-1.json",
        key: "budgets.retry_tokens_per_task",
        value: "12000",
        by: operatorUser.email,
        why: "more headroom",
      },
    ],
  }
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/c/r-20261126-100000-aaaa/settings") return baseSettings as never
    if (path === "/api/p/shop/preferences") return prefsState as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
  const postSpy = vi.spyOn(api, "post").mockImplementation(async (path: string) => {
    if (path === "/api/p/shop/preferences/decide") {
      prefsState = { ...prefsState, waiting: [] }
    }
    return {} as never
  })

  mountSettings()

  expect(await screen.findByText("Waiting for an Operator")).toBeTruthy()
  const approveTrigger = screen.getByRole("button", { name: "Approve" }) as HTMLButtonElement
  expect(approveTrigger.disabled).toBe(true)

  fireEvent.click(screen.getByRole("checkbox"))
  expect(approveTrigger.disabled).toBe(false)
  fireEvent.click(approveTrigger)

  const dialog = await screen.findByRole("alertdialog")
  fireEvent.change(within(dialog).getByLabelText("Why"), { target: { value: "approved inline" } })
  await act(async () => {
    fireEvent.click(within(dialog).getByRole("button", { name: "Approve" }))
  })

  expect(postSpy).toHaveBeenCalledWith("/api/p/shop/preferences/decide", {
    proposal: "config-budgets-retry_tokens_per_task-1.json",
    decision: "approve",
    why: "approved inline",
    confirm: "1",
  })
})

test("fetches detailed preferences and renders fixed rules when detailed view is active", async () => {
  const detailedPrefs: PrefsPage = {
    ...basePrefs,
    detailed: true,
    fields: [
      ...basePrefs.fields,
      {
        key: "commands.unit",
        file: ".t12/config.json",
        kind: "string",
        help: "Unit test command",
        enum: [],
        min: 0,
        max: 0,
        safety: false,
        required: true,
        value: "go test ./...",
        set: true,
      },
    ],
  }
  const getSpy = vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/c/r-20261126-100000-aaaa/settings?view=detailed") return { ...baseSettings, detailed: true } as never
    if (path === "/api/p/shop/preferences?view=detailed") return detailedPrefs as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  mountSettings("/c/r-20261126-100000-aaaa/settings/preferences?view=detailed")

  expect(await screen.findByText("Fixed rules")).toBeTruthy()
  expect(screen.getByText("All changes merge through staging first.")).toBeTruthy()
  expect(screen.getByText("Project configuration")).toBeTruthy()
  expect(screen.getByRole("img", { name: "Set by DevOps in the repository" })).toBeTruthy()
  expect(getSpy).toHaveBeenCalledWith("/api/p/shop/preferences?view=detailed", expect.any(AbortSignal))
})

test("renders read-only preferences for non-operators without mutation controls", async () => {
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/c/r-20261126-100000-aaaa/settings") {
      return { ...baseSettings, access: { editor: false, acceptor: false, run: false, signOff: false, manage: false }, canBuild: false, canInviteTesters: false } as never
    }
    if (path === "/api/p/shop/preferences") return basePrefs as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  mountSettings("/c/r-20261126-100000-aaaa/settings/preferences", viewerUser)

  expect(await screen.findByText("Only an Operator changes these settings; you see them as they are on staging.")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Save" })).toBeNull()
  expect(screen.queryByRole("button", { name: "Approve" })).toBeNull()
})

test("shows localized preferences error with retry, while General and Actions stay separate pages", async () => {
  let failPrefs = true
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/c/r-20261126-100000-aaaa/settings") return baseSettings as never
    if (path === "/api/p/shop/preferences") {
      if (failPrefs) throw new ApiError(500, "staging's settings fail their check: invalid JSON")
      return basePrefs as never
    }
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  mountSettings()

  expect(await screen.findByText("Could not load preferences for shop")).toBeTruthy()
  expect(screen.getByText(/staging's settings fail their check/)).toBeTruthy()
  expect(screen.queryByRole("heading", { name: "Conversation" })).toBeNull()

  failPrefs = false
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Try again" }))
  })
  expect(await screen.findByText("Allow web documentation lookups")).toBeTruthy()
})

test("General shows the conversation facts and its project link; Actions shows the build controls", async () => {
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/c/r-20261126-100000-aaaa/settings") return baseSettings as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  const general = mountSettings("/c/r-20261126-100000-aaaa/settings/general")
  expect(await screen.findByRole("heading", { name: "Conversation" })).toBeTruthy()
  expect(screen.getByRole("link", { name: /Open shop workspace/ }).getAttribute("href")).toBe("/p/shop")
  expect(screen.queryByText("State")).toBeNull()
  expect(screen.queryByRole("heading", { name: "Actions" })).toBeNull()
  expect(screen.queryByText("Preferences for shop")).toBeNull()
  general.unmount()

  mountSettings("/c/r-20261126-100000-aaaa/settings/actions")
  expect(await screen.findByText("Build")).toBeTruthy()
  expect(screen.getByText("Test site")).toBeTruthy()
  expect(screen.getByRole("button", { name: "Start the test site" })).toBeTruthy()
  expect(screen.queryByRole("heading", { name: "Conversation" })).toBeNull()
})

test("Actions sends testers to the bug bash and counts who is invited", async () => {
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/c/r-20261126-100000-aaaa/settings") return { ...baseSettings, testers: ["a@example.com", "b@example.com"] } as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  mountSettings("/c/r-20261126-100000-aaaa/settings/actions")
  expect(await screen.findByText("2 invited")).toBeTruthy()
  expect(screen.getByRole("link", { name: /Open bug bash/ }).getAttribute("href")).toBe("/c/r-20261126-100000-aaaa/signoff?section=bugbash")
  expect(screen.queryByLabelText("Email")).toBeNull()
})

test("shows a running test site as a link to its address", async () => {
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/c/r-20261126-100000-aaaa/settings") return { ...baseSettings, preview: { url: "http://127.0.0.1:4100", running: true, other: "", failed: "" } } as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  mountSettings("/c/r-20261126-100000-aaaa/settings/actions")
  expect((await screen.findByRole("link", { name: /Open the test site/ })).getAttribute("href")).toBe("http://127.0.0.1:4100")
  expect(screen.getByText("None yet")).toBeTruthy()
})

test("omits preferences editor for legacy conversations not yet bound to a project", async () => {
  const getSpy = vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/c/r-legacy-1/settings") {
      return { ...baseSettings, id: "r-legacy-1", project: "", repo: "", bound: false, canBuild: false, canPreview: false } as never
    }
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })

  mountSettings("/c/r-legacy-1/settings/preferences")

  expect(await screen.findByText("Project preferences appear here once this conversation is bound to a project.")).toBeTruthy()
  expect(getSpy.mock.calls.filter(([p]) => p.includes("/preferences"))).toHaveLength(0)
})

test("shows the role models as one table and opens the form for the cell an Operator picks", async () => {
  const roleField = (key: string, value: string, kind = "text") => ({
    key,
    file: ".t12/preferences.json",
    kind,
    help: "what the role uses",
    enum: [],
    min: 0,
    max: 0,
    safety: true,
    required: false,
    value,
    set: value !== "",
  })
  const rolePrefs: PrefsPage = {
    ...basePrefs,
    fields: [roleField("roles.default.model", '"gpt-5"'), roleField("roles.review.model", ""), roleField("roles.review.harness", "")],
  }
  vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path === "/api/c/r-20261126-100000-aaaa/settings") return baseSettings as never
    if (path === "/api/p/shop/preferences") return rolePrefs as never
    return Promise.reject(new Error(`unexpected GET ${path}`))
  })
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({} as never)

  mountSettings()

  expect(await screen.findByRole("columnheader", { name: "Reasoning" })).toBeTruthy()
  expect(screen.getByRole("rowheader", { name: "Review" })).toBeTruthy()
  expect(screen.getByRole("button", { name: "Change Every step: model" }).textContent).toBe("gpt-5")
  expect(screen.getByRole("button", { name: "Change Review steps: model" }).textContent).toBe("–")
  expect(screen.queryByText("Not set, so the default applies")).toBeNull()

  fireEvent.click(screen.getByRole("button", { name: "Change Review steps: model" }))
  const input = (await screen.findByLabelText("New value", { selector: "input" })) as HTMLInputElement
  fireEvent.change(input, { target: { value: "claude-opus" } })
  fireEvent.change(screen.getByLabelText("Why"), { target: { value: "stronger review" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/shop/preferences", { key: "roles.review.model", value: "claude-opus", why: "stronger review" })
})
