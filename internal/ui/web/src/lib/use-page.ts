import { useCallback, useEffect, useRef, useState } from "react"

import { api, ApiError } from "@/api/client"
import { pollUnlessAway } from "@/lib/away"
import { readCache, writeCache } from "@/lib/cache"

type Loaded<T> = { path: string; data: T | null; error: ApiError | null }

export type UsePageOptions<T> = {
  initial?: T | null
  load?: (signal: AbortSignal) => Promise<T>
  poll?: "busy" | "visible"
}

export type Page<T> = {
  data: T | null
  error: ApiError | null
  loading: boolean
  refetch: () => void
}

const SLOW_READ_MS = 30_000

type WorkSignals = { busy?: boolean; working?: boolean; building?: boolean; activity?: unknown; waitPaused?: boolean; trySite?: { busy?: boolean } }

const isWorkInProgress = (page: WorkSignals | null | undefined): boolean =>
  page?.waitPaused !== true && (page?.busy === true || page?.working === true || page?.building === true || Boolean(page?.activity) || page?.trySite?.busy === true)

export function usePage<T extends object>(path: string, pollMs = 5000, options?: UsePageOptions<T>): Page<T> {
  const [loaded, setLoaded] = useState<Loaded<T> | null>(null)
  const [tick, setTick] = useState(0)
  const reading = useRef<number | null>(null)
  const load = options?.load
  const useSwr = options?.initial === undefined && !load
  const initial = options?.initial !== undefined ? options.initial : useSwr ? readCache<T>(path) : null

  useEffect(() => {
    const ctl = new AbortController()
    reading.current = Date.now()
    const run = load ? load(ctl.signal) : api.get<T>(path, ctl.signal)
    run
      .then(
        (data) => {
          if (useSwr) writeCache(path, data)
          setLoaded({ path, data, error: null })
        },
        (err: unknown) => {
          if (ctl.signal.aborted) return
          const error = err instanceof ApiError ? err : new ApiError(0, "Something went wrong. Try again.")
          setLoaded((prev) => ({ path, data: prev?.path === path ? prev.data : null, error }))
        },
      )
      .finally(() => {
        if (!ctl.signal.aborted) reading.current = null
      })
    return () => {
      ctl.abort()
      reading.current = null
    }
  }, [path, tick, load, useSwr])

  const current = loaded?.path === path ? loaded : null
  const data = current?.data ?? initial
  const pollMode = options?.poll ?? "busy"
  const polling = pollMode === "visible" || isWorkInProgress(data as WorkSignals | null | undefined)

  useEffect(() => {
    if (!polling) return
    const poll = () => {
      const readInFlight = reading.current !== null && Date.now() - reading.current < SLOW_READ_MS
      if (readInFlight) return
      setTick((n) => n + 1)
    }
    if (pollMode === "visible") {
      let hidden = document.visibilityState === "hidden"
      const timer = setInterval(() => {
        if (document.visibilityState !== "hidden") poll()
      }, pollMs)
      const onVisibility = () => {
        if (document.visibilityState === "hidden") {
          hidden = true
          return
        }
        if (hidden) {
          hidden = false
          poll()
        }
      }
      document.addEventListener("visibilitychange", onVisibility)
      return () => {
        clearInterval(timer)
        document.removeEventListener("visibilitychange", onVisibility)
      }
    }
    return pollUnlessAway(poll, pollMs)
  }, [polling, pollMode, loaded, pollMs])

  const refetch = useCallback(() => setTick((n) => n + 1), [])

  return { data, error: current?.error ?? null, loading: data === null && current === null, refetch }
}
