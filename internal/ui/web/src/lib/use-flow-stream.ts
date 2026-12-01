import { useCallback, useEffect, useRef, useState } from "react"

import { api, ApiError } from "@/api/client"
import type { FlowGraphPage } from "@/api/types"
import { isAway, onBack } from "@/lib/away"

export type StreamConnection = "connecting" | "live" | "reconnecting" | "polling"

export type FlowStreamState = {
  data: FlowGraphPage | null
  error: string | null
  loading: boolean
  connection: StreamConnection
  updatedAt: number | null
  refetch: () => void
}

const POLL_MS = 5000
const CONNECT_MS = 8000
const SEQ_THROTTLE_MS = 300

/**
 * The conversation's map, kept fresh. A graph that is working polls again every POLL_MS; one that is not stops, since
 * nothing on it can change by itself. Whatever starts work again (a person's OK, a new run) says so by changing
 * `refreshKey`, which reads the map at once and so restarts the loop.
 */
export function useFlowStream(id: string, detailed: boolean, onSeqAdvance?: () => void, refreshKey?: string | number): FlowStreamState {
  const [state, setState] = useState<{
    key: string
    data: FlowGraphPage | null
    error: string | null
    connection: StreamConnection
    updatedAt: number | null
  } | null>(null)
  const [tick, setTick] = useState(0)
  const [pollGen, setPollGen] = useState(0)

  const key = `${id}|${detailed ? "detailed" : "simple"}`
  const query = detailed ? "?view=detailed" : ""
  const prevSeqRef = useRef<{ id: string; seq: number | null }>({ id, seq: null })
  const pollOnlyKeyRef = useRef<string | null>(null)
  const onSeqAdvanceRef = useRef(onSeqAdvance)
  const lastSeqNotifyRef = useRef(0)
  const seqTimerRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  useEffect(() => {
    onSeqAdvanceRef.current = onSeqAdvance
  }, [onSeqAdvance])

  const refreshKeyRef = useRef(refreshKey)
  useEffect(() => {
    if (Object.is(refreshKeyRef.current, refreshKey)) return
    refreshKeyRef.current = refreshKey
    setTick((n) => n + 1)
  }, [refreshKey])

  useEffect(() => {
    prevSeqRef.current = { id, seq: null }
    lastSeqNotifyRef.current = 0
    clearTimeout(seqTimerRef.current)
    seqTimerRef.current = undefined
  }, [id])

  useEffect(() => () => clearTimeout(seqTimerRef.current), [])

  const notifySeqAdvance = useCallback(() => {
    const fn = onSeqAdvanceRef.current
    if (!fn) return
    const elapsed = Date.now() - lastSeqNotifyRef.current
    if (elapsed >= SEQ_THROTTLE_MS) {
      clearTimeout(seqTimerRef.current)
      seqTimerRef.current = undefined
      lastSeqNotifyRef.current = Date.now()
      fn()
      return
    }
    if (seqTimerRef.current === undefined) {
      seqTimerRef.current = setTimeout(() => {
        seqTimerRef.current = undefined
        lastSeqNotifyRef.current = Date.now()
        onSeqAdvanceRef.current?.()
      }, SEQ_THROTTLE_MS - elapsed)
    }
  }, [])

  const applyGraph = useCallback(
    (next: FlowGraphPage, connection: StreamConnection) => {
      const prev = prevSeqRef.current.id === id ? prevSeqRef.current.seq : null
      prevSeqRef.current = { id, seq: next.lastSeq }
      if (prev !== null && next.lastSeq > prev) {
        notifySeqAdvance()
      }
      setState({ key, data: next, error: null, connection, updatedAt: Date.now() })
    },
    [id, key, notifySeqAdvance],
  )

  useEffect(() => {
    const ctl = new AbortController()

    const fetchOnce = () => {
      api
        .get<FlowGraphPage>(`/api/c/${id}/graph${query}`, ctl.signal)
        .then(
          (next) => {
            if (!ctl.signal.aborted) applyGraph(next, "polling")
          },
          (err: unknown) => {
            if (ctl.signal.aborted) return
            const msg = err instanceof ApiError ? err.message : "Could not load the live map."
            setState((prev) => ({
              key,
              data: prev?.key === key ? prev.data : null,
              error: msg,
              connection: "polling",
              updatedAt: prev?.key === key ? prev.updatedAt : null,
            }))
          },
        )
        .finally(() => {
          if (!ctl.signal.aborted) setPollGen((n) => n + 1)
        })
    }

    if (typeof EventSource === "undefined" || pollOnlyKeyRef.current === key) {
      fetchOnce()
      return () => ctl.abort()
    }

    let gotGraph = false
    const es = new EventSource(`/api/c/${id}/stream${query}`, { withCredentials: true })

    const giveUpOnStream = () => {
      pollOnlyKeyRef.current = key
      es.close()
    }

    const connectTimer = setTimeout(() => {
      if (ctl.signal.aborted || gotGraph) return
      giveUpOnStream()
      fetchOnce()
    }, CONNECT_MS)

    es.onopen = () => {
      if (ctl.signal.aborted) return
      setState((prev) => (prev?.key === key ? { ...prev, connection: "live", error: null } : prev))
    }

    es.addEventListener("graph", (ev) => {
      if (ctl.signal.aborted || !(ev instanceof MessageEvent)) return
      try {
        const parsed = JSON.parse(ev.data) as FlowGraphPage
        gotGraph = true
        clearTimeout(connectTimer)
        applyGraph(parsed, "live")
      } catch {
        return
      }
    })

    es.onerror = () => {
      if (ctl.signal.aborted) return
      clearTimeout(connectTimer)
      giveUpOnStream()
      if (gotGraph) {
        setState((prev) => (prev?.key === key ? { ...prev, connection: "polling" } : prev))
        setPollGen((n) => n + 1)
        return
      }
      setState((prev) => (prev?.key === key ? { ...prev, connection: "reconnecting" } : prev))
      fetchOnce()
    }

    return () => {
      clearTimeout(connectTimer)
      ctl.abort()
      es.close()
    }
  }, [applyGraph, id, key, query, tick])

  const current = state?.key === key ? state : null
  const isPolling = current?.connection === "polling"
  const active = current?.data?.active === true || current?.data?.working === true

  useEffect(() => {
    if (!isPolling || !active || pollGen === 0) return
    const poll = () => setTick((n) => n + 1)
    let stopBack = () => {}
    const timer = setTimeout(() => {
      if (isAway()) stopBack = onBack(poll)
      else poll()
    }, POLL_MS)
    return () => {
      clearTimeout(timer)
      stopBack()
    }
  }, [active, isPolling, pollGen])

  const refetch = useCallback(() => {
    pollOnlyKeyRef.current = null
    setTick((n) => n + 1)
  }, [])

  return {
    data: current?.data ?? null,
    error: current?.error ?? null,
    loading: current === null || (current.data === null && current.error === null),
    connection: current?.connection ?? (typeof EventSource === "undefined" ? "polling" : "connecting"),
    updatedAt: current?.updatedAt ?? null,
    refetch,
  }
}
