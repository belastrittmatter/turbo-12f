import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { useApp } from "@/lib/store"
import { PrefsPageView } from "@/pages/prefs"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

test("PrefsPageView renders Harness default and formatted reasoning labels for roles.default.thinking", async () => {
  useApp.setState({
    session: { signedIn: true, mail: false, email: "op@example.com", operator: true, hasPassword: false, csrf: "tok" },
  })
  vi.spyOn(api, "get").mockResolvedValue({
    busy: false,
    failed: "",
    product: "shop",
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
  })
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({})

  render(
    <MemoryRouter initialEntries={["/p/shop/preferences"]}>
      <Routes>
        <Route path="/p/:product/preferences" element={<PrefsPageView />} />
      </Routes>
    </MemoryRouter>,
  )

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

test("PrefsPageView renders People & access and Danger zone tabs with archive and delete project actions", async () => {
  useApp.setState({
    session: { signedIn: true, mail: false, email: "op@example.com", operator: true, hasPassword: false, csrf: "tok" },
  })
  vi.spyOn(api, "get").mockImplementation((async (path: string) => {
    if (path === "/api/p/shop/preferences") {
      return {
        busy: false,
        failed: "",
        product: "shop",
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
        product: "shop",
        canManage: true,
        mail: false,
        operators: ["op@example.com"],
        members: [{ email: "member@example.com", level: "viewer" }],
        knownUsers: ["alice@example.com"],
      }
    }
    if (path === "/api/products") return { seen: [] }
    return {}
  }) as typeof api.get)
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, archived: true, notice: "Done." } as never)

  render(
    <MemoryRouter initialEntries={["/p/shop/settings"]}>
      <Routes>
        <Route path="/" element={<div data-testid="home-landed">Home</div>} />
        <Route path="/p/:product/settings" element={<PrefsPageView />} />
      </Routes>
    </MemoryRouter>,
  )

  fireEvent.click(await screen.findByRole("tab", { name: "People & access" }))
  expect(await screen.findByText("member@example.com")).toBeTruthy()

  fireEvent.click(screen.getByRole("tab", { name: "Danger zone" }))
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
