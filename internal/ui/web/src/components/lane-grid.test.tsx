import { cleanup, render, screen } from "@testing-library/react"
import { afterEach, expect, test } from "vite-plus/test"

import type { Lane } from "@/api/types"
import { LaneGrid, ModelUseTable, cellSentence, reachedGoal, trackPosition } from "@/components/lane-grid"

afterEach(() => {
  cleanup()
})

test("ModelUseTable renders separate model and reasoning columns consistently", () => {
  render(
    <ModelUseTable
      roles={[
        {
          role: "analyzer",
          runs: 2,
          tokens: 1000,
          usd: 0,
          seconds: 12,
          models: [{ harness: "agy", model: "gemini-4-neon", thinking: "medium", runs: 2, tokens: 1000, usd: 0, seconds: 12 }],
        },
        {
          role: "engineer",
          runs: 1,
          tokens: 500,
          usd: 0,
          seconds: 8,
          models: [{ harness: "agy", model: "gemini-4-neon", thinking: "high", runs: 1, tokens: 500, usd: 0, seconds: 8 }],
        },
      ]}
    />,
  )

  expect(screen.getAllByText("gemini-4-neon")).toHaveLength(2)
  expect(screen.getByText("Medium")).toBeTruthy()
  expect(screen.getByText("High")).toBeTruthy()
  expect(screen.queryByText(/default effort/i)).toBeNull()
})

test("cellSentence says how many attempts a step took and who sent it back", () => {
  expect(cellSentence("engineer", "done", { attempts: 3, sentBack: 2, sentBackBy: ["qc"] })).toBe("Build: done after 3 attempts, sent back twice by Tests")
  expect(cellSentence("qc", "done", { attempts: 1 })).toBe("Tests: done")
  expect(cellSentence("engineer", "", { attempts: 1, sentBack: 1, sentBackBy: ["qc", "code-review"] })).toBe("Build: waiting to run again, sent back once by Tests and Review")
  expect(cellSentence("merge", "", undefined)).toBe("Merge: not reached")
})

test("trackPosition ends the racing line at the running step, or where a sent-back part will start again", () => {
  expect(trackPosition(["done", "done", "running", "", ""], undefined)).toBe(2)
  expect(trackPosition(["done", "", "sent-back", "", ""], [{ attempts: 1 }, { attempts: 1, sentBack: 1 }, { attempts: 1 }, { attempts: 0 }, { attempts: 0 }])).toBe(1)
  expect(trackPosition(["done", "stopped", "", ""], undefined)).toBe(1)
  expect(trackPosition(["done", "done", "done"], undefined)).toBe(2)
  expect(trackPosition(["", "", ""], undefined)).toBe(-1)
})

test("LaneGrid draws the driven track, a red kerb on a stopped step and attempt counts", () => {
  const lane: Lane = {
    lane: "t1",
    title: "Menu",
    state: "Stuck: needs you",
    reason: "",
    resumable: true,
    cells: ["done", "done", "stopped", ""],
    runs: [{ attempts: 1 }, { attempts: 3, sentBack: 2, sentBackBy: ["qc"] }, { attempts: 2 }, { attempts: 0 }],
  }
  const { container } = render(<LaneGrid steps={["analyze", "engineer", "qc", "merge"]} lanes={[lane]} />)
  const table = container.querySelector("table")!
  expect(table.querySelectorAll(".racing-line")).toHaveLength(4)
  expect(table.querySelectorAll(".track-dots")).toHaveLength(4)
  expect(table.querySelectorAll(".kerb-danger")).toHaveLength(1)
  expect(screen.getByRole("img", { name: "Build: done after 3 attempts, sent back twice by Tests" })).toBeTruthy()
  expect(container.querySelector("tbody")?.textContent).toContain("×3")
})

test("each team member is named once above the steps they own, and every track ends at the goal", () => {
  const lane: Lane = { lane: "t1", title: "Menu", state: "Being built", reason: "", resumable: false, cells: ["done", "running", "", "", "", ""] }
  const { container } = render(<LaneGrid steps={["analyze", "engineer", "qa", "merge-policy", "merge", "deploy-dry-run"]} lanes={[lane]} />)
  const groups = [...container.querySelectorAll("thead th[scope=colgroup]")].map((th) => [th.textContent, th.getAttribute("colspan")])
  expect(groups).toEqual([
    ["Tech Lead", "1"],
    ["Developer", "1"],
    ["QA", "1"],
    ["DevOps", "3"],
  ])
  expect(screen.getByRole("img", { name: "Goal: not reached yet" })).toBeTruthy()
})

test("a merged part reaches the chequered goal and drops its state chip", () => {
  const lane: Lane = { lane: "t1", title: "Menu", state: "Ready to try on the test site", reason: "", resumable: false, cells: ["done", "done", "done"] }
  const { container } = render(<LaneGrid steps={["analyze", "engineer", "qa"]} lanes={[lane]} />)
  expect(screen.getByRole("img", { name: "Goal reached: merged into the test site" })).toBeTruthy()
  expect(container.querySelector("tbody")?.textContent).not.toContain("Ready to try on the test site")
  expect(container.querySelector("table")!.querySelectorAll(".track-dots")).toHaveLength(0)
})

test("a part merged into the test site is not at the goal while a step of its track, the deploy dry run, is still to come", () => {
  const steps = ["analyze", "engineer", "qa", "merge-policy", "merge", "deploy-dry-run"]
  const lane: Lane = { lane: "t1", title: "Menu", state: "Ready to try on the test site", reason: "", resumable: false, cells: ["done", "done", "done", "done", "done", ""] }
  const { rerender } = render(<LaneGrid steps={steps} lanes={[lane]} />)
  expect(screen.getByRole("img", { name: "Goal: not reached yet" })).toBeTruthy()
  expect(reachedGoal(lane)).toBe(false)
  rerender(<LaneGrid steps={steps} lanes={[{ ...lane, cells: ["done", "done", "done", "done", "done", "running"] }]} />)
  expect(screen.getByRole("img", { name: "Goal: not reached yet" })).toBeTruthy()
  rerender(<LaneGrid steps={steps} lanes={[{ ...lane, cells: ["done", "done", "done", "done", "done", "done"] }]} />)
  expect(screen.getByRole("img", { name: "Goal reached: merged into the test site" })).toBeTruthy()
})

test("the part list gives every part its title, state and a sector per step with attempt counts", () => {
  const lane: Lane = {
    lane: "t1",
    title: "Menu",
    state: "Stuck: needs you",
    reason: "",
    resumable: true,
    cells: ["done", "done", "stopped", ""],
    runs: [{ attempts: 1 }, { attempts: 3, sentBack: 2, sentBackBy: ["qc"] }, { attempts: 2 }, { attempts: 0 }],
  }
  render(<LaneGrid steps={["analyze", "engineer", "qc", "merge"]} lanes={[lane]} />)
  const list = screen.getAllByRole("list", { name: "Parts by step" })[0]!
  expect(list.textContent).toContain("Menu")
  expect(list.textContent).toContain("t1")
  expect(list.textContent).toContain("Stuck: needs you")
  expect(list.textContent).toContain("Build: Done")
  expect(list.textContent).toContain("Tests: Stopped")
  expect(list.textContent).toContain("×3")
  expect(list.querySelectorAll("ol > li")).toHaveLength(4)
})
