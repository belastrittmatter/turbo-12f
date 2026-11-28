import { act, cleanup, fireEvent, render, screen } from "@testing-library/react"
import { useState } from "react"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { IssuePicker, type SelectedIssue } from "@/components/issue-picker"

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

function StatefulPicker({
  repo = "acme/shop",
  initial = [],
  maxIssues = 5,
}: {
  repo?: string
  initial?: SelectedIssue[]
  maxIssues?: number
}) {
  const [issues, setIssues] = useState<SelectedIssue[]>(initial)
  return <IssuePicker repo={repo} issues={issues} onChange={setIssues} maxIssues={maxIssues} />
}

test("lazy-loads repo issues only when opened, filters Open/All, enforces cap, and shows auth notice", async () => {
  const getSpy = vi.spyOn(api, "get").mockImplementation(async (path: string) => {
    if (path.includes("state=all")) {
      return {
        authenticated: true,
        repository: "acme/shop",
        maxIssues: 2,
        issues: [
          { owner: "acme", repo: "shop", number: 1, ref: "acme/shop#1", url: "https://github.com/acme/shop/issues/1", title: "Open bug", state: "open" },
          { owner: "acme", repo: "shop", number: 2, ref: "acme/shop#2", url: "https://github.com/acme/shop/issues/2", title: "Closed ref", state: "closed" },
          { owner: "acme", repo: "shop", number: 3, ref: "acme/shop#3", url: "https://github.com/acme/shop/issues/3", title: "Third issue", state: "open" },
        ],
      } as never
    }
    return {
      authenticated: true,
      repository: "acme/shop",
      maxIssues: 2,
      issues: [
        { owner: "acme", repo: "shop", number: 1, ref: "acme/shop#1", url: "https://github.com/acme/shop/issues/1", title: "Open bug", state: "open" },
        { owner: "acme", repo: "shop", number: 3, ref: "acme/shop#3", url: "https://github.com/acme/shop/issues/3", title: "Third issue", state: "open" },
      ],
    } as never
  })

  render(<StatefulPicker maxIssues={2} />)
  expect(getSpy).not.toHaveBeenCalled()
  expect(screen.getByText(/clarifying questions/i)).toBeTruthy()
  expect(screen.getByText("0 of 2 issues")).toBeTruthy()

  fireEvent.click(screen.getByRole("combobox", { name: "Browse repository issues" }))
  expect(await screen.findByRole("option", { name: /#1.*Open bug/ })).toBeTruthy()
  expect(getSpy).toHaveBeenCalledWith("/api/github/issues?repo=acme%2Fshop&state=open", expect.any(AbortSignal))

  fireEvent.click(screen.getByRole("button", { name: "All" }))
  expect(await screen.findByRole("option", { name: /#2.*Closed ref/ })).toBeTruthy()
  expect(getSpy).toHaveBeenCalledWith("/api/github/issues?repo=acme%2Fshop&state=all", expect.any(AbortSignal))

  fireEvent.click(screen.getByRole("option", { name: /#1.*Open bug/ }))
  fireEvent.click(screen.getByRole("option", { name: /#2.*Closed ref/ }))
  expect(await screen.findByText("2 of 2 issues")).toBeTruthy()
  expect(await screen.findByText(/Limit reached \(2 issues\)/)).toBeTruthy()

  fireEvent.click(screen.getByRole("option", { name: /#3.*Third issue/ }))
  expect(screen.getByText("2 of 2 issues")).toBeTruthy()

  fireEvent.click(screen.getByRole("button", { name: "Remove acme/shop#1" }))
  expect(await screen.findByText("1 of 2 issues")).toBeTruthy()
})

test("validates pasted refs, #N shorthand, cross-repo mismatch, PR URLs, and unauthed responses", async () => {
  vi.spyOn(api, "get").mockResolvedValue({
    authenticated: false,
    repository: "acme/shop",
    maxIssues: 5,
    error: "Run gh auth login",
    issues: [],
  } as never)

  render(<StatefulPicker />)
  fireEvent.click(screen.getByRole("combobox", { name: "Browse repository issues" }))
  expect(await screen.findByText(/Run gh auth login/)).toBeTruthy()

  const input = screen.getByLabelText("GitHub issue (optional)")
  const addBtn = screen.getByRole("button", { name: "Add issue" })

  fireEvent.change(input, { target: { value: "other/repo#9" } })
  fireEvent.click(addBtn)
  expect(await screen.findByRole("alert")).toBeTruthy()
  expect(screen.getByRole("alert").textContent).toMatch(/different repository/i)

  fireEvent.change(input, { target: { value: "https://github.com/acme/shop/pull/4" } })
  fireEvent.click(addBtn)
  expect(screen.getByRole("alert").textContent).toMatch(/Pull requests are not supported/i)

  fireEvent.change(input, { target: { value: "#12" } })
  fireEvent.click(addBtn)
  expect(screen.getByRole("link", { name: /acme\/shop#12/ })).toBeTruthy()

  await act(async () => {
    fireEvent.change(input, { target: { value: "https://github.com/acme/shop/issues/15" } })
    fireEvent.keyDown(input, { key: "Enter" })
  })
  expect(screen.getByRole("link", { name: /acme\/shop#15/ })).toBeTruthy()
  expect(screen.getByText("2 of 5 issues")).toBeTruthy()
})
