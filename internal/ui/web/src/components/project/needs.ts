import type { InboxItem, ProjectPage } from "@/api/types"
import { nowTone } from "@/components/status"

type Row = ProjectPage["requests"][number]

export const isFinished = (r: Pick<Row, "state">) => r.state.startsWith("done")

/** A conversation that stopped on its own and cannot go on without a person. */
export const isStopped = (r: Pick<Row, "state" | "now">) => !isFinished(r) && nowTone(r.now ?? "") === "danger"

export type Need =
  | { kind: "decision"; key: string; item: InboxItem }
  | { kind: "stopped"; key: string; request: Row }

/** What the person looking at this project has to act on: decisions first, then conversations that stopped. */
export function projectNeeds(d: Pick<ProjectPage, "inbox" | "requests">): Need[] {
  const asked = new Set(d.inbox.map((i) => i.request))
  return [
    ...d.inbox.map((item): Need => ({ kind: "decision", key: `${item.request}-${item.kind}-${item.lane}`, item })),
    ...d.requests.filter((r) => isStopped(r) && !asked.has(r.id)).map((request): Need => ({ kind: "stopped", key: `stopped-${request.id}`, request })),
  ]
}

/** Open conversations that are not already listed under "needs you". */
export function inProgress(d: Pick<ProjectPage, "inbox" | "requests">): Row[] {
  const listed = new Set(projectNeeds(d).map((n) => (n.kind === "decision" ? n.item.request : n.request.id)))
  return d.requests.filter((r) => !isFinished(r) && !listed.has(r.id)).sort((a, b) => b.updated - a.updated)
}
