import { expect, test } from "vite-plus/test"

import type { OverviewPage, ProjectPage } from "@/api/types"
import { allDone, conversationStage, conversationStatus, deliverySeries, nextMilestone, projectStatus, requestStage, spendForecast, stepSeries } from "@/lib/client-view"
import { healthyProjectPage } from "@/pages/project/test-fixtures"

const day = 86400
const quiet: ProjectPage = { ...healthyProjectPage, inbox: [], approvals: [], release: { ...healthyProjectPage.release, state: "idle", reasons: [] } }

test("a healthy project with nothing waiting is on track and says how much is finished", () => {
  const s = projectStatus(quiet)
  expect(s.tone).toBe("ontrack")
  expect(s.title).toBe("On track")
  expect(s.why).toContain("2 of 3 planned tasks are finished")
})

test("a decision waiting for the client makes the project say Needs you", () => {
  const s = projectStatus(healthyProjectPage)
  expect(s.tone).toBe("needs")
  expect(s.why).toContain("Confirm release notes")
})

test("an unreachable repository, a failing release gate, or a stopped conversation block the project", () => {
  expect(projectStatus({ ...quiet, repository: { ...quiet.repository, healthy: false } }).tone).toBe("blocked")
  expect(projectStatus({ ...quiet, release: { ...quiet.release, state: "red", reasons: ["unit failed"] } }).why).toBe("unit failed")
  const stuck = { ...quiet, requests: quiet.requests.map((r) => ({ ...r, now: "Stuck: needs you" })) }
  const s = projectStatus(stuck)
  expect(s.tone).toBe("blocked")
  expect(s.why).toContain("Menu filter")
})

test("a project without conversations invites the client to start one", () => {
  expect(projectStatus({ ...quiet, requests: [] }).why).toContain("Start a conversation")
})

test("each conversation of a project sits at one stage", () => {
  const base = { state: "building", building: false, needsYou: false, lanes: 3, lanesDone: 1 }
  expect(requestStage({ ...base, state: "done:released" })).toBe(allDone)
  expect(requestStage({ ...base, lanes: 0, lanesDone: 0 })).toBe(0)
  expect(requestStage({ ...base, building: true })).toBe(2)
  expect(requestStage({ ...base, needsYou: true })).toBe(3)
  expect(requestStage({ ...base, lanesDone: 3 })).toBe(4)
})

function overview(over: Partial<OverviewPage>): OverviewPage {
  return {
    lanes: [],
    bound: true,
    building: false,
    busy: false,
    failed: "",
    now: "",
    release: { state: "none", standing: "", reasons: [] },
    access: { editor: true, acceptor: true, run: true, signOff: true, manage: true },
    outcomes: { tasksReady: 0, tasksTotal: 0 },
    ...over,
  } as OverviewPage
}

const lane = (state: string) => ({ lane: "L1", title: "Menu", state, reason: "", resumable: true, cells: [] })

test("a conversation moves from discuss to release as its parts advance", () => {
  expect(conversationStage(overview({}))).toBe(0)
  expect(conversationStage(overview({ lanes: [lane("Waiting its turn")], bound: false }))).toBe(1)
  expect(conversationStage(overview({ lanes: [lane("Being built")] }))).toBe(2)
  expect(conversationStage(overview({ lanes: [lane("Being checked")] }))).toBe(3)
  expect(conversationStage(overview({ lanes: [lane("Ready to try on the test site")] }))).toBe(4)
  expect(conversationStage(overview({ lanes: [lane("Ready to try on the test site")], release: { state: "green", standing: "", reasons: [] } }))).toBe(5)
  expect(conversationStage(overview({ lanes: [lane("Live")], release: { state: "delivered", standing: "", reasons: [] } }))).toBe(allDone)
})

test("a conversation asks the client for an OK, or for sign-off once it is ready to try", () => {
  expect(conversationStatus(overview({ lanes: [lane("Waiting for your OK")] })).tone).toBe("needs")
  const ready = overview({ lanes: [lane("Ready to try on the test site")] })
  expect(conversationStatus(ready).tone).toBe("needs")
  expect(conversationStatus({ ...ready, access: { editor: false, acceptor: false, run: false, signOff: false, manage: false } }).tone).toBe("ontrack")
  expect(conversationStatus(overview({ lanes: [lane("Stuck: needs you")] })).tone).toBe("blocked")
  expect(conversationStatus(overview({ failed: "boom" })).why).not.toContain("boom")
})

test("the next milestone is the first unfinished one, with an estimate only once there is a pace", () => {
  const milestones = [
    { name: "Sprint 1", sprint: 1, tasksTotal: 2, tasksDone: 2, tasksActive: 0, tasksBlocked: 0, requests: [] },
    { name: "Sprint 2", sprint: 2, tasksTotal: 6, tasksDone: 2, tasksActive: 1, tasksBlocked: 0, requests: [] },
  ]
  const now = 100 * day
  const m = nextMilestone({ milestones, started: 90 * day, tasksReady: 4 }, now)
  expect(m).toMatchObject({ name: "Sprint 2", done: 2, total: 6, etaDays: 10 })
  expect(nextMilestone({ milestones, started: now - 3600, tasksReady: 4 }, now)?.etaDays).toBeNull()
  expect(nextMilestone({ milestones, started: 90 * day, tasksReady: 1 }, now)?.etaDays).toBeNull()
  expect(nextMilestone({ milestones: [milestones[0]!], started: 0, tasksReady: 2 }, now)).toBeNull()
})

test("spend is forecast from the cost per finished task, and only once a task is finished", () => {
  expect(spendForecast({ tokens: 0, usd: 2, seconds: 0 }, 2, 5, true)).toEqual({ spent: 2, expected: 5, perTask: 1 })
  expect(spendForecast({ tokens: 0, usd: 2, seconds: 0 }, 0, 5, true)).toBeNull()
  expect(spendForecast({ tokens: 0, usd: 0, seconds: 0 }, 2, 5, true)).toBeNull()
  expect(spendForecast({ tokens: 0, usd: 2, seconds: 0 }, 2, 5, false)).toBeNull()
})

test("delivery is drawn as running totals per day, ending today", () => {
  const t0 = Date.UTC(2026, 10, 1) / 1000
  const series = deliverySeries([t0, t0 + 2 * day], [t0 + 2 * day], t0 + 4 * day)
  expect(series).toEqual([
    { date: "2026-11-01", started: 1, delivered: 0 },
    { date: "2026-11-03", started: 2, delivered: 1 },
    { date: "2026-11-05", started: 2, delivered: 1 },
  ])
  expect(deliverySeries([], [], t0)).toEqual([])
})

test("finished work steps add up over the days they ended", () => {
  const t0 = Date.UTC(2026, 10, 1)
  expect(stepSeries([t0, t0 + 1000, null, t0 + 86400000], t0 + 2 * 86400000)).toEqual([
    { date: "2026-11-01", steps: 2 },
    { date: "2026-11-02", steps: 3 },
    { date: "2026-11-03", steps: 3 },
  ])
  expect(stepSeries([null], t0)).toEqual([])
})
