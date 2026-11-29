export type PipState = "idle" | "run" | "pass" | "fail"
export type Phase = "ask" | "confirm" | "run" | "release"

export const STEPS = [
  { short: "Analyze", name: "Analyzer" },
  { short: "Engineer", name: "Engineer" },
  { short: "QC", name: "QC" },
  { short: "UI", name: "UI check" },
  { short: "Deslop", name: "Deslop" },
  { short: "Red team", name: "Red team" },
  { short: "Review", name: "Code review" },
] as const

const STEP_MS = 700
const FAIL_HOLD_MS = 900
const MERGE_AFTER_MS = 400

type LaneSpec = { id: string; name: string; start: number; failAt?: number }

const LANES: LaneSpec[] = [
  { id: "layout", name: "Shared layout", start: 6000 },
  { id: "filter", name: "Tag filter", start: 7400, failAt: 2 },
  { id: "picker", name: "Tag picker", start: 7600 },
]

type LaneEvent = { t: number; pip: number | null; state: PipState | "merged"; text: string }

function laneEvents(lane: LaneSpec): { events: LaneEvent[]; mergedAt: number } {
  const events: LaneEvent[] = []
  let t = lane.start
  let failed = false
  const run = (pip: number, text?: string) => {
    events.push({ t, pip, state: "run", text: text ?? `${STEPS[pip].name} is working` })
    t += STEP_MS
  }
  const pass = (pip: number, text?: string) => events.push({ t, pip, state: "pass", text: text ?? `${STEPS[pip].name} passed` })
  for (let i = 0; i < STEPS.length; i++) {
    run(i)
    if (lane.failAt === i && !failed) {
      failed = true
      events.push({ t, pip: i, state: "fail", text: `${STEPS[i].name} failed: a test is red. Fix attempt 1 of 3` })
      t += FAIL_HOLD_MS
      run(1, "Engineer fixes it in the same session")
      pass(1)
      run(i, `${STEPS[i].name} runs again`)
    }
    pass(i)
  }
  t += MERGE_AFTER_MS
  events.push({ t, pip: null, state: "merged", text: "Merged into staging" })
  return { events, mergedAt: t }
}

const built = LANES.map((l) => ({ ...l, ...laneEvents(l) }))

const releaseStart = Math.max(...built.map((b) => b.mergedAt)) + 900

export const T = {
  confirm: 3000,
  run: 5400,
  release: releaseStart,
  end: releaseStart + 8800,
  still: releaseStart + 7400,
}

export type AskState = { question: boolean; answered: boolean }
export type CheckState = { quotes: boolean; open: boolean; project: boolean; confirmed: boolean }
export type ReleaseState = { e2e: boolean; ui: boolean; security: boolean; waiting: boolean; signed: boolean; merged: boolean }

export type Frame = {
  phase: Phase
  ask: AskState
  checks: CheckState
  planned: boolean
  lanes: { id: string; name: string; pips: PipState[]; label: string; merged: boolean; started: boolean }[]
  release: ReleaseState
}

const R0 = T.release + 600
export const RELEASE_AT = {
  e2e: R0,
  ui: R0 + 600,
  security: R0 + 1200,
  waiting: R0 + 1900,
  signed: R0 + 5100,
  merged: R0 + 5800,
}

export function frameAt(t: number): Frame {
  const phase: Phase = t < T.confirm ? "ask" : t < T.run ? "confirm" : t < T.release ? "run" : "release"
  const lanes = built.map((b) => {
    const pips: PipState[] = STEPS.map(() => "idle")
    let label = "Waiting for the plan"
    let merged = false
    let started = false
    for (const e of b.events) {
      if (e.t > t) break
      started = true
      label = e.text
      if (e.state === "merged") merged = true
      else if (e.pip !== null) pips[e.pip] = e.state
    }
    return { id: b.id, name: b.name, pips, label, merged, started }
  })
  return {
    phase,
    ask: { question: t > 500, answered: t > 1900 },
    checks: { quotes: t > 3500, open: t > 4000, project: t > 4500, confirmed: t > 5000 },
    planned: t > T.run + 500,
    lanes,
    release: {
      e2e: t > RELEASE_AT.e2e,
      ui: t > RELEASE_AT.ui,
      security: t > RELEASE_AT.security,
      waiting: t > RELEASE_AT.waiting && t <= RELEASE_AT.signed,
      signed: t > RELEASE_AT.signed,
      merged: t > RELEASE_AT.merged,
    },
  }
}

export type LogEntry = { t: number; text: string }

const laneBy = (id: string) => built.find((b) => b.id === id)!
const filterFail = laneBy("filter").events.find((e) => e.state === "fail")!

export const LOG: LogEntry[] = [
  { t: 1900, text: "Context creator: one question answered" },
  { t: 5000, text: "Spec confirmed, project gate passed" },
  { t: T.run + 500, text: "Strategist planned 3 lanes" },
  { t: laneBy("layout").events.find((e) => e.pip === 1 && e.state === "pass")!.t, text: "Shared layout: Engineer passed" },
  { t: filterFail.t, text: "Tag filter: QC failed, back to Engineer" },
  { t: laneBy("layout").mergedAt, text: "Shared layout merged into staging" },
  { t: laneBy("picker").mergedAt, text: "Tag picker merged into staging" },
  { t: laneBy("filter").mergedAt, text: "Tag filter merged into staging" },
  { t: RELEASE_AT.security, text: "Release gate passed on staging" },
  { t: RELEASE_AT.signed, text: "A person signed off the release" },
  { t: RELEASE_AT.merged, text: "staging merged into main" },
].sort((a, b) => a.t - b.t)

export const PHASE_ORDER: Phase[] = ["ask", "confirm", "run", "release"]
