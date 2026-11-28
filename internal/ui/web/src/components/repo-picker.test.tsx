import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { RepoPicker } from "@/components/repo-picker"

beforeEach(() => {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  Element.prototype.scrollIntoView = vi.fn()
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

test("non-operator hides paste box and never calls /api/github/repos", () => {
  const getSpy = vi.spyOn(api, "get")
  render(
    <MemoryRouter>
      <RepoPicker
        target={{ kind: "product", product: "shop", repo: "acme/shop" }}
        onChange={vi.fn()}
        products={["shop"]}
        productRepos={{ shop: "acme/shop" }}
        operator={false}
      />
    </MemoryRouter>,
  )

  expect(screen.queryByLabelText("Paste GitHub repository")).toBeNull()
  fireEvent.click(screen.getByRole("combobox", { name: "On" }))
  expect(getSpy).not.toHaveBeenCalled()
})

test("operator deduplicates connected repos and refreshes list on demand", async () => {
  let call = 0
  const getSpy = vi.spyOn(api, "get").mockImplementation(async () => {
    call++
    return {
      authenticated: true,
      repos: [
        {
          fullName: "acme/shop",
          owner: "acme",
          name: "shop",
          defaultBranch: "main",
          htmlUrl: "https://github.com/acme/shop",
          private: false,
          connectedProduct: "shop",
        },
        {
          fullName: call === 1 ? "acme/first-extra" : "acme/refreshed-extra",
          owner: "acme",
          name: call === 1 ? "first-extra" : "refreshed-extra",
          defaultBranch: "main",
          htmlUrl: `https://github.com/acme/${call === 1 ? "first-extra" : "refreshed-extra"}`,
          private: false,
        },
      ],
    } as never
  })

  render(
    <MemoryRouter>
      <RepoPicker
        target={{ kind: "product", product: "shop", repo: "acme/shop" }}
        onChange={vi.fn()}
        products={["shop"]}
        productRepos={{ shop: "acme/shop" }}
        operator
      />
    </MemoryRouter>,
  )

  fireEvent.click(screen.getByRole("combobox", { name: "On" }))
  expect(await screen.findByText("acme/first-extra")).toBeTruthy()
  expect(screen.getAllByRole("option", { name: /shop/ })).toHaveLength(1)

  fireEvent.click(screen.getByRole("button", { name: "Refresh repositories" }))
  await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2))
  expect(await screen.findByText("acme/refreshed-extra")).toBeTruthy()
})

test("renders empty placeholder when unselected and invokes onCreateProject / onConnectProduct for operators only", () => {
  const onConnect = vi.fn()
  const onCreate = vi.fn()
  const view = render(
    <MemoryRouter>
      <RepoPicker
        target={{ kind: "none" }}
        onChange={vi.fn()}
        products={[]}
        operator
        onConnectProduct={onConnect}
        onCreateProject={onCreate}
      />
    </MemoryRouter>,
  )

  const combo = screen.getByRole("combobox", { name: "On" })
  expect(combo.textContent).toContain("Select a product or repo")
  fireEvent.click(combo)
  expect(screen.queryByRole("option", { name: "New Project" })).toBeNull()
  fireEvent.click(screen.getByRole("button", { name: /Create new project/ }))
  expect(onCreate).toHaveBeenCalledTimes(1)

  fireEvent.click(combo)
  fireEvent.click(screen.getByRole("button", { name: /Connect repo/ }))
  expect(onConnect).toHaveBeenCalledTimes(1)

  view.unmount()
  render(
    <MemoryRouter>
      <RepoPicker
        target={{ kind: "none" }}
        onChange={vi.fn()}
        products={["shop"]}
        operator={false}
        onConnectProduct={onConnect}
        onCreateProject={onCreate}
      />
    </MemoryRouter>,
  )
  fireEvent.click(screen.getByRole("combobox", { name: "On" }))
  expect(screen.queryByRole("button", { name: /Create new project/ })).toBeNull()
  expect(screen.queryByRole("button", { name: /Connect repo/ })).toBeNull()
})
