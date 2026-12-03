import { useMemo } from "react"

import type { HomeRequest, InboxItem } from "@/api/types"
import { needOf } from "@/components/all-projects/model"
import { useApp, type RequestHead } from "@/lib/store"
import { useTeamScope } from "@/lib/team-scope"

export type SidebarConv = {
  id: string
  title: string
  now: string
  updated: number
  running: boolean
  pinned: boolean
  needs: string
  paused: boolean
}

export type ProjectEntry = {
  kind: "project"
  name: string
  loose: boolean
  convs: SidebarConv[]
  archived: HomeRequest[]
  needs: number
}

export type DraftEntry = {
  kind: "draft"
  name: string
  conv: SidebarConv
  convs: SidebarConv[]
  archived: HomeRequest[]
  needs: number
}

export type Scope = ProjectEntry | DraftEntry

export type SidebarModel = { drafts: DraftEntry[]; projects: ProjectEntry[] }

export const FALLBACK_DRAFT_NAME = "new-project"

type Inputs = {
  requests: readonly HomeRequest[]
  archivedRequests: readonly HomeRequest[]
  heads: Readonly<Record<string, RequestHead>>
  seen: readonly string[]
  own: readonly string[]
  unassigned: readonly string[]
  hasTeam: boolean
  team?: string
  inbox: readonly InboxItem[]
}

function byUrgency(a: SidebarConv, b: SidebarConv): number {
  return Number(Boolean(b.needs)) - Number(Boolean(a.needs)) || Number(b.pinned) - Number(a.pinned) || b.updated - a.updated
}

export function buildSidebarModel(input: Inputs): SidebarModel {
  const wants = new Map<string, InboxItem>()
  for (const item of input.inbox) if (!wants.has(item.request)) wants.set(item.request, item)

  const byProject = new Map<string, SidebarConv[]>()
  const drafts: DraftEntry[] = []
  for (const r of input.requests) {
    const head = input.heads[r.id]
    const project = head?.project && input.seen.includes(head.project) ? head.project : r.project || ""
    if (!project && r.draftTeam !== input.team) continue
    const conv: SidebarConv = {
      id: r.id,
      title: head?.title || r.title,
      now: r.waitPaused ? r.now : (head?.now ?? r.now),
      updated: r.updated,
      running: Boolean(r.running),
      pinned: Boolean(r.pinned),
      needs: needOf(r, wants.get(r.id))?.why ?? "",
      paused: Boolean(r.waitPaused),
    }
    if (project) {
      const list = byProject.get(project) ?? []
      list.push(conv)
      byProject.set(project, list)
    } else {
      drafts.push({ kind: "draft", name: r.draftProject || FALLBACK_DRAFT_NAME, conv, convs: [conv], archived: [], needs: conv.needs ? 1 : 0 })
    }
  }
  drafts.sort((a, b) => b.conv.updated - a.conv.updated)

  const archived = new Map<string, HomeRequest[]>()
  for (const r of input.archivedRequests) {
    if (!r.project) continue
    const list = archived.get(r.project) ?? []
    list.push(r)
    archived.set(r.project, list)
  }

  const names = [...input.own.map((name) => ({ name, loose: false })), ...input.unassigned.map((name) => ({ name, loose: input.hasTeam }))]
  const projects = names.map(({ name, loose }): ProjectEntry => {
    const convs = (byProject.get(name) ?? []).sort(byUrgency)
    return { kind: "project", name, loose, convs, archived: archived.get(name) ?? [], needs: convs.filter((c) => c.needs).length }
  })
  return { drafts, projects }
}

export function useSidebarModel(include = ""): SidebarModel {
  const home = useApp((s) => s.home)
  const heads = useApp((s) => s.heads)
  const seen = useApp((s) => s.seen)
  const { own, unassigned, current } = useTeamScope()
  return useMemo(
    () =>
      buildSidebarModel({
        requests: home?.requests ?? [],
        archivedRequests: home?.archivedRequests ?? [],
        heads,
        seen,
        own: include && !own.includes(include) && !unassigned.includes(include) ? [...own, include] : own,
        unassigned,
        hasTeam: current !== null,
        team: current?.slug,
        inbox: home?.inbox ?? [],
      }),
    [home?.requests, home?.archivedRequests, home?.inbox, heads, seen, own, unassigned, current, include],
  )
}
