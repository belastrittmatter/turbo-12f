import { render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import type { CIPage } from "@/api/types"
import { resetAppStore } from "@/lib/store"
import { operatorUser, setupShellTestEnv, teardownShellTestEnv } from "@/lib/test-utils"
import { ProjectCIPage } from "@/pages/project/ci"

beforeEach(() => {
  setupShellTestEnv("2026-11-22T20:00:00Z")
  vi.useRealTimers()
  resetAppStore(operatorUser)
})

afterEach(() => {
  teardownShellTestEnv()
})

const run = (id: number, conclusion: string, extra: Partial<CIPage["workflows"]["runs"][number]> = {}): CIPage["workflows"]["runs"][number] => ({
  id,
  name: "CI",
  title: `Run ${id}`,
  status: "completed",
  conclusion,
  url: `https://github.com/acme/bakery/actions/runs/${id}`,
  branch: "main",
  commit: "abcdef0123456789",
  event: "push",
  actor: "lan",
  number: id,
  createdAt: "2026-11-22T10:00:00Z",
  updatedAt: `2026-11-22T1${id}:00:00Z`,
  ...extra,
})

const page: CIPage = {
  project: "bakery-blog",
  repository: "acme/bakery",
  repositoryUrl: "https://github.com/acme/bakery",
  candidates: [
    { tree: "aaaa1111bbbb", commit: "cccc2222dddd", at: 1700000500, pass: true, checks: [{ name: "unit", verdict: "pass", findings: 0, failed: [] }], signedOff: ["lan"] },
    { tree: "eeee3333ffff", commit: "99990000aaaa", at: 1700000100, pass: false, checks: [{ name: "unit", verdict: "pass", findings: 0, failed: [] }, { name: "explorer", verdict: "fail", findings: 1, failed: ["menu opens"] }], signedOff: [] },
  ],
  workflows: { available: true, reason: "", runs: [run(1, "success"), run(2, "failure"), run(3, "", { status: "in_progress" })] },
}

function mount() {
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve(page)) as typeof api.get)
  return render(
    <MemoryRouter initialEntries={["/p/bakery-blog/ci"]}>
      <Routes>
        <Route path="/p/:project/ci" element={<ProjectCIPage />} />
      </Routes>
    </MemoryRouter>,
  )
}

test("a version whose checks fail comes before the ones that pass, with the failing check named", async () => {
  mount()
  await screen.findByText("Release checks")
  const rows = screen.getAllByText(/^(\d+ failing|All \d+ pass|Passes)$/).map((el) => el.textContent)
  expect(rows[0]).toBe("1 failing")
  expect(rows[1]).toBe("Passes")
  expect(screen.getByText("menu opens")).toBeTruthy()
})

test("GitHub Actions runs list the failed one first, each with the way to its logs", async () => {
  mount()
  await screen.findByText("GitHub Actions")
  const list = within(screen.getByRole("heading", { name: "GitHub Actions" }).closest("section") as HTMLElement)
  const titles = list.getAllByText(/^Run \d$/).map((el) => el.textContent)
  expect(titles).toEqual(["Run 2", "Run 3", "Run 1"])
  expect(list.getAllByRole("link", { name: "CI" }).map((a) => a.getAttribute("href"))[0]).toBe("https://github.com/acme/bakery/actions/runs/2")
  expect(list.getByText("Failed")).toBeTruthy()
  expect(list.getByText("In progress")).toBeTruthy()
})

test("a run that could not be read is one plain line, not install instructions", async () => {
  const reason = "GitHub CLI (gh) is not installed; install gh and run gh auth login (or set GH_TOKEN)"
  vi.spyOn(api, "get").mockImplementation((() => Promise.resolve({ ...page, workflows: { available: false, reason, runs: [] } })) as typeof api.get)
  render(
    <MemoryRouter initialEntries={["/p/bakery-blog/ci"]}>
      <Routes>
        <Route path="/p/:project/ci" element={<ProjectCIPage />} />
      </Routes>
    </MemoryRouter>,
  )

  expect(await screen.findByText("GitHub Actions could not be read")).toBeTruthy()
  expect(screen.queryByText(/gh auth login/)).toBeNull()
})
