import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react"
import { MemoryRouter } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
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

test("without a GitHub connect right the picker hides the paste box and never calls /api/github/repos", () => {
  const getSpy = vi.spyOn(api, "get")
  render(
    <MemoryRouter>
      <RepoPicker
        target={{ kind: "project", project: "shop", repo: "acme/shop" }}
        onChange={vi.fn()}
        projects={["shop"]}
        projectRepos={{ shop: "acme/shop" }}
        canConnect={false}
      />
    </MemoryRouter>,
  )

  expect(screen.queryByLabelText("Paste GitHub repository")).toBeNull()
  fireEvent.click(screen.getByRole("combobox", { name: "On" }))
  expect(getSpy).not.toHaveBeenCalled()
})

test("a person who can connect deduplicates connected repos and refreshes list on demand", async () => {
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
          connectedProject: "shop",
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
        target={{ kind: "project", project: "shop", repo: "acme/shop" }}
        onChange={vi.fn()}
        projects={["shop"]}
        projectRepos={{ shop: "acme/shop" }}
        canConnect
      />
    </MemoryRouter>,
  )

  fireEvent.click(screen.getByRole("combobox", { name: "On" }))
  expect(await screen.findByRole("option", { name: /acme\/first-extra/ })).toBeTruthy()
  expect(screen.getAllByRole("option", { name: /shop/ })).toHaveLength(1)

  fireEvent.click(screen.getByRole("button", { name: "Refresh repositories" }))
  await waitFor(() => expect(getSpy).toHaveBeenCalledTimes(2))
  expect(await screen.findByRole("option", { name: /acme\/refreshed-extra/ })).toBeTruthy()
})

test("renders empty placeholder when unselected and invokes onCreateProject / onConnectProject only when the person can connect", () => {
  const onConnect = vi.fn()
  const onCreate = vi.fn()
  const view = render(
    <MemoryRouter>
      <RepoPicker
        target={{ kind: "none" }}
        onChange={vi.fn()}
        projects={[]}
        canConnect
        onConnectProject={onConnect}
        onCreateProject={onCreate}
      />
    </MemoryRouter>,
  )

  const combo = screen.getByRole("combobox", { name: "On" })
  expect(combo.textContent).toContain("New project")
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
        projects={["shop"]}
        canConnect={false}
        onConnectProject={onConnect}
        onCreateProject={onCreate}
      />
    </MemoryRouter>,
  )
  fireEvent.click(screen.getByRole("combobox", { name: "On" }))
  expect(screen.queryByRole("button", { name: /Create new project/ })).toBeNull()
  expect(screen.queryByRole("button", { name: /Connect repo/ })).toBeNull()
})

test("a person without GitHub gets one calm line with the link, not an error with Retry", async () => {
  vi.spyOn(api, "get").mockRejectedValue(new ApiError(409, "Connect GitHub under Your connections first: runs use your own credentials."))
  render(
    <MemoryRouter>
      <RepoPicker target={{ kind: "none" }} onChange={vi.fn()} projects={[]} canConnect />
    </MemoryRouter>,
  )
  fireEvent.click(screen.getByRole("combobox", { name: "On" }))
  const line = await screen.findByRole("status")
  expect(line.textContent).toContain("GitHub is not connected")
  expect(within(line).getByRole("link", { name: "Connect" }).getAttribute("href")).toBe("/connections")
  expect(screen.queryByRole("button", { name: /Retry/ })).toBeNull()
  expect(screen.queryByText(/under Your connections first/)).toBeNull()
})

test("repo rows show the top four languages with marks, linguist colors and a proportional bar", async () => {
  vi.spyOn(api, "get").mockResolvedValue({
    authenticated: true,
    repos: [
      {
        fullName: "acme/polyglot",
        owner: "acme",
        name: "polyglot",
        defaultBranch: "main",
        htmlUrl: "https://github.com/acme/polyglot",
        private: true,
        pushedAt: "2026-01-01T00:00:00Z",
        languages: [
          { name: "Go", color: "#00ADD8", share: 0.5 },
          { name: "TypeScript", color: "#3178c6", share: 0.25 },
          { name: "Shell", color: "#89e051", share: 0.1 },
          { name: "HTML", color: "#e34c26", share: 0.05 },
          { name: "CSS", color: "#563d7c", share: 0.04 },
        ],
      },
    ],
  } as never)

  render(
    <MemoryRouter>
      <RepoPicker target={{ kind: "none" }} onChange={vi.fn()} projects={[]} canConnect />
    </MemoryRouter>,
  )
  fireEvent.click(screen.getByRole("combobox", { name: "On" }))
  const row = (await screen.findByRole("option", { name: /acme\/polyglot/ })) as HTMLElement
  const languages = row.querySelector("[data-testid='repo-languages']") as HTMLElement
  expect(languages.querySelectorAll("svg[role='img']")).toHaveLength(4)
  expect(languages.querySelector("svg[aria-label='CSS']")).toBeNull()
  const bar = languages.querySelector("div[role='img']") as HTMLElement
  expect(bar.getAttribute("aria-label")).toBe("Go 50%, TypeScript 25%, Shell 10%, HTML 5%")
  const first = bar.firstElementChild as HTMLElement
  expect(first.style.width).toBe("50%")
  expect(first.style.backgroundColor).toBe("rgb(0, 173, 216)")
  expect(row.textContent).toContain("Private")
})
