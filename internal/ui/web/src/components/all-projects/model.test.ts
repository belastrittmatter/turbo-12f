import { expect, test } from "vite-plus/test"

import type { HomeRequest } from "@/api/types"
import { readHome } from "@/components/all-projects/model"

const req = (id: string, state: string, extra: Partial<HomeRequest> = {}): HomeRequest => ({
  id,
  title: id,
  fullTitle: id,
  project: "shop",
  now: `now ${id}`,
  state,
  tasksDone: 0,
  tasksTotal: 0,
  updated: 100,
  ...extra,
})

test("puts each conversation in the most urgent list it belongs to, once", () => {
  const lists = readHome({
    requests: [
      req("a", "asking"),
      req("b", "blocked", { updated: 10 }),
      req("c", "done: release ready for review"),
      req("d", "building", { tasksDone: 2, tasksTotal: 5 }),
      req("e", "done: on staging", { updated: 300 }),
      req("f", "asking", { running: true }),
    ],
    inbox: [{ request: "c", title: "c", what: "Try it, then sign off", kind: "signoff", lane: "" }],
  })
  expect(lists.needs.map((n) => [n.id, n.kind])).toEqual([
    ["b", "stuck"],
    ["c", "signoff"],
    ["a", "questions"],
  ])
  expect(lists.needs[1]?.action.to).toBe("/c/c/signoff")
  expect(lists.running.map((r) => r.id)).toEqual(["f", "d"])
  expect(lists.running[1]).toMatchObject({ done: 2, total: 5, working: false })
  expect(lists.finished.map((f) => f.id)).toEqual(["e"])
})

test("a stuck conversation that also waits in the inbox is listed once, as stuck", () => {
  const lists = readHome({
    requests: [req("a", "blocked")],
    inbox: [{ request: "a", title: "a", what: "A part needs you", kind: "part", lane: "x" }],
  })
  expect(lists.needs).toHaveLength(1)
  expect(lists.needs[0]?.kind).toBe("stuck")
})

test("the sentence of the factory moves a conversation: stuck work needs you, work ready to try is finished", () => {
  const lists = readHome({
    requests: [
      req("a", "building", { now: "Part 2 is stuck and needs you." }),
      req("b", "building", { now: "Everything you asked for is ready to try on the test site." }),
      req("c", "done: release ready for review", { now: "Part 2 is stuck and needs you." }),
    ],
    inbox: [],
  })
  expect(lists.needs.map((n) => n.id)).toEqual(["a"])
  expect(lists.finished.map((f) => f.id).sort()).toEqual(["b", "c"])
})
