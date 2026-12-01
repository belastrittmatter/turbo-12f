import { cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { afterEach, expect, test } from "vite-plus/test"

import type { RoleCost } from "@/api/types"
import { ModelUseTable } from "@/components/lane-grid"
import { filterRows, sortRows, stageTotals, toUseRows, defaultSort } from "@/lib/model-use"

afterEach(() => {
  cleanup()
})

const use = (model: string, usd: number, harness = "omp") => ({ harness, model, thinking: "", runs: 1, tokens: 100, usd, seconds: 10 })
const role = (name: string, ...models: ReturnType<typeof use>[]): RoleCost => ({
  role: name,
  runs: models.length,
  tokens: models.length * 100,
  usd: models.reduce((s, m) => s + m.usd, 0),
  seconds: models.length * 10,
  models,
})

const roles = [
  role("context-creator", use("small", 0.5)),
  role("engineer", use("big", 9), use("small", 1)),
  role("qc", { harness: "", model: "", thinking: "", runs: 2, tokens: 0, usd: 0, seconds: 30 }),
]

const bodyRows = () => within(document.querySelector("tbody")!).getAllByRole("row")

test("the table starts with the highest cost first and names the role on every row", () => {
  render(<ModelUseTable roles={roles} />)
  const rows = bodyRows()
  expect(rows[0]!.textContent).toContain("Build")
  expect(rows[0]!.textContent).toContain("$9.00")
  expect(rows[1]!.textContent).toContain("Build")
  expect(rows[2]!.textContent).toContain("Context")
  expect(screen.getByRole("columnheader", { name: /Cost/ }).getAttribute("aria-sort")).toBe("descending")
})

test("sorting by role groups the rows under one role label and a second click reverses the order", () => {
  render(<ModelUseTable roles={roles} />)
  fireEvent.click(screen.getByRole("button", { name: "Role" }))
  expect(screen.getByRole("columnheader", { name: /Role/ }).getAttribute("aria-sort")).toBe("ascending")
  const first = bodyRows().map((r) => within(r).getAllByRole("rowheader")[0]!.textContent)
  expect(first.filter(Boolean)).toHaveLength(3)
  expect(first[0]).toBe("Build")
  fireEvent.click(screen.getByRole("button", { name: "Role" }))
  expect(screen.getByRole("columnheader", { name: /Role/ }).getAttribute("aria-sort")).toBe("descending")
})

test("filters narrow the rows by stage, model and text", () => {
  const rows = toUseRows(roles)
  expect(filterRows(rows, { q: "", role: "stage:before", model: "", harness: "" }).map((r) => r.role)).toEqual(["context-creator"])
  expect(filterRows(rows, { q: "", role: "", model: "small", harness: "" })).toHaveLength(2)
  expect(filterRows(rows, { q: "script", role: "", model: "", harness: "" }).map((r) => r.role)).toEqual(["qc"])
  expect(sortRows(rows, defaultSort).map((r) => r.use.usd)).toEqual([9, 1, 0.5, 0])
})

test("stage totals put the roles before the build apart from the build", () => {
  const t = stageTotals(roles)
  expect(t.before.usd).toBe(0.5)
  expect(t.build.usd).toBe(10)
  expect(t.build.runs).toBe(3)
})
