import { abortError, api } from "@/api/client"
import type { Home } from "@/api/types"
import { nextSeenSeq, useApp } from "@/lib/store"

export const HOME_FRESH_MS = 15_000

type InFlightHome = {
  ctl: AbortController
  waiters: number
  promise: Promise<Home>
}

let inFlightHome: InFlightHome | null = null

useApp.subscribe((state, prev) => {
  if (state.homeEpoch !== prev.homeEpoch && inFlightHome) {
    const active = inFlightHome
    inFlightHome = null
    active.ctl.abort()
  }
})

export function fetchHome(signal?: AbortSignal): Promise<Home> {
  if (signal?.aborted) return Promise.reject(abortError())

  let flight = inFlightHome
  if (!flight) {
    const epoch = useApp.getState().homeEpoch
    const seq = nextSeenSeq()
    const ctl = new AbortController()
    const current: InFlightHome = {
      ctl,
      waiters: 0,
      promise: api
        .get<Home>("/api/home", ctl.signal)
        .then((data) => {
          if (!ctl.signal.aborted && useApp.getState().homeEpoch === epoch) {
            useApp.getState().setHome(data, seq)
          }
          return data
        })
        .finally(() => {
          if (inFlightHome === current) {
            inFlightHome = null
          }
        }),
    }
    inFlightHome = current
    flight = current
  }

  flight.waiters++
  const target = flight

  return new Promise<Home>((resolve, reject) => {
    let settled = false
    const settle = (fn: () => void) => {
      if (settled) return
      settled = true
      signal?.removeEventListener("abort", onAbort)
      target.waiters--
      fn()
    }
    const onAbort = () =>
      settle(() => {
        if (target.waiters === 0 && inFlightHome === target) {
          inFlightHome = null
          target.ctl.abort()
        }
        reject(abortError())
      })
    if (signal) signal.addEventListener("abort", onAbort, { once: true })
    target.promise.then(
      (data) => settle(() => (target.ctl.signal.aborted ? reject(abortError()) : resolve(data))),
      (err: unknown) => settle(() => reject(target.ctl.signal.aborted ? abortError() : err)),
    )
  })
}

export function ensureFreshHome(signal?: AbortSignal, maxAgeMs = HOME_FRESH_MS): Promise<Home> {
  const { home, homeAt } = useApp.getState()
  if (home && Date.now() - homeAt < maxAgeMs) {
    return Promise.resolve(home)
  }
  return fetchHome(signal)
}
