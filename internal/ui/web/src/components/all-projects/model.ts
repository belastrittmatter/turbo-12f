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

/** A conversation that waited on a person for longer than its limit; `now` is the one line it says. */
export type PausedRow = FinishedRow & { now: string }

export type HomeLists = { needs: NeedRow[]; running: RunningRow[]; finished: FinishedRow[]; paused: PausedRow[] }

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

const isDone = (r: HomeRequest) => r.state.startsWith("done") || r.state === "release PR open"

/** What a conversation waits on a person for, if anything. One rule for the lists, the project counts and the sidebar. */
export function needOf(r: HomeRequest, inbox: InboxItem | undefined): { kind: NeedKind; why: string } | null {
  // A conversation that waited past its limit waits on nobody until someone acts on it: the server also leaves it out of the inbox.
  if (r.waitPaused) return null
  // The sentence the factory wrote is the freshest word on a conversation: it says "stuck" before the state does.
  if (r.state === "blocked" || (!isDone(r) && nowTone(r.now) === "danger")) return { kind: "stuck", why: r.now }
  if (inbox) return { kind: inbox.kind === "signoff" ? "signoff" : "part", why: inbox.what }
  if (r.state === "asking" && !r.running) return { kind: "questions", why: "Open questions are waiting for your answers." }
  return null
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
  const paused: PausedRow[] = []
  const byUpdated = new Map<string, number>()

  for (const r of home.requests) {
    byUpdated.set(r.id, r.updated)
    const waiting = needOf(r, asked.get(r.id))
    if (waiting) needs.push(need(r, waiting.kind, waiting.why))
    else if (isDone(r) || nowTone(r.now) === "success")
      finished.push({
        id: r.id,
        title: plainTitle(r.title),
        project: projectOf(r),
        updated: r.updated,
      })
    else if (r.waitPaused) paused.push({ id: r.id, title: plainTitle(r.title), project: projectOf(r), updated: r.updated, now: r.now })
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
  paused.sort(recent)
  return { needs, running, finished, paused }
}

/** One project and where it stands, in numbers a person can act on. */
export type ProjectRow = {
  name: string
  /** A project outside the selected team. */
  loose: boolean
  needs: number
  running: number
  finished: number
  /** Conversations that waited on a person for longer than their limit. */
  paused: number
  /** The latest activity in any of its conversations; 0 when it has none. */
  updated: number
  /** The factory cannot reach the repository. */
  healthy: boolean
  diagnostic: string
}

/**
 * The status of each project from its conversations: what waits on a person, what is being worked on, what is done.
 * Projects that need people come first, then the busy ones, then the most recently touched.
 */
export function readProjectRows(lists: HomeLists, home: Pick<Home, "requests" | "projectStats">, projects: readonly { name: string; loose: boolean }[]): ProjectRow[] {
  const count = <T extends { project: string }>(rows: T[]) => {
    const by = new Map<string, number>()
    for (const row of rows) by.set(row.project, (by.get(row.project) ?? 0) + 1)
    return by
  }
  const needs = count(lists.needs)
  const running = count(lists.running)
  const finished = count(lists.finished)
  const paused = count(lists.paused)
  const updated = new Map<string, number>()
  for (const r of home.requests) if (r.project) updated.set(r.project, Math.max(updated.get(r.project) ?? 0, r.updated))
  const stats = new Map(home.projectStats.map((s) => [s.name, s]))

  return projects
    .map(({ name, loose }): ProjectRow => ({
      name,
      loose,
      needs: needs.get(name) ?? 0,
      running: running.get(name) ?? 0,
      finished: finished.get(name) ?? 0,
      paused: paused.get(name) ?? 0,
      updated: updated.get(name) ?? 0,
      healthy: stats.get(name)?.healthy ?? true,
      diagnostic: stats.get(name)?.diagnostic ?? "",
    }))
    .sort((a, b) => Number(a.loose) - Number(b.loose) || b.needs - a.needs || b.running - a.running || b.updated - a.updated || a.name.localeCompare(b.name))
}
