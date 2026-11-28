import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import type { AccessPage, ProductsPage } from "@/api/types"
import { Toaster } from "@/components/optics/sonner"
import { resetAppStore, useApp } from "@/lib/store"
import { countRequests, jsonResponse, operatorUser, stubFetch, type SignedIn } from "@/lib/test-utils"
import { AccessPageView } from "@/pages/access"

const operatorSession: SignedIn = {
  ...operatorUser,
  mail: false,
  email: "op@example.com",
  hasPassword: true,
}

function makeAccessPage(overrides: Partial<AccessPage> = {}): AccessPage {
  return {
    users: [{ email: "op@example.com", operator: true, hasPassword: true }],
    teams: [],
    pending: [],
    products: ["bakery-blog", "florist"],
    ...overrides,
  }
}

function renderAccessPage() {
  resetAppStore(operatorSession)
  return render(
    <MemoryRouter>
      <AccessPageView />
      <Toaster />
    </MemoryRouter>,
  )
}

async function openSelect(trigger: HTMLElement) {
  await act(async () => {
    fireEvent.mouseDown(trigger)
    fireEvent.click(trigger)
  })
}

async function chooseOption(trigger: HTMLElement, optionName: string | RegExp) {
  await openSelect(trigger)
  const option = await screen.findByRole("option", { name: optionName })
  await act(async () => {
    fireEvent.pointerDown(option, { pointerType: "mouse" })
    fireEvent.click(option)
  })
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  resetAppStore()
})

test("renders Product as a dropdown listing factory products, submits selected product and level, clears email, and updates Teams", async () => {
  const getSpy = vi
    .spyOn(api, "get")
    .mockResolvedValueOnce(makeAccessPage({ products: ["bakery-blog", "florist", "zest-app"] }))
    .mockResolvedValueOnce(
      makeAccessPage({
        products: ["bakery-blog", "florist", "zest-app"],
        users: [
          { email: "op@example.com", operator: true, hasPassword: true },
          { email: "new@example.com", operator: false, hasPassword: false },
        ],
        teams: [{ product: "florist", members: [{ email: "new@example.com", level: "editor" }] }],
      }),
    )
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true, notice: "Invited new@example.com to florist as editor." })

  renderAccessPage()

  const productTrigger = await screen.findByRole("combobox", { name: "Product" })
  expect(screen.queryByRole("textbox", { name: "Product" })).toBeNull()

  await openSelect(productTrigger)
  const options = await screen.findAllByRole("option")
  expect(options.map((o) => o.textContent)).toEqual(["bakery-blog", "florist", "zest-app"])

  const floristOption = screen.getByRole("option", { name: "florist" })
  await act(async () => {
    fireEvent.pointerDown(floristOption, { pointerType: "mouse" })
    fireEvent.click(floristOption)
  })

  const emailInput = screen.getByLabelText("Email") as HTMLInputElement
  fireEvent.change(emailInput, { target: { value: "new@example.com" } })
  await chooseOption(screen.getByRole("combobox", { name: "Level" }), /Editor/)

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Invite" }))
  })

  expect(postSpy).toHaveBeenCalledWith("/api/access/invite", {
    email: "new@example.com",
    product: "florist",
    level: "editor",
  })
  expect(getSpy).toHaveBeenCalledTimes(2)
  expect((screen.getByLabelText("Email") as HTMLInputElement).value).toBe("")
  expect(await screen.findByText("new@example.com")).toBeTruthy()
  expect(screen.queryByRole("alert")).toBeNull()
})

test("blocks submitting without a selected product and clears the error once a product is chosen", async () => {
  vi.spyOn(api, "get").mockResolvedValue(makeAccessPage())
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true })

  renderAccessPage()

  const productTrigger = await screen.findByRole("combobox", { name: "Product" })
  fireEvent.change(screen.getByLabelText("Email"), { target: { value: "alice@example.com" } })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Invite" }))
  })

  expect(postSpy).not.toHaveBeenCalled()
  expect(productTrigger.getAttribute("aria-invalid")).toBe("true")
  expect(screen.getByRole("alert").textContent).toMatch(/product/i)

  await chooseOption(productTrigger, "bakery-blog")
  expect(productTrigger.getAttribute("aria-invalid")).toBeNull()
  expect(screen.queryByRole("alert")).toBeNull()
})

test("preserves email, product, and level when invite fails on the server and shows error notice", async () => {
  vi.spyOn(api, "get").mockResolvedValue(makeAccessPage())
  vi.spyOn(api, "post").mockRejectedValue(new ApiError(400, "invite rejected by server"))

  renderAccessPage()

  const productTrigger = await screen.findByRole("combobox", { name: "Product" })
  const emailInput = screen.getByLabelText("Email") as HTMLInputElement
  const levelTrigger = screen.getByRole("combobox", { name: "Level" })

  fireEvent.change(emailInput, { target: { value: "bob@example.com" } })
  await chooseOption(productTrigger, "florist")
  await chooseOption(levelTrigger, /Editor/)

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Invite" }))
  })

  expect(await screen.findByText("invite rejected by server")).toBeTruthy()
  expect(emailInput.value).toBe("bob@example.com")
  expect(productTrigger.textContent).toContain("florist")
  expect(levelTrigger.textContent).toContain("Editor")
})

test("disables Product dropdown and Invite button with helper text when zero products exist", async () => {
  vi.spyOn(api, "get").mockResolvedValue(makeAccessPage({ products: [] }))
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true })

  renderAccessPage()

  const productTrigger = (await screen.findByRole("combobox", { name: "Product" })) as HTMLButtonElement
  const inviteButton = screen.getByRole("button", { name: "Invite" }) as HTMLButtonElement

  expect(productTrigger.disabled).toBe(true)
  expect(inviteButton.disabled).toBe(true)
  expect(screen.getByText(/Create a product.*before inviting/i)).toBeTruthy()

  await act(async () => {
    fireEvent.submit(inviteButton.closest("form")!)
  })
  expect(postSpy).not.toHaveBeenCalled()
})

test("handles long product slugs with truncation, many products with scroll, and keyboard navigation", async () => {
  const longSlug = "very-long-product-slug-" + "segment-".repeat(12) + "end"
  const manyProducts = [longSlug, ...Array.from({ length: 30 }, (_, i) => `product-${String(i + 1).padStart(2, "0")}`)]
  vi.spyOn(api, "get").mockResolvedValue(makeAccessPage({ products: manyProducts }))

  renderAccessPage()

  const productTrigger = await screen.findByRole("combobox", { name: "Product" })
  const valueSpan = productTrigger.querySelector('[data-slot="select-value"]')
  expect(productTrigger.className).toContain("min-w-0")
  expect(valueSpan?.className).toContain("truncate")
  expect(productTrigger.parentElement?.className).toContain("min-w-0")

  await act(async () => {
    productTrigger.focus()
    fireEvent.keyDown(productTrigger, { key: "ArrowDown" })
  })
  const popup = (await screen.findByRole("listbox")).closest('[data-slot="select-content"]')
  expect(popup?.className).toContain("overflow-y-auto")
  expect(screen.getAllByRole("option")).toHaveLength(31)

  const longOption = screen.getByRole("option", { name: longSlug })
  expect(within(longOption).getByText(longSlug).className).toContain("truncate")

  await act(async () => {
    fireEvent.keyDown(screen.getByRole("listbox"), { key: "Escape" })
  })
  expect(screen.queryByRole("listbox")).toBeNull()

  await act(async () => {
    productTrigger.focus()
    fireEvent.keyDown(productTrigger, { key: "ArrowDown" })
  })
  const listbox = await screen.findByRole("listbox")
  await act(async () => {
    fireEvent.keyDown(listbox, { key: "ArrowDown" })
  })
  const highlightedOption = screen.getByRole("option", { name: "product-01" })
  expect(highlightedOption.hasAttribute("data-highlighted")).toBe(true)
  await act(async () => {
    fireEvent.keyDown(highlightedOption, { key: "Enter" })
  })
  expect(productTrigger.textContent).toContain("product-01")
  expect(productTrigger.getAttribute("title")).toBe("product-01")
})

test("Invite Level trigger and options truncate cleanly with ellipsis and expose full labels via title", async () => {
  vi.spyOn(api, "get").mockResolvedValue(makeAccessPage())

  renderAccessPage()

  const levelTrigger = await screen.findByRole("combobox", { name: "Level" })
  const levelValue = levelTrigger.querySelector('[data-slot="select-value"]')
  expect(levelTrigger.className).toContain("min-w-0")
  expect(levelTrigger.parentElement?.className).toContain("min-w-0")
  expect(levelValue?.className).toContain("block")
  expect(levelValue?.className).toContain("min-w-0")
  expect(levelValue?.className).toContain("truncate")

  await chooseOption(levelTrigger, /Editor/)
  expect(levelTrigger.getAttribute("title")).toBe("Editor: also opens conversations and answers")

  await openSelect(levelTrigger)
  const editorOption = await screen.findByRole("option", { name: /Editor/ })
  expect(editorOption.getAttribute("title")).toBe("Editor: also opens conversations and answers")
  expect(within(editorOption).getByText("Editor: also opens conversations and answers").className).toContain("truncate")
})

test("approving a waiting person pre-fills email while preserving a valid selectable Product dropdown", async () => {
  vi.spyOn(api, "get")
    .mockResolvedValueOnce(
      makeAccessPage({
        pending: [{ email: "waiter@example.com", code: "ABC123", created: 1, existing: false, operator: false }],
      }),
    )
    .mockResolvedValue(
      makeAccessPage({
        pending: [],
        teams: [{ product: "bakery-blog", members: [{ email: "waiter@example.com", level: "viewer" }] }],
      }),
    )
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true })

  renderAccessPage()

  const approveButton = await screen.findByRole("button", { name: "Approve" })
  await act(async () => {
    fireEvent.click(approveButton)
  })

  expect(postSpy).toHaveBeenCalledWith("/api/access/approve", { email: "waiter@example.com", code: "ABC123" })
  const emailInput = screen.getByLabelText("Email") as HTMLInputElement
  expect(emailInput.value).toBe("waiter@example.com")

  const productTrigger = screen.getByRole("combobox", { name: "Product" }) as HTMLButtonElement
  expect(productTrigger.disabled).toBe(false)
  await chooseOption(productTrigger, "bakery-blog")

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Invite" }))
  })
  expect(postSpy).toHaveBeenLastCalledWith("/api/access/invite", {
    email: "waiter@example.com",
    product: "bakery-blog",
    level: "viewer",
  })
})

test("approving a waiting person keeps an already-selected product intact", async () => {
  vi.spyOn(api, "get").mockResolvedValue(
    makeAccessPage({
      pending: [{ email: "second@example.com", code: "XYZ789", created: 2, existing: false, operator: false }],
    }),
  )
  vi.spyOn(api, "post").mockResolvedValue({ ok: true })

  renderAccessPage()

  const productTrigger = await screen.findByRole("combobox", { name: "Product" })
  await chooseOption(productTrigger, "florist")

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Approve" }))
  })

  expect((screen.getByLabelText("Email") as HTMLInputElement).value).toBe("second@example.com")
  expect(productTrigger.textContent).toContain("florist")
})

test("AccessPageView refreshes sidebar products only after a succeeded operator transfer", async () => {
  const accessData = makeAccessPage({
    users: [
      { email: "op@example.com", operator: true, hasPassword: true },
      { email: "flora@example.com", operator: false, hasPassword: true },
    ],
    teams: [{ product: "florist", members: [{ email: "flora@example.com", level: "viewer" }] }],
    products: ["bakery-blog", "florist"],
  })
  const productsData: ProductsPage = { seen: ["florist"] }
  const fetchSpy = stubFetch((path) => {
    if (path === "/api/products") return jsonResponse(productsData)
    if (path === "/api/access") return jsonResponse(accessData)
    return jsonResponse({ error: `unexpected ${path}` }, 404)
  })
  vi.stubGlobal("fetch", fetchSpy)
  const postSpy = vi
    .spyOn(api, "post")
    .mockResolvedValueOnce({ ok: true, notice: "Invited." })
    .mockResolvedValueOnce({ ok: true, notice: "Editor." })
    .mockResolvedValueOnce({ ok: true, notice: "Operator." })
    .mockResolvedValueOnce({ ok: true, notice: "Removed." })
    .mockRejectedValueOnce(new ApiError(400, "transfer blocked"))
    .mockResolvedValueOnce({ ok: true, notice: "Handed over." })

  renderAccessPage()

  await chooseOption(await screen.findByRole("combobox", { name: "Product" }), "bakery-blog")
  fireEvent.change(screen.getByLabelText("Email"), { target: { value: "alice@example.com" } })
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Invite" }))
  })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Make Operator" }))
  })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /^By project/ }))
  })
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Make Editor" }))
  })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Remove" }))
  })
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Remove member" }))
  })

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /^People/ }))
  })
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Hand over my Operator role" }))
  })
  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Hand over" }))
  })

  expect(postSpy).toHaveBeenCalledTimes(5)
  expect(countRequests(fetchSpy, "/api/products")).toBe(0)

  await act(async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Hand over" }))
  })

  expect(postSpy).toHaveBeenCalledTimes(6)
  expect(countRequests(fetchSpy, "/api/products")).toBe(1)
  expect(useApp.getState().seen).toEqual(["florist"])
})

test("EmailCombobox and TailscaleCombobox offer known contacts and fill tailscale login on selection", async () => {
  vi.spyOn(api, "get").mockResolvedValue(
    makeAccessPage({
      knownContacts: [
        { email: "op@example.com", tailscale: "op@github", operator: true, source: "account" },
        { email: "alex@example.com", tailscale: "alex@github", operator: false, source: "invited" },
      ],
    }),
  )
  const postSpy = vi.spyOn(api, "post").mockResolvedValue({ ok: true })

  renderAccessPage()

  const emailInput = await screen.findByLabelText("Email")
  fireEvent.click(emailInput)
  fireEvent.focus(emailInput)
  fireEvent.change(emailInput, { target: { value: "alex" } })
  expect((emailInput as HTMLInputElement).value).toBe("alex")
  const contactOpt = await screen.findByRole("option", { name: /alex@example\.com/ })
  await act(async () => {
    fireEvent.click(contactOpt)
  })
  expect((emailInput as HTMLInputElement).value).toBe("alex@example.com")
  const tailscaleInput = screen.getByLabelText("Tailscale login (optional)") as HTMLInputElement
  expect(tailscaleInput.value).toBe("alex@github")
  fireEvent.click(tailscaleInput)
  fireEvent.focus(tailscaleInput)
  fireEvent.change(tailscaleInput, { target: { value: "alex@github" } })
  expect(tailscaleInput.value).toBe("alex@github")

  await chooseOption(screen.getByRole("combobox", { name: "Product" }), "bakery-blog")
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Invite" }))
  })
  expect(postSpy).toHaveBeenCalledWith("/api/access/invite", {
    email: "alex@example.com",
    product: "bakery-blog",
    level: "viewer",
    tailscale: "alex@github",
  })
})
