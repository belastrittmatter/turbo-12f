import { cleanup } from "@testing-library/react"
import { vi } from "vite-plus/test"

import { abortError } from "@/api/client"
import type { Home, ObserverPage, Session } from "@/api/types"
import { resetAppStore } from "@/lib/store"

export type SignedIn = Extract<Session, { signedIn: true }>

export const operatorUser: SignedIn = {
  signedIn: true,
  mail: true,
  email: "lan@example.com",
  operator: true,
  hasPassword: true,
  csrf: "tok",
}

export const viewerUser: SignedIn = {
  signedIn: true,
  mail: true,
  email: "viewer@example.com",
  operator: false,
  hasPassword: true,
  csrf: "tok",
}

export const emptyHome: Home = {
  requests: [],
  products: [],
  seen: [],
  inbox: [],
  testing: [],
  productStats: [],
}

export const observerOff: ObserverPage = {
  on: false,
  by: "",
  since: "",
  status: "off",
  current: null,
  products: [],
  conversations: [],
  availableProducts: [],
  availableConversations: [],
  profileReady: true,
  log: [],
}

export const jsonResponse = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json", ...headers },
  })

export function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

export function stubFetch(handler: (path: string, init?: RequestInit) => Promise<Response> | Response, respectAbort = true) {
  return vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const path = typeof input === "string" ? input : input.toString()
    const signal = init?.signal
    if (respectAbort && signal?.aborted) {
      return Promise.reject(abortError())
    }
    const resPromise = Promise.resolve(handler(path, init))
    if (!respectAbort || !signal) return resPromise
    return new Promise<Response>((resolve, reject) => {
      const onAbort = () => reject(abortError())
      signal.addEventListener("abort", onAbort, { once: true })
      resPromise.then(
        (res) => {
          signal.removeEventListener("abort", onAbort)
          resolve(res)
        },
        (err: unknown) => {
          signal.removeEventListener("abort", onAbort)
          reject(err)
        },
      )
    })
  })
}

export function countRequests(mock: ReturnType<typeof stubFetch>, path: string, method = "GET") {
  return mock.mock.calls.filter(([input, init]) => {
    const reqPath = typeof input === "string" ? input : input.toString()
    return reqPath === path && (init?.method ?? "GET") === method
  }).length
}

export function headerOf(init: RequestInit | undefined, name: string): string | undefined {
  const headers = init?.headers
  if (!headers) return undefined
  if (headers instanceof Headers) return headers.get(name) ?? undefined
  if (Array.isArray(headers)) return headers.find(([k]) => k === name)?.[1]
  return (headers as Record<string, string | undefined>)[name]
}

export function setupShellTestEnv(isoTime: string) {
  vi.useFakeTimers()
  vi.setSystemTime(new Date(isoTime))
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  Element.prototype.scrollIntoView = vi.fn()
  vi.spyOn(URL, "createObjectURL").mockImplementation(() => "blob:preview-1")
  vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => undefined)
  resetAppStore(operatorUser)
}

export function teardownShellTestEnv() {
  cleanup()
  resetAppStore()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
}
