import { useCallback, useEffect, useRef, useState } from "react"

import { api, ApiError } from "@/api/client"
import type { FlowGraphPage } from "@/api/types"

export type StreamConnection = "connecting" | "live" | "reconnecting" | "polling"

export type FlowStreamState = {
  data: FlowGraphPage | null
  error: string | null
  loading: boolean
  connection: StreamConnection
  refetch: () => void
}

const POLL_MS = 5000
const SEQ_THROTTLE_MS = 300

export function useFlowStream(id: string, detailed: boolean, onSeqAdvance?: () => void): FlowStreamState {
  const [state, setState] = useState<{
    key: string
    data: FlowGraphPage | null
    error: string | null
    connection: StreamConnection
  } | null>(null)
  const [tick, setTick] = useState(0)
  const [pollGen, setPollGen] = useState(0)

  const key = `${id}|${detailed ? "detailed" : "simple"}`
  const query = detailed ? "?view=detailed" : ""
  const prevSeqRef = useRef<{ id: string; seq: number | null }>({ id, seq: null })
  const hasDataRef = useRef(false)
  const onSeqAdvanceRef = useRef(onSeqAdvance)
  const lastSeqNotifyRef = useRef(0)
  const seqTimerRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)

  useEffect(() => {
    onSeqAdvanceRef.current = onSeqAdvance
  }, [onSeqAdvance])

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
      hasDataRef.current = true
      const prev = prevSeqRef.current.id === id ? prevSeqRef.current.seq : null
      prevSeqRef.current = { id, seq: next.lastSeq }
      if (prev !== null && next.lastSeq > prev) {
        notifySeqAdvance()
      }
      setState({ key, data: next, error: null, connection })
    },
    [id, key, notifySeqAdvance],
  )

  useEffect(() => {
    hasDataRef.current = false
    const ctl = new AbortController()
    const hasSSE = typeof EventSource !== "undefined"
    let retryTimer: ReturnType<typeof setTimeout> | undefined

    const scheduleReconnect = () => {
      if (ctl.signal.aborted || retryTimer !== undefined) return
      retryTimer = setTimeout(() => {
        retryTimer = undefined
        if (!ctl.signal.aborted) setTick((n) => n + 1)
      }, POLL_MS)
    }

    const fetchOnce = (conn: StreamConnection) => {
      api
        .get<FlowGraphPage>(`/api/c/${id}/graph${query}`, ctl.signal)
        .then(
          (next) => {
            if (!ctl.signal.aborted) applyGraph(next, conn)
          },
          (err: unknown) => {
            if (ctl.signal.aborted) return
            const apiErr = err instanceof ApiError ? err : null
            const msg = apiErr ? apiErr.message : "Could not load the live map."
            setState((prev) => ({
              key,
              data: prev?.key === key ? prev.data : null,
              error: msg,
              connection: conn,
            }))
            if (conn === "reconnecting" && (!apiErr || (apiErr.status !== 401 && apiErr.status !== 403 && apiErr.status !== 404))) {
              scheduleReconnect()
            }
          },
        )
        .finally(() => {
          if (!ctl.signal.aborted && (!hasSSE || conn === "polling")) {
            setPollGen((n) => n + 1)
          }
        })
    }

    if (!hasSSE) {
      fetchOnce("polling")
      return () => ctl.abort()
    }

    const closedState = typeof EventSource.CLOSED === "number" ? EventSource.CLOSED : 2
    const es = new EventSource(`/api/c/${id}/stream${query}`, { withCredentials: true })

    es.onopen = () => {
      if (ctl.signal.aborted) return
      clearTimeout(retryTimer)
      retryTimer = undefined
      setState((prev) => (prev?.key === key ? { ...prev, connection: "live", error: null } : prev))
    }

    es.addEventListener("graph", (ev) => {
      if (ctl.signal.aborted || !(ev instanceof MessageEvent)) return
      try {
        const parsed = JSON.parse(ev.data) as FlowGraphPage
        applyGraph(parsed, "live")
      } catch {
        return
      }
    })

    es.onerror = () => {
      if (ctl.signal.aborted) return
      if (hasDataRef.current && es.readyState === closedState) {
        es.close()
        fetchOnce("polling")
        return
      }
      setState((prev) => (prev?.key === key ? { ...prev, connection: "reconnecting" } : prev))
      if (!hasDataRef.current || es.readyState === closedState) {
        fetchOnce("reconnecting")
      }
    }

    return () => {
      clearTimeout(retryTimer)
      ctl.abort()
      es.close()
    }
  }, [applyGraph, id, key, query, tick])

  const current = state?.key === key ? state : null
  const isPolling = current?.connection === "polling"
  const active = current?.data?.active === true || current?.data?.working === true

  useEffect(() => {
    if (!isPolling || !active || pollGen === 0) return
    const timer = setTimeout(() => setTick((n) => n + 1), POLL_MS)
    return () => clearTimeout(timer)
  }, [active, isPolling, pollGen])

  const refetch = useCallback(() => {
    setTick((n) => n + 1)
  }, [])

  return {
    data: current?.data ?? null,
    error: current?.error ?? null,
    loading: current === null || (current.data === null && current.error === null),
    connection: current?.connection ?? (typeof EventSource === "undefined" ? "polling" : "connecting"),
    refetch,
  }
}
