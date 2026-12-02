import type { Home, HomeRequest, InboxItem } from "@/api/types"
import { nowTone } from "@/components/status"
import { conversationPath } from "@/lib/request-tabs"
import { plainTitle } from "@/lib/text"

export type NeedKind = "stuck" | "signoff" | "part" | "key" | "questions"

export type NeedRow = {
  id: string
  kind: NeedKind
  title: string
  project: string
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
  working: boolean
}

export type FinishedRow = { id: string; title: string; project: string; updated: number }

export type PausedRow = FinishedRow & { now: string }

export type HomeLists = { needs: NeedRow[]; running: RunningRow[]; finished: FinishedRow[]; paused: PausedRow[] }

const rank: Record<NeedKind, number> = { stuck: 0, signoff: 1, part: 2, key: 3, questions: 4 }

const projectOf = (r: HomeRequest) => r.project || r.draftProject || ""

function need(r: HomeRequest, kind: NeedKind, why: string, link?: string): NeedRow {
  const id = r.id
  const action = {
    stuck: { label: "Review", to: conversationPath(id, "overview") },
    signoff: { label: "Review and sign off", to: conversationPath(id, "signoff") },
    part: { label: "Review", to: conversationPath(id, "overview") },
    key: { label: "Add key", to: link ?? conversationPath(id, "overview") },
    questions: { label: "Answer questions", to: conversationPath(id, "") },
  }[kind]
  return { id, kind, title: plainTitle(r.title), project: projectOf(r), why, action }
}

const isDone = (r: HomeRequest) => r.state.startsWith("done") || r.state === "release PR open"

export function needOf(r: HomeRequest, inbox: InboxItem | undefined): { kind: NeedKind; why: string; link?: string } | null {
  if (r.waitPaused) return null
  if (r.state === "blocked" || (!isDone(r) && nowTone(r.now) === "danger")) return { kind: "stuck", why: r.now }
  if (inbox?.kind === "key") return { kind: "key", why: inbox.what, ...(inbox.link ? { link: inbox.link } : {}) }
  if (inbox) return { kind: inbox.kind === "signoff" ? "signoff" : "part", why: inbox.what }
  if (r.state === "asking" && !r.running) return { kind: "questions", why: "Open questions are waiting for your answers." }
  return null
}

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
    if (waiting) needs.push(need(r, waiting.kind, waiting.why, waiting.link))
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

export type ProjectRow = {
  name: string
  loose: boolean
  needs: number
  running: number
  finished: number
  paused: number
  updated: number
  healthy: boolean
  diagnostic: string
}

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
