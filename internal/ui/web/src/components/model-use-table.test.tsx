import { cleanup, fireEvent, render, screen, within } from "@testing-library/react"
import { afterEach, expect, test } from "vite-plus/test"

import type { RoleCost } from "@/api/types"
import { ModelUseTable } from "@/components/lane-grid"
import { filterRows, sortRows, toUseRows, defaultSort } from "@/lib/model-use"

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

const bodyRows = () => within(screen.getByRole("region", { name: "Models" })).getAllByRole("row").slice(1)
const scripted = () => screen.getByRole("region", { name: "Scripted checks" })

test("the table lists the team in the order it works and names each member once", () => {
  render(<ModelUseTable roles={roles} />)
  const owners = bodyRows().map((r) => within(r).getAllByRole("rowheader")[0]!.textContent)
  expect(owners).toEqual(["Product Owner", "Developer", "Developer"])
  expect(bodyRows()[1]!.textContent).toContain("$9.00")
  expect(within(screen.getByRole("region", { name: "Models" })).getByRole("columnheader", { name: /Role/ }).getAttribute("aria-sort")).toBe("ascending")
})

test("sorting by cost puts the most expensive row first, and a second click reverses it", () => {
  render(<ModelUseTable roles={roles} />)
  fireEvent.click(screen.getByRole("button", { name: "Cost" }))
  expect(screen.getByRole("columnheader", { name: /Cost/ }).getAttribute("aria-sort")).toBe("descending")
  expect(bodyRows()[0]!.textContent).toContain("$9.00")
  fireEvent.click(screen.getByRole("button", { name: "Cost" }))
  expect(bodyRows()[0]!.textContent).toContain("Product Owner")
})

test("filters narrow the rows by team member, model and text", () => {
  const rows = toUseRows(roles)
  expect(filterRows(rows, { q: "", role: "owner:po", model: "", harness: "" }).map((r) => r.role)).toEqual(["context-creator"])
  expect(filterRows(rows, { q: "", role: "", model: "small", harness: "" })).toHaveLength(2)
  expect(filterRows(rows, { q: "tests", role: "", model: "", harness: "" }).map((r) => r.role)).toEqual(["qc"])
  expect(sortRows(rows, defaultSort).map((r) => r.role)).toEqual(["context-creator", "engineer", "engineer", "qc"])
})

test("work done by a script is not a model row: it sits under Scripted checks with runs and time only", () => {
  render(<ModelUseTable roles={roles} />)
  expect(screen.queryByText("Script")).toBeNull()
  expect(screen.queryByText("None")).toBeNull()
  expect(within(screen.getByRole("region", { name: "Models" })).queryByText("Tests")).toBeNull()
  const checks = scripted()
  expect(within(checks).getByText("Tests")).toBeTruthy()
  expect(within(checks).getByText("30 s")).toBeTruthy()
  expect(within(checks).queryByRole("columnheader", { name: /Model|Reasoning|Tokens|Cost/ })).toBeNull()
  expect(checks.textContent).not.toContain("$0.00")
})

test("a QA model row and the scripted check of the same work are listed apart", () => {
  render(
    <ModelUseTable
      roles={[
        role("code-review", use("big", 2)),
        { role: "code-review", runs: 10, tokens: 0, usd: 0, seconds: 0, models: [{ harness: "", model: "", thinking: "", runs: 10, tokens: 0, usd: 0, seconds: 0 }] },
      ]}
    />,
  )
  expect(bodyRows()).toHaveLength(1)
  expect(bodyRows()[0]!.textContent).toContain("big")
  expect(within(scripted()).getAllByRole("row")).toHaveLength(2)
})

test("the count covers model rows, and a search that matches only a scripted check leaves it under its own heading", () => {
  render(<ModelUseTable roles={roles} />)
  expect(screen.getByText("3 of 3")).toBeTruthy()
  fireEvent.change(screen.getByLabelText("Search roles and models"), { target: { value: "tests" } })
  expect(screen.getByText("0 of 3")).toBeTruthy()
  expect(within(screen.getByRole("region", { name: "Models" })).getByText("No rows match.")).toBeTruthy()
  expect(within(scripted()).getByText("Tests")).toBeTruthy()
})
