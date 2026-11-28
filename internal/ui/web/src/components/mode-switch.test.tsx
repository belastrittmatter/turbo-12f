import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { ModePage } from "@/api/types"
import { ModeMenu } from "@/components/mode-switch"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const page = (canChange: boolean, mode: ModePage["mode"] = "review"): ModePage => ({
  mode,
  by: "",
  at: "",
  canChange,
  error: "",
  modes: [
    { id: "review", label: "Request Review", description: "Every command requires approval" },
    { id: "default", label: "Default", description: "Ask before sensitive operations" },
    { id: "auto", label: "Auto", description: "Automatically decide if commands run" },
    { id: "turbo", label: "Turbo", description: "Run all commands without restrictions (the data-loss stop stays)" },
  ],
})

async function open(p: ModePage) {
  render(<ModeMenu page={p} />)
  fireEvent.click(screen.getByRole("button", { name: `Conversation permission: ${p.modes.find((m) => m.id === p.mode)?.label}` }))
  await act(async () => {})
}

test("non-Operators see the modes but no way to change them", async () => {
  await open(page(false))
  expect(await screen.findByText("Every command requires approval")).toBeTruthy()
  expect(screen.queryAllByRole("menuitemradio")).toHaveLength(0)
  expect(screen.getByText(/Only an Operator can change permissions/)).toBeTruthy()
})

test("Operators pick a mode and it is posted", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true })
  vi.spyOn(api, "get").mockResolvedValue(page(true, "auto"))
  await open(page(true))
  const items = await screen.findAllByRole("menuitemradio")
  expect(items).toHaveLength(4)
  fireEvent.click(screen.getByRole("menuitemradio", { name: /Auto/ }))
  await act(async () => {})
  expect(post).toHaveBeenCalledWith("/api/mode", { mode: "auto" })
})

test("Turbo carries a warning", async () => {
  await open(page(false, "turbo"))
  expect(await screen.findByText(/Only the data-loss stop remains/)).toBeTruthy()
})

test("an unreadable mode shows the error and choosing the shown mode posts it again", async () => {
  const post = vi.spyOn(api, "post").mockResolvedValue({ ok: true })
  vi.spyOn(api, "get").mockResolvedValue(page(true, "default"))
  const error = "the mode setting /home/access/mode.json is unreadable; choose the mode again"
  render(<ModeMenu page={{ ...page(true, "default"), error }} />)
  const trigger = screen.getByRole("button", { name: "Conversation permission: Default. The permission setting could not be read." })
  fireEvent.click(trigger)
  await act(async () => {})
  expect(await screen.findByText(error)).toBeTruthy()
  for (const item of screen.getAllByRole("menuitemradio")) expect(item.getAttribute("aria-checked")).toBe("false")
  fireEvent.click(screen.getByRole("menuitemradio", { name: /Default/ }))
  await act(async () => {})
  expect(post).toHaveBeenCalledWith("/api/mode", { mode: "default" })
})
