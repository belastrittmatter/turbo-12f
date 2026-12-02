import type { OverviewPage, Task, TimelineSpan } from "@/api/types"

export const STUCK = "Stuck: needs you"
export const YOUR_OK = "Waiting for your OK"

const finishedStates: Record<string, true> = { "Ready to try on the test site": true, Live: true }
const movingStates: Record<string, true> = { "Being built": true, "Being checked": true, "Fixing a problem we found": true, "Fixing a problem on the live site": true }

export const isReady = (l: Pick<Task, "state">) => finishedStates[l.state] === true

export type SectorKey = "ask" | "confirm" | "run" | "release"

/** How the position marker looks: what the work is waiting on right now. */
export type Mood = "working" | "you" | "blocked" | "waiting"

export type Standing = "done" | "here" | "ahead"

export type Sector = {
  key: SectorKey
  label: string
  standing: Standing
  /** Only the sector the work stands in has a mood. */
  mood: Mood | null
  /** The status in one or two plain words, shown next to its icon so colour is never the only signal. */
  word: string
  /** The sector the work stands in while the conversation is paused. */
  paused: boolean
  /** A figure for the detailed view. */
  fact: string | null
}

/** What the conversation page knows about the first two sectors and the overview does not. */
export type AskFacts = { planReady: boolean; questions: number }

export type Need =
  | { kind: "ask"; questions: number | null }
  | { kind: "confirm" }
  | { kind: "failed"; message: string; retry: boolean }
  | { kind: "build" }
  | { kind: "signoff"; reason: string }

const bareExit = /^exit status \d+$/i

export type Reading = {
  sectors: Sector[]
  /** Index of the sector the work stands in; 4 once it is released. */
  here: number
  /** How far along the whole track the marker sits, 0 to 1. */
  position: number
  finished: boolean
  mood: Mood | "done"
  stuck: Task[]
  approvals: Task[]
  needs: Need[]
  ready: number
  total: number
  running: boolean
  /** The work waited on a person for longer than its limit: the track says "Paused" in a muted look, whatever the mood. */
  paused: boolean
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/**
 * The sectors Ask, Confirm, Run and Release, and where the conversation stands among them. `asked` holds the parts
 * that stopped to ask a person a question: they wait for an answer and are not stuck.
 */
export function readConversation(d: OverviewPage, ask: AskFacts | null, asked: ReadonlySet<string> = new Set()): Reading {
  const lanes = d.lanes
  const isAsking = (l: Task) => l.state === STUCK && l.resumable && asked.has(l.lane)
  const asking = lanes.filter(isAsking)
  const stuck = lanes.filter((l) => l.state === STUCK && !isAsking(l))
  const approvals = lanes.filter((l) => l.state === YOUR_OK)
  const total = lanes.length
  const ready = lanes.filter(isReady).length
  const running = d.busy || d.building || lanes.some((l) => movingStates[l.state] === true)
  const confirmed = d.state !== "asking" || total > 0
  const delivered = d.release.state === "delivered"
  const explained = bareExit.test(d.failed.trim()) && (asking.length > 0 || lanes.some((l) => l.state === STUCK && l.reason !== ""))
  const failed = explained ? "" : d.failed
  const problem = stuck.length > 0 || failed !== ""
  const allReady = total > 0 && ready === total
  const { acceptor, editor, run } = d.access

  let here: number
  if (!confirmed) here = ask?.planReady ? 1 : 0
  else if (delivered && !problem) here = 4
  else if (allReady && !problem) here = 3
  else here = 2

  const questions = ask?.questions ?? null
  const hereMood = (): Mood => {
    if (here === 0) return failed ? "blocked" : running ? "working" : editor ? "you" : "waiting"
    if (here === 1) return failed ? "blocked" : running ? "working" : acceptor ? "you" : "waiting"
    if (here === 2) {
      if (problem) return "blocked"
      if (asking.length > 0) return run ? "you" : "waiting"
      if (approvals.length > 0) return acceptor ? "you" : "waiting"
      if (running) return "working"
      return run && d.bound ? "you" : "waiting"
    }
    if (running) return "working"
    return acceptor ? "you" : "waiting"
  }

  const mood = here >= 4 ? null : hereMood()

  const words: Record<SectorKey, Record<Mood, string>> = {
    ask: {
      working: "Writing the brief",
      you: questions && questions > 0 ? `${plural(questions, "question", "questions")} for you` : "Waiting for you",
      blocked: "Stopped",
      waiting: "Waiting for someone else",
    },
    confirm: { working: "Setting up", you: "Waiting for you", blocked: "Stopped", waiting: "Waiting for someone else" },
    run: {
      working: total > 0 ? `Building · ${ready} of ${total}` : "Planning the work",
      you: asking.length > 0 ? `${plural(asking.length, "question", "questions")} for you` : approvals.length > 0 ? "Waiting for you" : "Ready to build",
      blocked: stuck.length > 0 ? `Stuck · ${plural(stuck.length, "part", "parts")}` : "Stopped",
      waiting: asking.length > 0 || approvals.length > 0 ? "Waiting for someone else" : "Waiting to start",
    },
    release: { working: "Releasing", you: "Ready for sign-off", blocked: "Stopped", waiting: "Waits for sign-off" },
  }
  const done: Record<SectorKey, string> = { ask: "Agreed", confirm: "Confirmed", run: total > 0 ? "All parts built" : "Done", release: "Released" }
  const ahead: Record<SectorKey, string> = { ask: "Not yet", confirm: "Not yet", run: "Not yet", release: d.release.state === "delivered" ? "Released before" : "Not yet" }
  const facts: Record<SectorKey, string | null> = {
    ask: null,
    confirm: null,
    run: null,
    release: d.release.standing && d.release.standing !== "waiting for sign-off" ? d.release.standing : null,
  }

  const meta: [SectorKey, string][] = [
    ["ask", "Ask"],
    ["confirm", "Confirm"],
    ["run", "Run"],
    ["release", "Release"],
  ]
  const sectors: Sector[] = meta.map(([key, label], i) => {
    const standing: Standing = i < here ? "done" : i === here ? "here" : "ahead"
    return {
      key,
      label,
      standing,
      mood: standing === "here" ? mood : null,
      paused: standing === "here" && d.waitPaused === true,
      word: standing === "done" ? done[key] : standing === "here" && d.waitPaused ? "Paused" : standing === "here" && mood ? words[key][mood] : ahead[key],
      fact: standing === "ahead" ? null : facts[key],
    }
  })

  const share = here === 2 && total > 0 ? Math.min(0.92, Math.max(0.08, ready / total)) : 0.5
  const position = here >= 4 ? 1 : (here + share) / 4

  const needs: Need[] = []
  if (failed) needs.push({ kind: "failed", message: failed, retry: here >= 2 && run && d.bound })
  if (here === 0 && mood === "you") needs.push({ kind: "ask", questions })
  if (here === 1 && mood === "you") needs.push({ kind: "confirm" })
  if (here === 2 && !problem && !running && run && d.bound && approvals.length === 0 && asking.length === 0) needs.push({ kind: "build" })
  if (here === 3 && mood === "you") needs.push({ kind: "signoff", reason: d.release.reasons[0] ?? "" })

  return { sectors, here, position, finished: here >= 4, mood: here >= 4 ? "done" : mood!, paused: d.waitPaused === true && here < 4, stuck, approvals, needs, ready, total, running }
}

/**
 * About how long the parts still to finish will take, at the pace the finished ones kept. Only offered once two parts
 * are done and the answer is between a minute and two days; before that there is no honest number.
 */
export function etaSeconds(spans: TimelineSpan[], ready: number, total: number, nowMs: number): number | null {
  if (ready < 2 || ready >= total) return null
  const starts = spans.filter((s) => s.lane !== "").map((s) => s.startMs)
  if (starts.length === 0) return null
  const elapsed = (nowMs - Math.min(...starts)) / 1000
  const eta = (elapsed / ready) * (total - ready)
  return Number.isFinite(eta) && eta >= 60 && eta <= 172800 ? eta : null
}
