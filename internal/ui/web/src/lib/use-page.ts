import { useCallback, useEffect, useState } from "react"

import { api, ApiError } from "@/api/client"
import { pollUnlessAway } from "@/lib/away"
import { readCache, writeCache } from "@/lib/cache"

type Loaded<T> = { path: string; data: T | null; error: ApiError | null }

export type UsePageOptions<T> = {
  initial?: T | null
  load?: (signal: AbortSignal) => Promise<T>
}

export type Page<T> = {
  data: T | null
  error: ApiError | null
  loading: boolean
  refetch: () => void
}

export function usePage<T extends object>(path: string, pollMs = 5000, options?: UsePageOptions<T>): Page<T> {
  const [loaded, setLoaded] = useState<Loaded<T> | null>(null)
  const [tick, setTick] = useState(0)
  const load = options?.load
  const useSwr = options?.initial === undefined && !load
  const initial = options?.initial !== undefined ? options.initial : useSwr ? readCache<T>(path) : null

  useEffect(() => {
    const ctl = new AbortController()
    const run = load ? load(ctl.signal) : api.get<T>(path, ctl.signal)
    run.then(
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
    return () => ctl.abort()
  }, [path, tick, load, useSwr])

  const current = loaded?.path === path ? loaded : null
  const data = current?.data ?? initial
  const shown = data as { busy?: boolean; working?: boolean; building?: boolean; activity?: unknown } | null | undefined
  const busy = shown?.busy === true || shown?.working === true || shown?.building === true || Boolean(shown?.activity)

  // While the factory works the page refetches every pollMs, but only while someone looks: a hidden or idle tab
  // skips its turns (each fetch reads the database, which then never sleeps) and refreshes once on return.
  useEffect(() => {
    if (!busy) return
    return pollUnlessAway(() => setTick((n) => n + 1), pollMs)
  }, [busy, loaded, pollMs])

  const refetch = useCallback(() => setTick((n) => n + 1), [])

  return { data, error: current?.error ?? null, loading: data === null && current === null, refetch }
}
