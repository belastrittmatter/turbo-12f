import { expect, test } from "vite-plus/test"

import type { HomeRequest, InboxItem } from "@/api/types"
import { buildSidebarModel } from "@/components/shell/sidebar-model"

const base = { now: "Discussing", state: "draft", tasksDone: 0, tasksTotal: 0, updated: 1, fullTitle: "", repository: undefined }
const req = (over: Partial<HomeRequest> & { id: string }): HomeRequest => ({ ...base, title: over.id, project: "", ...over })

const empty = { archivedRequests: [], heads: {}, seen: [], own: [], unassigned: [], hasTeam: false, inbox: [] }

test("a conversation with no project is a draft project named by the factory", () => {
  const m = buildSidebarModel({ ...empty, requests: [req({ id: "c-1", draftProject: "bakery-orders" }), req({ id: "c-2" })] })
  expect(m.drafts.map((d) => [d.name, d.conv.id])).toEqual([
    ["bakery-orders", "c-1"],
    ["new-project", "c-2"],
  ])
  expect(m.projects).toEqual([])
})

test("switching teams never carries another team's draft or its waiting count", () => {
  const requests = [req({ id: "alpha-draft", draftTeam: "alpha" }), req({ id: "beta-draft", draftTeam: "beta" }), req({ id: "personal-draft" })]
  const inbox: InboxItem[] = [{ request: "alpha-draft", title: "Alpha", what: "Waiting for your OK", kind: "signoff", lane: "" }]
  const view = (team?: string) => buildSidebarModel({ ...empty, requests, inbox, team, hasTeam: team !== undefined }).drafts
  expect(view("alpha").map((d) => [d.conv.id, d.needs])).toEqual([["alpha-draft", 1]])
  expect(view("beta").map((d) => [d.conv.id, d.needs])).toEqual([["beta-draft", 0]])
  expect(view().map((d) => d.conv.id)).toEqual(["personal-draft"])
})

test("once the project exists the conversation sits under it and the draft is gone", () => {
  const draft = buildSidebarModel({ ...empty, seen: ["shop"], own: ["shop"], requests: [req({ id: "c-1", draftProject: "shop" })] })
  expect(draft.drafts).toHaveLength(1)
  expect(draft.projects[0]?.convs).toEqual([])

  const confirmed = buildSidebarModel({ ...empty, seen: ["shop"], own: ["shop"], requests: [req({ id: "c-1", project: "shop" })] })
  expect(confirmed.drafts).toEqual([])
  expect(confirmed.projects[0]?.convs.map((c) => c.id)).toEqual(["c-1"])
})

test("the conversation's own page head moves it under a project before the home list catches up", () => {
  const head = { title: "t", fullTitle: "t", now: "Building", state: "building", project: "shop" }
  const m = buildSidebarModel({ ...empty, seen: ["shop"], own: ["shop"], heads: { "c-1": head }, requests: [req({ id: "c-1", draftProject: "shop" })] })
  expect(m.drafts).toEqual([])
  expect(m.projects[0]?.convs[0]?.now).toBe("Building")
})

test("what waits on a person comes first and is counted on its project", () => {
  const m = buildSidebarModel({
    ...empty,
    seen: ["shop"],
    own: ["shop"],
    requests: [req({ id: "c-1", project: "shop", updated: 9 }), req({ id: "c-2", project: "shop", updated: 1 }), req({ id: "c-3", project: "shop", pinned: true, updated: 5 })],
    inbox: [{ request: "c-2", title: "t", what: "Waiting for your OK", kind: "signoff", lane: "" }],
  })
  const shop = m.projects[0]
  expect(shop?.convs.map((c) => c.id)).toEqual(["c-2", "c-3", "c-1"])
  expect(shop?.needs).toBe(1)
  expect(shop?.convs[0]?.needs).toBe("Waiting for your OK")
})

test("projects outside the selected team follow the team's own and are marked loose", () => {
  const m = buildSidebarModel({ ...empty, hasTeam: true, seen: ["a", "b"], own: ["a"], unassigned: ["b"], requests: [] })
  expect(m.projects.map((p) => [p.name, p.loose])).toEqual([
    ["a", false],
    ["b", true],
  ])
})

test("a paused conversation is not counted as waiting on you, even with its inbox item still around", () => {
  const m = buildSidebarModel({
    ...empty,
    seen: ["shop"],
    own: ["shop"],
    requests: [req({ id: "c-1", project: "shop", state: "blocked", waitPaused: true }), req({ id: "c-2", project: "shop", state: "blocked" })],
    inbox: [{ request: "c-1", title: "t", what: "Waiting for your OK", kind: "signoff", lane: "" }],
  })
  const shop = m.projects[0]
  expect(shop?.needs).toBe(1)
  expect(shop?.convs.find((c) => c.id === "c-1")).toMatchObject({ needs: "", paused: true })
  expect(shop?.convs.find((c) => c.id === "c-2")?.paused).toBe(false)
})
