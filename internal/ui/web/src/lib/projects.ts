import { useEffect } from "react"

import { api } from "@/api/client"
import { subscribeObserver } from "@/api/observer"
import type { ProjectsPage } from "@/api/types"
import { fetchHome } from "@/lib/home"
import { nextSeenSeq, useApp } from "@/lib/store"

export const PROJECTS_POLL_MS = 15_000

let active: AbortController | null = null

useApp.subscribe((state, prev) => {
  if (state.homeEpoch !== prev.homeEpoch) {
    active?.abort()
    active = null
  }
})

export async function refreshProjects(opts?: { syncHome?: boolean }): Promise<string[]> {
  if (document.visibilityState === "hidden") return useApp.getState().seen
  active?.abort()
  const ctl = new AbortController()
  active = ctl
  const epoch = useApp.getState().homeEpoch
  const seq = nextSeenSeq()
  try {
    const data = await api.get<ProjectsPage>("/api/projects", ctl.signal)
    if (!ctl.signal.aborted && Array.isArray(data?.seen) && data.seen.every((p) => typeof p === "string")) {
      useApp.getState().setSeen(data.seen, epoch, seq)
      if (opts?.syncHome) {
        void fetchHome().catch(() => undefined)
      }
    }
  } catch {
    return useApp.getState().seen
  } finally {
    if (active === ctl) active = null
  }
  return useApp.getState().seen
}

export function ProjectSync() {
  const homeEpoch = useApp((s) => s.homeEpoch)

  useEffect(() => {
    let known: Set<string> | null = null
    const stopObserver = subscribeObserver((snap) => {
      const log = snap.data?.log
      if (!log) return
      const keys = new Set(log.filter((e) => e.kind === "confirm" && e.result === "done").map((e) => `${e.at}|${e.request}`))
      const prev = known
      known = keys
      if (prev !== null && [...keys].some((k) => !prev.has(k))) {
        void refreshProjects()
      }
    })

    const stopHeads = useApp.subscribe((state, prev) => {
      if (state.heads === prev.heads) return
      for (const [id, head] of Object.entries(state.heads)) {
        if (!head.project || state.seen.includes(head.project)) continue
        const prior = prev.heads[id]
        if (prior?.project !== head.project || prior?.state !== head.state) {
          void refreshProjects()
          return
        }
      }
    })

    const onVisibility = () => {
      if (document.visibilityState === "visible") void refreshProjects()
    }
    document.addEventListener("visibilitychange", onVisibility)

    const timer = setInterval(() => {
      if (document.visibilityState !== "hidden") void refreshProjects()
    }, PROJECTS_POLL_MS)

    return () => {
      stopObserver()
      stopHeads()
      document.removeEventListener("visibilitychange", onVisibility)
      clearInterval(timer)
    }
  }, [homeEpoch])

  return null
}
