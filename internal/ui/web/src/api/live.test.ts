import { act, cleanup, renderHook } from "@testing-library/react"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api } from "@/api/client"
import { refreshLive, useLive } from "@/api/live"
import { AWAY_AFTER_MS } from "@/lib/away"

const path = "/api/feed"
const ms = 3000

let visibility: DocumentVisibilityState = "visible"
let signals: AbortSignal[] = []

beforeEach(() => {
  vi.useFakeTimers()
  visibility = "visible"
  signals = []
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => visibility })
  vi.spyOn(api, "get").mockImplementation((_path: string, signal?: AbortSignal) => {
    if (signal) signals.push(signal)
    return Promise.resolve({ n: signals.length } as never)
  })
})

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

const settle = () => act(async () => {})

async function setVisibility(next: DocumentVisibilityState) {
  visibility = next
  await act(async () => {
    document.dispatchEvent(new Event("visibilitychange"))
  })
}

test("two subscribers share one fetch and see the same data", async () => {
  const a = renderHook(() => useLive<{ n: number }>(path, ms))
  const b = renderHook(() => useLive<{ n: number }>(path, ms))
  await settle()
  expect(api.get).toHaveBeenCalledTimes(1)
  expect(a.result.current.data).toEqual({ n: 1 })
  expect(b.result.current.data).toEqual({ n: 1 })
})

test("the feed polls again after its interval", async () => {
  renderHook(() => useLive(path, ms))
  await settle()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })
  expect(api.get).toHaveBeenCalledTimes(2)
})

test("refreshLive fetches at once without waiting for the interval", async () => {
  const { result } = renderHook(() => useLive<{ n: number }>(path, ms))
  await settle()
  await act(async () => {
    refreshLive(path)
  })
  expect(api.get).toHaveBeenCalledTimes(2)
  expect(result.current.data).toEqual({ n: 2 })
  refreshLive("/api/unwatched")
  expect(api.get).toHaveBeenCalledTimes(2)
})

test("a hidden tab does not fetch and fetches again when it becomes visible", async () => {
  renderHook(() => useLive(path, ms))
  await settle()
  await setVisibility("hidden")
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms * 3)
  })
  expect(api.get).toHaveBeenCalledTimes(1)
  await setVisibility("visible")
  expect(api.get).toHaveBeenCalledTimes(2)
})

test("an idle tab stops fetching and fetches once when the person is back", async () => {
  window.dispatchEvent(new Event("pointerdown"))
  renderHook(() => useLive(path, ms))
  await settle()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(AWAY_AFTER_MS + ms * 2)
  })
  const before = vi.mocked(api.get).mock.calls.length
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms * 5)
  })
  expect(api.get).toHaveBeenCalledTimes(before)
  await act(async () => {
    window.dispatchEvent(new Event("pointerdown"))
  })
  expect(api.get).toHaveBeenCalledTimes(before + 1)
})

test("the last unmount aborts the request in flight", async () => {
  vi.mocked(api.get).mockImplementation((_path: string, signal?: AbortSignal) => {
    if (signal) signals.push(signal)
    return new Promise<never>(() => undefined)
  })
  const a = renderHook(() => useLive(path, ms))
  const b = renderHook(() => useLive(path, ms))
  await settle()
  a.unmount()
  expect(signals[0]?.aborted).toBe(false)
  b.unmount()
  expect(signals[0]?.aborted).toBe(true)
})

test("the last unmount stops polling", async () => {
  const a = renderHook(() => useLive(path, ms))
  const b = renderHook(() => useLive(path, ms))
  await settle()
  a.unmount()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })
  expect(api.get).toHaveBeenCalledTimes(2)
  b.unmount()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms * 3)
  })
  await setVisibility("visible")
  expect(api.get).toHaveBeenCalledTimes(2)
})

test("an interval of 0 reads the feed once and never again, not on return either", async () => {
  const { result } = renderHook(() => useLive<{ n: number }>(path, 0))
  await settle()
  expect(result.current.data).toEqual({ n: 1 })
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms * 20)
  })
  await setVisibility("hidden")
  await setVisibility("visible")
  expect(api.get).toHaveBeenCalledTimes(1)
  await act(async () => {
    refreshLive(path)
  })
  expect(api.get).toHaveBeenCalledTimes(2)
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms * 20)
  })
  expect(api.get).toHaveBeenCalledTimes(2)
})
