import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { RepoNameCard } from "@/components/repo-name-card"
import { invalidateCache } from "@/lib/cache"

beforeEach(() => invalidateCache())

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function renderCard(props: Partial<Parameters<typeof RepoNameCard>[0]> = {}) {
  const run = vi.fn().mockResolvedValue(true)
  render(<RepoNameCard id="r1" suggestedName="video-22-ky-nang" confirmed={false} githubOwner="huyhuyhuy8s" value="video-22-ky-nang" onValueChange={() => undefined} disabled={false} saving={false} run={run} {...props} />)
  return run
}

test("offers the person's own login and their organisations, defaulting to the login", async () => {
  vi.spyOn(api, "get").mockResolvedValue({ login: "huyhuyhuy8s", orgs: ["acme-org"] } as never)
  const run = renderCard()

  const owner = screen.getByLabelText("GitHub owner") as HTMLSelectElement
  expect(owner.value).toBe("huyhuyhuy8s")
  expect(await screen.findByRole("option", { name: "acme-org" })).toBeTruthy()
  expect(within(owner).getAllByRole("option").map((o) => o.textContent)).toEqual(["huyhuyhuy8s", "acme-org"])
  expect(screen.queryByText(/cone-labs/)).toBeNull()
  expect(screen.getByText("huyhuyhuy8s/video-22-ky-nang")).toBeTruthy()

  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Confirm repo name" }))
  })
  expect(run).toHaveBeenCalledWith("/api/c/r1/repo-name", { name: "video-22-ky-nang", owner: "huyhuyhuy8s" }, expect.any(String))
})

test("with no organisations listed the person's own login is the only choice", async () => {
  vi.spyOn(api, "get").mockRejectedValue(new Error("GitHub is unreachable"))
  renderCard()
  await act(async () => {})

  const owner = screen.getByLabelText("GitHub owner") as HTMLSelectElement
  expect(within(owner).getAllByRole("option").map((o) => o.textContent)).toEqual(["huyhuyhuy8s"])
})

test("a person without a GitHub login sees only the repository name", async () => {
  vi.spyOn(api, "get").mockRejectedValue(new Error("Connect GitHub under Your connections first"))
  const run = renderCard({ githubOwner: undefined })
  await act(async () => {})

  expect(screen.queryByLabelText("GitHub owner")).toBeNull()
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: "Confirm repo name" }))
  })
  expect(run).toHaveBeenCalledWith("/api/c/r1/repo-name", { name: "video-22-ky-nang" }, expect.any(String))
})
