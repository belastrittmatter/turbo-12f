import type { DecisionsPage, EventRow, Lane, QuestionEntry } from "@/api/types"
import { stateInfo } from "@/components/status"
import { formatDuration, formatTime, formatUsd } from "@/lib/format"

/** What the headline asks of the reader: nothing, a person's attention, a failed gate, or a finished piece of work. */
export type Attention = "none" | "needs-you" | "failed" | "finished"

export type Headline = { headline: string; sub?: string; attention: Attention }

export const count = (n: number, one: string, many = `${one}s`): string => `${n.toLocaleString("en-US")} ${n === 1 ? one : many}`

export type Decision = DecisionsPage["decisions"][number]

// ── Questions ───────────────────────────────────────────────────────────────

export type QuestionGroup = "open" | "own-words" | "answered" | "decided"

export const questionGroup = (q: QuestionEntry): QuestionGroup =>
  q.status === "open" ? "open" : q.status === "decided" ? "decided" : q.status === "replied" ? "own-words" : "answered"

const questionRank: Record<QuestionGroup, number> = { open: 0, "own-words": 1, answered: 2, decided: 3 }

/** Open first, then the ones answered in the person's own words, then the rest; the order they were asked in is kept within a group. */
export function questionsByUrgency(qs: QuestionEntry[]): { q: QuestionEntry; n: number }[] {
  return qs.map((q, i) => ({ q, n: i + 1 })).sort((a, b) => questionRank[questionGroup(a.q)] - questionRank[questionGroup(b.q)] || a.n - b.n)
}

export function questionsHeadline(qs: QuestionEntry[]): Headline {
  const by = { open: 0, "own-words": 0, answered: 0, decided: 0 } satisfies Record<QuestionGroup, number>
  for (const q of qs) by[questionGroup(q)]++
  const answered = by.answered + by["own-words"]
  if (qs.length === 0) return { headline: "The factory has not asked anything", sub: "Questions and your answers are kept here when it does.", attention: "none" }
  if (by.open > 0) {
    return {
      headline: `${count(by.open, "question")} waiting for you`,
      sub: answered > 0 ? `${answered.toLocaleString("en-US")} already answered.` : "Answer in the conversation so the work can go on.",
      attention: "needs-you",
    }
  }
  const parts = [`${count(answered, "question")} answered`]
  if (by["own-words"] > 0) parts.push(`${by["own-words"].toLocaleString("en-US")} in your own words`)
  if (by.decided > 0) parts.push(`${by.decided.toLocaleString("en-US")} left to the factory`)
  return { headline: answered === 0 ? `${count(by.decided, "question")} left to the factory` : parts.join(", "), attention: "none" }
}

// ── Decisions ───────────────────────────────────────────────────────────────

export type DecisionKind = "for-you" | "by-you" | "team"

export const decisionKind = (d: Pick<Decision, "decidedForYou" | "by">): DecisionKind => (d.decidedForYou ? "for-you" : d.by.startsWith("person:") ? "by-you" : "team")

export function decisionCounts(ds: Decision[]) {
  const c = { "for-you": 0, "by-you": 0, team: 0, changeable: 0 }
  for (const d of ds) {
    c[decisionKind(d)]++
    if (d.changeable) c.changeable++
  }
  return c
}

export function decisionsHeadline(ds: Decision[]): Headline {
  const c = decisionCounts(ds)
  const sub = c.changeable > 0 ? `${count(c.changeable, "choice")} can still be changed.` : undefined
  if (c["for-you"] > 0) {
    const mine = c["by-you"] > 0 ? `; you made ${c["by-you"].toLocaleString("en-US")}` : ""
    return { headline: `The factory made ${count(c["for-you"], "choice")} for you${mine}`, sub, attention: "none" }
  }
  if (c["by-you"] > 0) return { headline: `You made ${count(c["by-you"], "decision")}`, attention: "none" }
  if (c.team > 0) return { headline: `${count(c.team, "decision")} made along the way`, sub: "The factory's own roles made them. None was left to you.", attention: "none" }
  return { headline: "No decisions yet", sub: "When something is chosen for you, it is kept here with the reason.", attention: "none" }
}

/** Changeable choices made for you first, then the other choices made for you, then yours. Team decisions are not for the short list. */
export function decisionsForShortList(ds: Decision[]): Decision[] {
  const rank = (d: Decision) => (decisionKind(d) === "for-you" ? (d.changeable ? 0 : 1) : decisionKind(d) === "by-you" ? 2 : 3)
  return ds
    .map((d, i) => ({ d, i }))
    .filter(({ d }) => decisionKind(d) !== "team")
    .sort((a, b) => rank(a.d) - rank(b.d) || a.i - b.i)
    .map(({ d }) => d)
}

/** "person:ann@example.com" is a person, "factory:analyzer" a role of the factory, anything else (the observer) is named as it is. */
export function decider(by: string): { kind: "person" | "role" | "other"; name: string } {
  if (by.startsWith("person:")) return { kind: "person", name: by.slice("person:".length) }
  if (by.startsWith("factory:")) return { kind: "role", name: by.slice("factory:".length) }
  if (by === "factory") return { kind: "other", name: "the factory" }
  return { kind: "other", name: by }
}

// ── Plan ────────────────────────────────────────────────────────────────────

const stateWord: Record<string, string> = {
  "Stuck: needs you": "stuck",
  "Waiting for your OK": "waiting for your OK",
  "Fixing a problem we found": "being fixed",
  "Fixing a problem on the live site": "being fixed",
  "Being checked": "being checked",
  "Being built": "being built",
  "Waiting its turn": "waiting",
  "Ready to try on the test site": "ready",
  Live: "live",
  "Live but undone while we fix a problem": "rolled back",
  "Held back": "held back",
}

export function planHeadline(lanes: Pick<Lane, "state">[], confirmed: boolean): Headline {
  if (lanes.length === 0) {
    return confirmed
      ? { headline: "The plan is confirmed", sub: "The work has not been split into parts yet.", attention: "none" }
      : { headline: "The plan is a draft", sub: "It needs your OK before any work starts.", attention: "needs-you" }
  }
  const by = new Map<string, number>()
  for (const l of lanes) by.set(l.state, (by.get(l.state) ?? 0) + 1)
  const groups = [...by.entries()].sort((a, b) => stateInfo(a[0]).rank - stateInfo(b[0]).rank)
  const stuck = by.get("Stuck: needs you") ?? 0
  const waiting = by.get("Waiting for your OK") ?? 0
  const done = lanes.every((l) => stateInfo(l.state).tone === "success")
  const only = groups.length === 1 ? groups[0]?.[0] : undefined
  const headline =
    only !== undefined
      ? `${count(lanes.length, "part")}, all ${stateWord[only] ?? only.toLowerCase()}`
      : `${count(lanes.length, "part")}: ${groups.map(([s, n]) => `${n.toLocaleString("en-US")} ${stateWord[s] ?? s.toLowerCase()}`).join(", ")}`
  const sub = stuck > 0 ? `${count(stuck, "part")} can't go on without you.` : waiting > 0 ? `${count(waiting, "part")} wait for your OK.` : confirmed ? undefined : "The plan is not confirmed yet."
  return { headline, sub, attention: stuck > 0 ? "failed" : waiting > 0 || !confirmed ? "needs-you" : done ? "finished" : "none" }
}

// ── Factory ─────────────────────────────────────────────────────────────────

export function factoryHeadline(f: { roles: number; retries: number; stuck: number; seconds: number; usd: number; ran: boolean }): Headline {
  if (!f.ran) return { headline: "Nothing has run yet", sub: "Each role's work shows up here once the factory starts.", attention: "none" }
  const retries = f.retries === 0 ? "no retries" : count(f.retries, "retry", "retries")
  const spent = `${formatUsd(f.usd)} spent over ${formatDuration(f.seconds)} of work.`
  return {
    headline: `${count(f.roles, "role")} ran, ${retries}`,
    sub: f.stuck > 0 ? `${count(f.stuck, "part")} can't go on without you. ${spent}` : spent,
    attention: f.stuck > 0 ? "failed" : "none",
  }
}

// ── Logs ────────────────────────────────────────────────────────────────────

export function logsHeadline(events: EventRow[], problems: number): Headline {
  if (events.length === 0) return { headline: "Nothing has been logged yet", attention: "none" }
  const first = events[0]?.ts ?? 0
  const last = events[events.length - 1]?.ts ?? first
  return {
    headline: `${count(events.length, "event")}, ${problems === 0 ? "no problems" : count(problems, "problem")}`,
    sub: `From ${formatTime(first)} to ${formatTime(last)}.`,
    attention: "none",
  }
}
