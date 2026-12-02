import { useCallback, useSyncExternalStore } from "react"

import { api, ApiError } from "@/api/client"
import { isAway, onBack } from "@/lib/away"
import { readCache, writeCache } from "@/lib/cache"

export type Live<T> = { data: T | null; error: ApiError | null }

type Feed = {
  snap: Live<unknown>
  subs: Set<() => void>
  ms: number
  timer: ReturnType<typeof setTimeout> | undefined
  ctl: AbortController | undefined
}

const feeds = new Map<string, Feed>()
const empty: Live<never> = { data: null, error: null }
const fallbackSnaps = new Map<string, Live<unknown>>()

function cachedSnap(path: string): Live<unknown> {
  const cached = readCache<unknown>(path)
  if (cached === null) {
    fallbackSnaps.delete(path)
    return empty
  }
  const prev = fallbackSnaps.get(path)
  if (prev && prev.data === cached) return prev
  const next: Live<unknown> = { data: cached, error: null }
  fallbackSnaps.set(path, next)
  return next
}

function publish(feed: Feed, snap: Live<unknown>) {
  feed.snap = snap
  for (const notify of feed.subs) notify()
}

function schedule(path: string, feed: Feed) {
  clearTimeout(feed.timer)
  if (feed.ms <= 0) return
  feed.timer = setTimeout(() => load(path, feed), feed.ms)
}

function load(path: string, feed: Feed) {
  clearTimeout(feed.timer)
  feed.ctl?.abort()
  if (isAway()) return
  const ctl = new AbortController()
  feed.ctl = ctl
  api.get<unknown>(path, ctl.signal).then(
    (data) => {
      if (ctl.signal.aborted) return
      writeCache(path, data)
      publish(feed, { data, error: null })
      schedule(path, feed)
    },
    (err: unknown) => {
      if (ctl.signal.aborted) return
      publish(feed, { data: feed.snap.data, error: err instanceof ApiError ? err : new ApiError(0, "Something went wrong. Try again.") })
      schedule(path, feed)
    },
  )
}

function watch(path: string, ms: number, notify: () => void): () => void {
  let feed = feeds.get(path)
  if (!feed) {
    feed = { snap: cachedSnap(path), subs: new Set(), ms, timer: undefined, ctl: undefined }
    feeds.set(path, feed)
  }
  const current = feed
  current.subs.add(notify)
  if (current.subs.size === 1) load(path, current)
  return () => {
    current.subs.delete(notify)
    if (current.subs.size > 0) return
    clearTimeout(current.timer)
    current.ctl?.abort()
    feeds.delete(path)
  }
}

export function refreshLive(path: string) {
  const feed = feeds.get(path)
  if (feed) load(path, feed)
}

onBack(() => {
  for (const [path, feed] of feeds) if (feed.ms > 0) load(path, feed)
})

export function subscribeLive<T>(path: string, ms: number, onUpdate: (snap: Live<T>) => void): () => void {
  const emit = () => onUpdate((feeds.get(path)?.snap ?? cachedSnap(path)) as Live<T>)
  const stop = watch(path, ms, emit)
  const current = feeds.get(path)?.snap
  if (current && current !== empty) onUpdate(current as Live<T>)
  return stop
}

/** `ms` is how often the feed reads again; 0 reads it once, when someone starts watching, and never again (`refreshLive` still reads it). */
export function useLive<T>(path: string, ms: number): Live<T> {
  const subscribe = useCallback((notify: () => void) => watch(path, ms, notify), [path, ms])
  const snap = useSyncExternalStore(subscribe, () => feeds.get(path)?.snap ?? cachedSnap(path))
  return snap as Live<T>
}
