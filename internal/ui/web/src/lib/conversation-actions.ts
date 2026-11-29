import { useCallback, useMemo } from "react"
import { useLocation, useNavigate } from "react-router"

import { ApiError, api } from "@/api/client"
import { toast } from "@/components/optics/sonner"
import { invalidateCache } from "@/lib/cache"
import { fetchHome } from "@/lib/home"
import { parseNavPath } from "@/lib/nav-context"

export type ConversationActions = {
  archive: (id: string, archived: boolean, product?: string) => Promise<boolean>
  stop: (id: string) => Promise<boolean>
  rename: (id: string, title: string) => Promise<boolean>
  pin: (id: string, pinned: boolean) => Promise<boolean>
  remove: (id: string, product?: string) => Promise<boolean>
  reload: () => Promise<void>
}

/** The row actions of a conversation list. Each one changes the real conversation, then refreshes the shared home index. */
export function useConversationActions(): ConversationActions {
  const navigate = useNavigate()
  const { pathname } = useLocation()

  const post = useCallback(async (path: string, form: Record<string, string>, success: string): Promise<boolean> => {
    try {
      const res = await api.post<{ notice?: string }>(path, form)
      invalidateCache()
      await fetchHome().catch(() => undefined)
      toast.success(res.notice || success)
      return true
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 401)) {
        toast.error(err instanceof Error ? err.message : "That did not go through. Try again.")
      }
      return false
    }
  }, [])

  const leave = useCallback(
    (id: string, product: string) => {
      const here = parseNavPath(pathname)
      if (here.kind === "conversation" && here.id === id) navigate(product ? `/p/${encodeURIComponent(product)}` : "/")
    },
    [navigate, pathname],
  )

  return useMemo(
    () => ({
      archive: async (id, archived, product = "") => {
        const ok = await post(`/api/c/${id}/archive`, { archived: archived ? "1" : "0" }, archived ? "Conversation archived." : "Conversation restored.")
        if (ok && archived) leave(id, product)
        return ok
      },
      stop: (id) => post(`/api/c/${id}/stop`, {}, "Stopped."),
      rename: (id, title) => post(`/api/c/${id}/rename`, { title }, title.trim() ? "Conversation renamed." : "Title reset to the automatic one."),
      pin: (id, pinned) => post(`/api/c/${id}/pin`, { pinned: pinned ? "1" : "0" }, pinned ? "Conversation pinned." : "Conversation unpinned."),
      remove: async (id, product = "") => {
        const ok = await post(`/api/c/${id}/delete`, {}, "Conversation deleted.")
        if (ok) leave(id, product)
        return ok
      },
      reload: async () => {
        invalidateCache()
        await fetchHome().catch(() => undefined)
      },
    }),
    [post, leave],
  )
}
