import type { MilestoneStat, OverviewPage, ProjectPage, Spend } from "@/api/types"
import { nowTone } from "@/components/status"

export type StatusTone = "ontrack" | "needs" | "blocked"
export type ClientStatus = { tone: StatusTone; title: "On track" | "Needs you" | "Blocked"; why: string }

/** Where a piece of work stands, in the words a client uses. */
export const stages = [
  { key: "discuss", label: "Discuss", hint: "We agree what you want." },
  { key: "plan", label: "Plan", hint: "The plan is written and confirmed." },
  { key: "build", label: "Build", hint: "The work is being made." },
  { key: "check", label: "Check", hint: "Every part is tested before you see it." },
  { key: "preview", label: "Preview", hint: "You try it on the test site." },
  { key: "release", label: "Release", hint: "It goes live." },
] as const

export type StageKey = (typeof stages)[number]["key"]

/** Index of the stage that comes after the last one: everything is finished. */
export const allDone = stages.length

const STUCK = "Stuck: needs you"
const YOUR_OK = "Waiting for your OK"
const buildingStates: Record<string, true> = { "Being built": true, "Waiting its turn": true, "Fixing a problem we found": true, "Fixing a problem on the live site": true }
const finishedStates: Record<string, true> = { "Ready to try on the test site": true, Live: true }

type RequestRow = ProjectPage["requests"][number]

/** The stage one conversation of a project is in, from what the project list already says about it. */
export function requestStage(r: Pick<RequestRow, "state" | "building" | "needsYou" | "lanes" | "lanesDone">): number {
  if (r.state.startsWith("done")) return allDone
  if (r.lanes === 0) return 0
  if (r.building) return 2
  if (r.lanesDone >= r.lanes) return 4
  return r.needsYou ? 3 : 2
}

/** The stage a single conversation is in, from the state of each of its parts. */
export function conversationStage(d: Pick<OverviewPage, "lanes" | "bound" | "building" | "release">): number {
  if (d.release.state === "delivered") return allDone
  if (d.lanes.length === 0) return 0
  if (!d.bound && !d.building) return 1
  if (d.lanes.every((l) => finishedStates[l.state])) return d.release.state === "green" ? 5 : 4
  if (d.lanes.some((l) => buildingStates[l.state] || l.state === STUCK)) return 2
  return 3
}

export function projectStatus(d: ProjectPage): ClientStatus {
  const stuck = d.requests.filter((r) => !r.state.startsWith("done") && nowTone(r.now ?? "") === "danger")
  if (!d.repository.healthy) {
    return { tone: "blocked", title: "Blocked", why: "We can't reach the project's code right now, so no new work can start until that is fixed." }
  }
  if (d.release.state === "unavailable") {
    return { tone: "blocked", title: "Blocked", why: d.release.reasons[0] ?? "Releasing is unavailable right now." }
  }
  if (stuck.length > 0) {
    const first = stuck[0]!
    return {
      tone: "blocked",
      title: "Blocked",
      why: stuck.length === 1 ? `“${first.title}” stopped and can't move on by itself.` : `${stuck.length} pieces of work stopped and can't move on by themselves.`,
    }
  }
  if (d.release.state === "red") {
    return { tone: "blocked", title: "Blocked", why: d.release.reasons[0] ?? "A check on the test site is failing, so nothing can go live yet." }
  }
  if (d.inbox.length > 0) {
    const first = d.inbox[0]!
    return {
      tone: "needs",
      title: "Needs you",
      why: d.inbox.length === 1 ? `${first.what}.` : `${d.inbox.length} decisions are waiting for you, starting with: ${first.what}.`,
    }
  }
  if (d.requests.length === 0) return { tone: "ontrack", title: "On track", why: "Nothing has started yet. Start a conversation to begin." }
  const open = d.requests.filter((r) => !r.state.startsWith("done")).length
  if (open === 0) return { tone: "ontrack", title: "On track", why: "Everything started so far has been delivered. Nothing is waiting on you." }
  return {
    tone: "ontrack",
    title: "On track",
    why: d.tasksTotal > 0 ? `${d.tasksReady} of ${d.tasksTotal} planned tasks are finished and nothing is waiting on you.` : "The work is moving and nothing is waiting on you.",
  }
}

export function conversationStatus(d: OverviewPage): ClientStatus {
  const stage = conversationStage(d)
  const stuck = d.lanes.filter((l) => l.state === STUCK).length
  if (d.failed || d.release.state === "red" || stuck > 0) {
    const why = d.failed
      ? "The last step stopped before it finished."
      : stuck > 0
        ? stuck === 1
          ? "One part stopped after several tries and needs a person to restart it."
          : `${stuck} parts stopped after several tries and need a person to restart them.`
        : (d.release.reasons[0] ?? "A check on the test site is failing, so it can't go live yet.")
    return { tone: "blocked", title: "Blocked", why }
  }
  const waiting = d.lanes.filter((l) => l.state === YOUR_OK).length
  if (waiting > 0) {
    return { tone: "needs", title: "Needs you", why: waiting === 1 ? "One part is finished and waits for your OK." : `${waiting} parts are finished and wait for your OK.` }
  }
  if (stage === 4 || stage === 5) {
    return d.access.acceptor
      ? { tone: "needs", title: "Needs you", why: "It is ready to try on the test site. Look it over, then sign off when you are happy." }
      : { tone: "ontrack", title: "On track", why: "It is ready to try on the test site and waits for sign-off." }
  }
  if (stage === allDone) return { tone: "ontrack", title: "On track", why: "This work is live. Nothing is waiting on you." }
  if (stage === 0) return { tone: "ontrack", title: "On track", why: "We are still agreeing what you want. Nothing is built yet." }
  if (stage === 1) return { tone: "ontrack", title: "On track", why: "The plan is confirmed. Building starts when you press Build it." }
  return { tone: "ontrack", title: "On track", why: d.now || `${d.outcomes.tasksReady} of ${d.outcomes.tasksTotal} planned tasks are finished.` }
}

export type NextMilestone = { name: string; done: number; total: number; etaDays: number | null }

const day = 86400

/** The first milestone that is not finished, and how long it takes at the pace the project has kept so far. */
export function nextMilestone(d: Pick<ProjectPage, "milestones" | "started" | "tasksReady">, now: number): NextMilestone | null {
  const open = [...d.milestones].filter((m: MilestoneStat) => m.tasksDone < m.tasksTotal).sort((a, b) => a.sprint - b.sprint)[0]
  if (!open) return null
  const days = (now - d.started) / day
  const pace = d.tasksReady / days
  const etaDays = d.tasksReady >= 2 && days >= 1 && pace > 0 ? Math.max(1, Math.ceil((open.tasksTotal - open.tasksDone) / pace)) : null
  return { name: open.name, done: open.tasksDone, total: open.tasksTotal, etaDays }
}

export type SpendForecast = { spent: number; expected: number; perTask: number }

/**
 * What the planned scope is likely to cost in all, from the cost of each task finished so far. With work whose cost was
 * never reported the per-task figure would be too low, so there is no forecast then.
 */
export function spendForecast(spend: Spend, tasksReady: number, tasksTotal: number, allCostsKnown: boolean): SpendForecast | null {
  if (!allCostsKnown || tasksReady <= 0 || tasksTotal < tasksReady || spend.usd <= 0) return null
  const perTask = spend.usd / tasksReady
  return { spent: spend.usd, expected: perTask * tasksTotal, perTask }
}

export type DeliveryPoint = { date: string; started: number; delivered: number }

function isoDay(ts: number): string {
  return new Date(ts * 1000).toISOString().slice(0, 10)
}

/** Running totals of conversations started and conversations delivered, one point per day that anything happened, plus today. */
export function deliverySeries(started: number[], delivered: number[], now: number): DeliveryPoint[] {
  const days = new Map<string, { started: number; delivered: number }>()
  const bump = (ts: number, key: "started" | "delivered") => {
    if (ts <= 0) return
    const k = isoDay(ts)
    const cur = days.get(k) ?? { started: 0, delivered: 0 }
    cur[key]++
    days.set(k, cur)
  }
  started.forEach((ts) => bump(ts, "started"))
  delivered.forEach((ts) => bump(ts, "delivered"))
  if (days.size === 0) return []
  const today = isoDay(now)
  if (!days.has(today)) days.set(today, { started: 0, delivered: 0 })
  let s = 0
  let dl = 0
  return [...days.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([date, v]) => {
      s += v.started
      dl += v.delivered
      return { date, started: s, delivered: dl }
    })
}

export type StepPoint = { date: string; steps: number }

/** Running total of work steps finished, one point per day that a step ended, plus today. */
export function stepSeries(endedMs: (number | null)[], nowMs: number): StepPoint[] {
  const perDay: Record<string, number> = {}
  for (const ms of endedMs) {
    if (ms === null || ms <= 0) continue
    const k = isoDay(ms / 1000)
    perDay[k] = (perDay[k] ?? 0) + 1
  }
  const keys = Object.keys(perDay)
  if (keys.length === 0) return []
  const today = isoDay(nowMs / 1000)
  if (!(today in perDay)) perDay[today] = 0
  let total = 0
  return Object.keys(perDay)
    .sort()
    .map((date) => {
      total += perDay[date]!
      return { date, steps: total }
    })
}
