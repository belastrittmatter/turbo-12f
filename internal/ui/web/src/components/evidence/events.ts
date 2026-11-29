import type { EventRow } from "@/api/types"

/**
 * How much attention an event deserves: a problem, a retry, something between the factory and a person, a milestone, or plain detail.
 * Questions, answers and decisions are detail here: the Questions and Decisions tabs already tell them.
 */
export type Weight = "problem" | "retry" | "human" | "milestone" | "detail"

const weights: Record<string, Weight> = {
  problem: "problem",
  "request-blocked": "problem",
  "send-back": "retry",
  retried: "retry",
  input: "human",
  confirmed: "human",
  approval: "human",
  "lane-parked": "human",
  "uat-result": "human",
  "repo-name-confirmed": "human",
  "request-opened": "human",
  delivered: "milestone",
  merged: "milestone",
  "spec-written": "milestone",
}

export const weightOf = (e: Pick<EventRow, "type">): Weight => weights[e.type] ?? "detail"

const titles: Record<string, string> = {
  "request-opened": "Conversation opened",
  "repo-name-suggested": "Repository name suggested",
  "repo-name-confirmed": "Repository name confirmed",
  input: "A message from you",
  question: "The factory asked a question",
  answer: "A question was answered",
  decision: "A decision was recorded",
  "spec-written": "The plan was written down",
  confirmed: "The plan was confirmed",
  "project-bound": "Connected to the project",
  "task-added": "A part was added",
  "lane-opened": "A part was opened",
  "lane-done": "A part finished",
  "lane-parked": "A part is waiting for your OK",
  merged: "A part was joined to the test site",
  delivered: "The release was delivered",
  approval: "An approval was given",
  "policy-match": "A rule asked for a person's OK",
  "uat-result": "A manual test result was recorded",
  "request-blocked": "The work was blocked",
  problem: "A part got stuck",
  "send-back": "A result was sent back for a fix",
  retried: "A step was run again",
  session: "An agent session ended",
  "role-report": "A role filed its report",
  "step-started": "A step started",
  "step-done": "A step finished",
  "deslop-counted": "Tidy-up was counted",
}

/** What happened, in words. The server's own sentence wins; otherwise the event type is named in plain language. */
export function eventTitle(e: Pick<EventRow, "type" | "text">): string {
  if (e.text) return e.text
  return titles[e.type] ?? e.type.replace(/[._-]+/g, " ").replace(/^./, (c) => c.toUpperCase())
}

/** One `key=value` out of an event's detail line, where a value may hold spaces and runs until the next `key=`. */
export function detailValue(detail: string, key: string): string {
  const m = new RegExp(`(?:^|\\s)${key}=(.*?)(?=\\s[A-Za-z_]+=|$)`).exec(detail)
  return m?.[1]?.trim() ?? ""
}

const listMarker = /^-\s*\[[a-z-]+\]\s*/

/** The sentence under a notable event: why a part is blocked or stuck, what a message came from. */
export function eventNote(e: Pick<EventRow, "type" | "detail">): string {
  if (e.type === "problem" || e.type === "request-blocked") return detailValue(e.detail, "reason").replace(listMarker, "")
  if (e.type === "send-back") {
    const from = detailValue(e.detail, "from")
    return from ? `Found by ${from}.` : ""
  }
  if (e.type === "policy-match") return detailValue(e.detail, "why")
  return ""
}

const rank: Record<Weight, number> = { problem: 0, retry: 1, human: 2, milestone: 3, detail: 4 }

/** The events worth a person's time: problems, then retries, then what passed between the factory and people, then milestones; newest first within each. */
export function keyMoments(events: EventRow[]): EventRow[] {
  return events
    .filter((e) => weightOf(e) !== "detail")
    .sort((a, b) => rank[weightOf(a)] - rank[weightOf(b)] || b.seq - a.seq)
}

export const shortHash = (h: string | undefined): string => (h ? h.slice(0, 8) : "")
