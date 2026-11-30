import { render, screen, within } from "@testing-library/react"
import { expect, test } from "vite-plus/test"

import { cardState } from "@/components/board/card-state"
import { PartPips, RolePips, sectorPips } from "@/components/kanban/pips"

test("the sectors behind the run are done, the one it stands in says what it is doing, the rest wait", () => {
  expect(sectorPips({ stage: 2, running: true })).toEqual(["pass", "pass", "run", "idle"])
  expect(sectorPips({ stage: 2, running: false })).toEqual(["pass", "pass", "here", "idle"])
  expect(sectorPips({ stage: 0, running: false, needs: "reply" })).toEqual(["needs", "idle", "idle", "idle"])
  expect(sectorPips({ stage: 3, running: false, needs: "signoff" })).toEqual(["pass", "pass", "pass", "needs"])
  expect(sectorPips({ stage: 2, running: false, needs: "retry", stuck: true })).toEqual(["pass", "pass", "fail", "idle"])
  expect(sectorPips({ stage: 2, running: true, stuck: true })).toEqual(["pass", "pass", "run", "idle"])
  expect(sectorPips({ stage: 4, running: false })).toEqual(["pass", "pass", "pass", "pass"])
})

test("every pip says its state in words as well as in colour", () => {
  render(<RolePips run={{ stage: 3, running: false, needs: "signoff" }} />)
  const steps = within(screen.getByRole("list", { name: "Steps of this run" }))
  expect(steps.getByText("Release").parentElement?.textContent).toBe("Release: needs you")
  expect(steps.getByText("Ask").parentElement?.textContent).toBe("Ask: done")
})

test("part pips count the parts that are ready", () => {
  render(<PartPips parts={["pass", "run", "idle", "fail"]} />)
  expect(screen.getByRole("list", { name: "1 of 4 parts ready" })).toBeTruthy()
  expect(screen.getByText("Part 4: stopped")).toBeTruthy()
})

test("a card is described in the run's own words, and a client reads the column in plain words", () => {
  const run = { stage: 2, words: "Building · 1 of 3 parts", running: true, parts: [] }
  expect(cardState({ column: "implement", run })).toEqual({ tone: "info", label: "Building · 1 of 3 parts" })
  expect(cardState({ column: "implement", run: { ...run, stuck: true, running: false } }).tone).toBe("danger")
  expect(cardState({ column: "implement", run: { ...run, stuck: true } }).tone).toBe("info")
  expect(cardState({ column: "backlog" }, "client").label).toBe("Waiting for the team to pick it up")
  expect(cardState({ column: "backlog" }, "factory").label).toBe("Waiting to start")
  expect(cardState({ column: "done", run })).toEqual({ tone: "success", label: "Done" })
  expect(cardState({ column: "backlog", syncError: "boom" }, "factory").tone).toBe("danger")
  expect(cardState({ column: "backlog", syncError: "boom" }, "client").tone).toBe("neutral")
})
