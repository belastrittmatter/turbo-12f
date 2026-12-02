import { useCallback, useEffect, useRef, useState } from "react"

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

/** How long a read may take before the next poll replaces it. A page that takes longer than its poll interval to answer
 * (a long conversation on a cold server) would otherwise never be seen: each poll cancelled the read the one before had
 * started, and the page stayed as it was until a read happened to be fast, then jumped over everything in between. */
const SLOW_READ_MS = 30_000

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
  const shown = data as { busy?: boolean; working?: boolean; building?: boolean; activity?: unknown; waitPaused?: boolean; trySite?: { busy?: boolean } } | null | undefined
  // A conversation that waited on a person past its limit changes only when someone acts, and acting refetches.
  // A test site being published is a job too: the page follows it until the site is live or refused.
  const busy = shown?.waitPaused !== true && (shown?.busy === true || shown?.working === true || shown?.building === true || Boolean(shown?.activity) || shown?.trySite?.busy === true)

  // While the factory works the page refetches every pollMs, but only while someone looks: a hidden or idle tab
  // skips its turns (each fetch reads the database, which then never sleeps) and refreshes once on return.
  useEffect(() => {
    if (!busy) return
    const poll = () => {
      if (reading.current !== null && Date.now() - reading.current < SLOW_READ_MS) return
      setTick((n) => n + 1)
    }
    return pollUnlessAway(poll, pollMs)
  }, [busy, loaded, pollMs])

  const refetch = useCallback(() => setTick((n) => n + 1), [])

  return { data, error: current?.error ?? null, loading: data === null && current === null, refetch }
}
