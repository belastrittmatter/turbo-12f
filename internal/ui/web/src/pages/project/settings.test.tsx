import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { useApp } from "@/lib/store"
import { ProjectSettingsPage } from "@/pages/project/settings"

const shopPage = {
  project: "shop",
  level: "operator",
  archived: false,
  started: 1700000000,
  memberCount: 1,
  canStart: true,
  canManageAccess: true,
  repository: { slug: "acme/shop", stagingBranch: "staging", defaultBranch: "main", stack: "Hono on Cloudflare Workers", healthy: true },
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

test("ProjectSettingsPage lets an Operator change a setting, showing Harness default and formatted reasoning labels for roles.default.thinking", async () => {
  useApp.setState({
    session: { signedIn: true, mail: false, email: "op@example.com", operator: true, hasPassword: false, csrf: "tok" },
  })
  vi.spyOn(api, "get").mockImplementation((async (path: string) => {
    if (path === "/api/p/shop") return shopPage
    if (path === "/api/p/shop/access") return { project: "shop", canManage: true, mail: false, operators: [], members: [] }
    return prefsPage
  }) as typeof api.get)
  const prefsPage = {
    busy: false,
    failed: "",
    project: "shop",
    detailed: false,
    fixed: [],
    waiting: [],
    soleOperator: true,
    editableFile: ".t12/preferences.json",
    fields: [
      {
        key: "roles.default.thinking",
        file: ".t12/preferences.json",
        kind: "choice",
        help: "the reasoning effort every role uses",
        enum: ["default", "off", "low", "medium", "high", "xhigh", "max"],
        min: 0,
        max: 0,
        safety: false,
        required: false,
        value: "",
        set: false,
      },
    ],
  }
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({})

  render(
    <MemoryRouter initialEntries={["/p/shop/settings/preferences"]}>
      <Routes>
        <Route path="/p/:project/settings/:section" element={<ProjectSettingsPage />} />
      </Routes>
    </MemoryRouter>,
  )

  fireEvent.click(await screen.findByRole("button", { name: "Change Every step: reasoning effort" }))
  const trigger = await screen.findByRole("combobox", { name: "New value" })
  expect(trigger.textContent).toContain("Harness default")

  await act(async () => {
    fireEvent.mouseDown(trigger)
    fireEvent.click(trigger)
  })
  const xhighOption = await screen.findByRole("option", { name: "Extra high" })
  await act(async () => {
    fireEvent.pointerDown(xhighOption, { pointerType: "mouse" })
    fireEvent.click(xhighOption)
  })
  fireEvent.change(screen.getByLabelText("Why"), { target: { value: "deeper review" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Save" }))
  })

  expect(postSpy).toHaveBeenCalledWith("/api/p/shop/preferences", {
    key: "roles.default.thinking",
    value: "xhigh",
    why: "deeper review",
  })
})

test("ProjectSettingsPage shows access on its own page and archive and delete on the Operator's danger page", async () => {
  useApp.setState({
    session: { signedIn: true, mail: false, email: "op@example.com", operator: true, hasPassword: false, csrf: "tok" },
  })
  vi.spyOn(api, "get").mockImplementation((async (path: string) => {
    if (path === "/api/p/shop/preferences") {
      return {
        busy: false,
        failed: "",
        project: "shop",
        archived: false,
        detailed: false,
        fixed: [],
        waiting: [],
        soleOperator: true,
        editableFile: ".t12/preferences.json",
        fields: [],
      }
    }
    if (path === "/api/p/shop/access") {
      return {
        project: "shop",
        canManage: true,
        mail: false,
        operators: ["op@example.com"],
        members: [{ email: "member@example.com", level: "viewer" }],
        knownUsers: ["alice@example.com"],
      }
    }
    if (path === "/api/projects") return { seen: [] }
    if (path === "/api/p/shop") return shopPage
    return {}
  }) as typeof api.get)
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, archived: true, notice: "Done." } as never)

  render(
    <MemoryRouter initialEntries={["/p/shop/settings/access"]}>
      <Routes>
        <Route path="/p/:project/settings/:section" element={<ProjectSettingsPage />} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByText("member@example.com")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Archive project" })).toBeNull()
  cleanup()

  render(
    <MemoryRouter initialEntries={["/p/shop/settings/danger"]}>
      <Routes>
        <Route path="/" element={<div data-testid="home-landed">Home</div>} />
        <Route path="/p/:project/settings/:section" element={<ProjectSettingsPage />} />
      </Routes>
    </MemoryRouter>,
  )

  fireEvent.click(await screen.findByRole("button", { name: "Archive project" }))
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Archive project" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/shop/archive", { archived: "1" })

  fireEvent.click(screen.getByRole("button", { name: "Delete project" }))
  const confirmInput = await screen.findByLabelText(/Type shop to confirm/i)
  fireEvent.change(confirmInput, { target: { value: "shop" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Delete project", hidden: false }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/p/shop/delete", {
    confirmName: "shop",
    deleteConversations: "0",
  })
})
