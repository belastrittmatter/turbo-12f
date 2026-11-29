import type { Home, HomeRequest, InboxItem } from "@/api/types"
import { nowTone } from "@/components/status"
import { conversationPath } from "@/lib/request-tabs"
import { plainTitle } from "@/lib/text"

/** What waits on a person, most urgent first: something stuck, then a sign-off, a part to look at, open questions. */
export type NeedKind = "stuck" | "signoff" | "part" | "questions"

export type NeedRow = {
  id: string
  kind: NeedKind
  title: string
  project: string
  /** The reason in plain words. */
  why: string
  action: { label: string; to: string }
}

export type RunningRow = {
  id: string
  title: string
  project: string
  now: string
  done: number
  total: number
  /** The factory is working on it this moment, as opposed to being between steps. */
  working: boolean
}

export type FinishedRow = { id: string; title: string; project: string; updated: number }

export type HomeLists = { needs: NeedRow[]; running: RunningRow[]; finished: FinishedRow[] }

const rank: Record<NeedKind, number> = { stuck: 0, signoff: 1, part: 2, questions: 3 }

const projectOf = (r: HomeRequest) => r.project || r.draftProject || ""

function need(r: HomeRequest, kind: NeedKind, why: string): NeedRow {
  const id = r.id
  const action = {
    stuck: { label: "Review", to: conversationPath(id, "overview") },
    signoff: { label: "Review and sign off", to: conversationPath(id, "signoff") },
    part: { label: "Review", to: conversationPath(id, "overview") },
    questions: { label: "Answer questions", to: conversationPath(id, "") },
  }[kind]
  return { id, kind, title: plainTitle(r.title), project: projectOf(r), why, action }
}

/**
 * Sorts the conversations of the workspace into the three questions a person opens the app with. A conversation
 * appears once, in the most urgent list it belongs to.
 */
export function readHome(home: Pick<Home, "requests" | "inbox">): HomeLists {
  const asked = new Map<string, InboxItem>()
  for (const item of home.inbox) if (!asked.has(item.request)) asked.set(item.request, item)

  const needs: NeedRow[] = []
  const running: RunningRow[] = []
  const finished: FinishedRow[] = []
  const byUpdated = new Map<string, number>()

  for (const r of home.requests) {
    byUpdated.set(r.id, r.updated)
    const inbox = asked.get(r.id)
    const done = r.state.startsWith("done") || r.state === "release PR open"
    // The sentence the factory wrote is the freshest word on a conversation: it says "stuck" before the state does.
    if (r.state === "blocked" || (!done && nowTone(r.now) === "danger")) needs.push(need(r, "stuck", r.now))
    else if (inbox) needs.push(need(r, inbox.kind === "signoff" ? "signoff" : "part", inbox.what))
    else if (r.state === "asking" && !r.running) needs.push(need(r, "questions", "Open questions are waiting for your answers."))
    else if (done || nowTone(r.now) === "success")
      finished.push({
        id: r.id,
        title: plainTitle(r.title),
        project: projectOf(r),
        updated: r.updated,
      })
    else
      running.push({
        id: r.id,
        title: plainTitle(r.title),
        project: projectOf(r),
        now: r.now,
        done: r.tasksDone,
        total: r.tasksTotal,
        working: Boolean(r.running),
      })
  }

  const recent = (a: { id: string }, b: { id: string }) => (byUpdated.get(b.id) ?? 0) - (byUpdated.get(a.id) ?? 0)
  needs.sort((a, b) => rank[a.kind] - rank[b.kind] || recent(a, b))
  running.sort((a, b) => Number(b.working) - Number(a.working) || recent(a, b))
  finished.sort(recent)
  return { needs, running, finished }
}
