import { useLocation } from "react-router"

import { useApp } from "@/lib/store"

export type ConversationDrill = "evidence" | "settings"

export type NavContext =
  | { kind: "home" }
  | { kind: "project"; product: string }
  | { kind: "conversation"; id: string; product: string; drill: ConversationDrill | null }

function decodeSegment(segment: string): string {
  try {
    return decodeURIComponent(segment)
  } catch {
    return segment
  }
}

/** Where a path sits in the app: the workspace home, inside one project, or inside one conversation. */
export function parseNavPath(pathname: string): { kind: "home" } | { kind: "project"; product: string } | { kind: "conversation"; id: string; drill: ConversationDrill | null } {
  const conv = /^\/(?:c|r)\/([^/]+)(?:\/([^/]+))?/.exec(pathname)
  if (conv?.[1]) {
    const drill = conv[2] === "evidence" || conv[2] === "settings" ? conv[2] : null
    return { kind: "conversation", id: decodeSegment(conv[1]), drill }
  }
  const project = /^\/p\/([^/]+)/.exec(pathname)
  if (project?.[1]) return { kind: "project", product: decodeSegment(project[1]) }
  return { kind: "home" }
}

export function useConversationProduct(id: string | null): string {
  const head = useApp((s) => (id ? s.heads[id] : undefined))
  const known = useApp((s) => (id ? s.home?.requests.find((r) => r.id === id) ?? s.home?.archivedRequests?.find((r) => r.id === id) : undefined))
  return head?.product || known?.product || ""
}

export function useNavContext(): NavContext {
  const { pathname } = useLocation()
  const parsed = parseNavPath(pathname)
  const product = useConversationProduct(parsed.kind === "conversation" ? parsed.id : null)
  if (parsed.kind === "conversation") return { ...parsed, product }
  return parsed
}
