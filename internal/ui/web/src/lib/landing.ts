import { useCallback } from "react"

import type { HomeRequest } from "@/api/types"
import { conversationPath } from "@/lib/request-tabs"
import { useApp } from "@/lib/store"

/** What a conversation's stage is read from: the Ask stage is the one with nothing planned yet (as on the Overview page). */
export type Stage = Pick<HomeRequest, "state" | "tasksTotal">

/** A conversation still in its first stage: the factory is asking, nothing is planned. */
export function isNewConversation(r: Stage): boolean {
  return r.state === "asking" && r.tasksTotal === 0
}

/**
 * Where opening a conversation from elsewhere lands: the chat while it is new, the Overview once it is under way. A
 * conversation that is not known yet lands on the chat. Links that name a page (Sign-off, a section) keep their path.
 */
export function landingPath(id: string, r?: Stage): string {
  return conversationPath(id, r && !isNewConversation(r) ? "overview" : "")
}

const byId = new WeakMap<readonly HomeRequest[], Map<string, HomeRequest>>()

function find(list: readonly HomeRequest[] | undefined, id: string): HomeRequest | undefined {
  if (!list) return undefined
  let index = byId.get(list)
  if (!index) {
    index = new Map(list.map((r) => [r.id, r]))
    byId.set(list, index)
  }
  return index.get(id)
}

/** `landingPath` for any conversation id, read from the workspace list; the page's own, fresher stage wins once it has been opened. */
export function useLanding(): (id: string) => string {
  const requests = useApp((s) => s.home?.requests)
  const archived = useApp((s) => s.home?.archivedRequests)
  const heads = useApp((s) => s.heads)
  return useCallback(
    (id) => {
      const known = find(requests, id) ?? find(archived, id)
      const head = heads[id]
      return landingPath(id, known && { state: head?.state ?? known.state, tasksTotal: known.tasksTotal })
    },
    [requests, archived, heads],
  )
}
