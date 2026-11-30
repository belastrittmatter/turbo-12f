import { useCallback, useEffect, useRef, useState } from "react"

import { api, ApiError } from "@/api/client"
import type { BoardPage } from "@/api/types"
import type { BoardSyncResult } from "@/lib/board"
import { projectApi } from "@/pages/project/shared"

export const syncEveryMs = 60_000
/** How often the board reads itself again: fast while a card is being worked on, so it advances in front of the person. */
export const liveEveryMs = 4_000
export const idleEveryMs = 20_000

export function useBoard(project: string) {
  const [data, setData] = useState<BoardPage | null>(null)
  const [error, setError] = useState<ApiError | null>(null)
  const [syncing, setSyncing] = useState(false)
  const alive = useRef(true)

  const load = useCallback(async () => {
    try {
      const page = await api.get<BoardPage>(projectApi(project, "board"))
      if (!alive.current) return
      setData(page)
      setError(null)
    } catch (err) {
      if (!alive.current) return
      setError(err instanceof ApiError ? err : new ApiError(0, "Something went wrong. Try again."))
    }
  }, [project])

  const sync = useCallback(async (): Promise<BoardSyncResult | null> => {
    setSyncing(true)
    try {
      const result = await api.post<BoardSyncResult>(projectApi(project, "board/sync"))
      await load()
      return result
    } catch (err) {
      if (alive.current && err instanceof ApiError && data === null) setError(err)
      return null
    } finally {
      if (alive.current) setSyncing(false)
    }
  }, [project, load, data])

  const syncRef = useRef(sync)
  useEffect(() => {
    syncRef.current = sync
  })

  useEffect(() => {
    alive.current = true
    setData(null)
    setError(null)
    void load().then(() => syncRef.current())
    const timer = setInterval(() => {
      if (document.visibilityState === "visible") void syncRef.current()
    }, syncEveryMs)
    return () => {
      alive.current = false
      clearInterval(timer)
    }
  }, [project, load])

  const live = data?.columns.some((c) => c.cards.some((card) => card.run?.running === true)) ?? false
  useEffect(() => {
    const read = () => {
      if (document.visibilityState === "visible") void load()
    }
    const timer = setInterval(read, live ? liveEveryMs : idleEveryMs)
    document.addEventListener("visibilitychange", read)
    return () => {
      clearInterval(timer)
      document.removeEventListener("visibilitychange", read)
    }
  }, [live, load])

  return { data, setData, error, load, sync, syncing, live }
}
