import { useCallback, useEffect, useRef, useState } from "react"

import { api, ApiError } from "@/api/client"
import type { BoardPage } from "@/api/types"
import { isAway, onBack } from "@/lib/away"
import type { BoardSyncResult } from "@/lib/board"
import { projectApi } from "@/pages/project/shared"

/** How often the board syncs with GitHub while nothing is being worked on, and while a card's conversation is running or a ready card waits. */
export const syncEveryMs = 60_000
export const liveSyncEveryMs = 15_000
/** How often the board reads itself again: fast while a card is being worked on, so it advances in front of the person. */
export const liveEveryMs = 4_000
export const idleEveryMs = 20_000

/** What the last sync said about itself: warnings it returned, or why it failed. Empty when it came back clean. */
export type SyncOutcome = { warnings: string[]; failure: string }

const cleanSync: SyncOutcome = { warnings: [], failure: "" }

export function useBoard(project: string) {
  const [data, setData] = useState<BoardPage | null>(null)
  const [error, setError] = useState<ApiError | null>(null)
  const [syncing, setSyncing] = useState(false)
  const [lastSync, setLastSync] = useState<SyncOutcome>(cleanSync)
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
      if (alive.current) setLastSync(result.warnings.length > 0 ? { warnings: result.warnings, failure: "" } : cleanSync)
      await load()
      return result
    } catch (err) {
      if (alive.current) {
        const message = err instanceof ApiError ? err.message : "Something went wrong. Try again."
        setLastSync({ warnings: [], failure: message })
        if (err instanceof ApiError && data === null) setError(err)
      }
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
    setLastSync(cleanSync)
    void load().then(() => syncRef.current())
    return () => {
      alive.current = false
    }
  }, [project, load])

  const live = data?.columns.some((c) => c.cards.some((card) => card.run?.running === true)) ?? false
  /** The factory is moving: a conversation runs, or a card a person handed over waits to be collected. GitHub is asked often. */
  const busy = live || (data?.columns.some((c) => c.cards.some((card) => card.ready === true)) ?? false)

  useEffect(() => {
    const timer = setInterval(
      () => {
        if (!isAway()) void syncRef.current()
      },
      busy ? liveSyncEveryMs : syncEveryMs,
    )
    return () => clearInterval(timer)
  }, [busy, project])

  useEffect(() => {
    const read = () => {
      if (!isAway()) void load()
    }
    const timer = setInterval(read, live ? liveEveryMs : idleEveryMs)
    const stop = onBack(() => void syncRef.current())
    return () => {
      clearInterval(timer)
      stop()
    }
  }, [live, load])

  return { data, setData, error, load, sync, syncing, lastSync, live }
}
