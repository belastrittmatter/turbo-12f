import { act, cleanup, renderHook } from "@testing-library/react"
import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import { usePage } from "@/lib/use-page"

type Payload = { busy: boolean; n: number }

beforeEach(() => {
  vi.useFakeTimers()
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.useRealTimers()
})

test("polls while busy and stops once the page is idle", async () => {
  const get = vi.spyOn(api, "get")
  get.mockResolvedValueOnce({ busy: true, n: 1 } satisfies Payload)
  get.mockResolvedValueOnce({ busy: true, n: 2 } satisfies Payload)
  get.mockResolvedValue({ busy: false, n: 3 } satisfies Payload)

  const { result } = renderHook(() => usePage<Payload>("/api/r/x", 5000))
  await act(async () => {})
  expect(result.current.data?.n).toBe(1)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(5000)
  })
  expect(result.current.data?.n).toBe(2)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(5000)
  })
  expect(result.current.data?.n).toBe(3)
  expect(get).toHaveBeenCalledTimes(3)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(60000)
  })
  expect(get).toHaveBeenCalledTimes(3)
})

test("polls while a job works for the page even when the page itself is not busy", async () => {
  const get = vi.spyOn(api, "get")
  get.mockResolvedValueOnce({ busy: false, working: true, n: 1 })
  get.mockResolvedValue({ busy: false, working: false, n: 2 })

  const { result } = renderHook(() => usePage<{ busy: boolean; working: boolean; n: number }>("/api/r/x", 5000))
  await act(async () => {})
  expect(result.current.data?.n).toBe(1)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(5000)
  })
  expect(result.current.data?.n).toBe(2)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(60000)
  })
  expect(get).toHaveBeenCalledTimes(2)
})

test("a hidden tab does not poll a busy page, and refreshes once when it is shown again", async () => {
  let visibility: DocumentVisibilityState = "visible"
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => visibility })
  const get = vi.spyOn(api, "get").mockResolvedValue({ busy: true, n: 1 } satisfies Payload)
  renderHook(() => usePage<Payload>("/api/r/x", 2000))
  await act(async () => {})
  expect(get).toHaveBeenCalledTimes(1)

  visibility = "hidden"
  document.dispatchEvent(new Event("visibilitychange"))
  await act(async () => {
    await vi.advanceTimersByTimeAsync(60000)
  })
  expect(get).toHaveBeenCalledTimes(1)

  visibility = "visible"
  await act(async () => {
    document.dispatchEvent(new Event("visibilitychange"))
  })
  expect(get).toHaveBeenCalledTimes(2)
})

test("an unmounted page stops polling", async () => {
  const get = vi.spyOn(api, "get").mockResolvedValue({ busy: true, n: 1 } satisfies Payload)
  const { unmount } = renderHook(() => usePage<Payload>("/api/r/x", 5000))
  await act(async () => {})
  unmount()
  await vi.advanceTimersByTimeAsync(30000)
  expect(get).toHaveBeenCalledTimes(1)
})

test("renders initial data immediately, preserves it on refresh error, and clears error on retry", async () => {
  const initial: Payload = { busy: false, n: 1 }
  const load = vi
    .fn<(signal: AbortSignal) => Promise<Payload>>()
    .mockRejectedValueOnce(new ApiError(500, "Upstream down"))
    .mockResolvedValueOnce({ busy: false, n: 2 })
  const get = vi.spyOn(api, "get")

  const { result } = renderHook(() => usePage<Payload>("/api/home", 15000, { initial, load }))
  expect(result.current.loading).toBe(false)
  expect(result.current.data).toEqual(initial)

  await act(async () => {})
  expect(get).not.toHaveBeenCalled()
  expect(load).toHaveBeenCalledTimes(1)
  expect(load.mock.calls[0]?.[0]).toBeInstanceOf(AbortSignal)
  expect(result.current.data).toEqual(initial)
  expect(result.current.error?.message).toBe("Upstream down")

  act(() => {
    result.current.refetch()
  })
  await act(async () => {})
  expect(load).toHaveBeenCalledTimes(2)
  expect(result.current.data).toEqual({ busy: false, n: 2 })
  expect(result.current.error).toBeNull()
})

test("a read that takes longer than the poll interval is let land instead of being cancelled by the next poll", async () => {
  const reads: number[] = []
  vi.spyOn(api, "get").mockImplementation(
    (_path, signal) =>
      new Promise((resolve, reject) => {
        const n = reads.push(Date.now())
        const answer = setTimeout(() => resolve({ busy: true, n }), n === 1 ? 0 : 12_000)
        signal?.addEventListener("abort", () => {
          clearTimeout(answer)
          reject(new DOMException("aborted", "AbortError"))
        })
      }),
  )

  const { result } = renderHook(() => usePage<Payload>("/api/r/slow", 5000))
  await act(async () => {
    await vi.advanceTimersByTimeAsync(0)
  })
  expect(result.current.data?.n).toBe(1)

  for (const step of [5000, 5000, 5000, 3000]) {
    await act(async () => {
      await vi.advanceTimersByTimeAsync(step)
    })
  }
  expect(reads).toHaveLength(2)
  expect(result.current.data?.n).toBe(2)
})

test("keeps showing its data across a 304", async () => {
  const fetchMock = vi.fn<typeof fetch>()
  vi.stubGlobal("fetch", fetchMock)
  fetchMock.mockResolvedValueOnce(new Response(JSON.stringify({ busy: true, n: 1 }), { status: 200, headers: { ETag: '"v1"' } }))
  fetchMock.mockResolvedValueOnce(new Response(null, { status: 304, headers: { ETag: '"v1"' } }))
  fetchMock.mockResolvedValue(new Response(JSON.stringify({ busy: false, n: 2 }), { status: 200, headers: { ETag: '"v2"' } }))

  const { result } = renderHook(() => usePage<Payload>("/api/r/etag/conversation", 5000))
  await act(async () => {})
  expect(result.current.data?.n).toBe(1)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(5000)
  })
  expect(fetchMock).toHaveBeenCalledTimes(2)
  expect(result.current.data?.n).toBe(1)
  expect(result.current.error).toBeNull()

  await act(async () => {
    await vi.advanceTimersByTimeAsync(5000)
  })
  expect(result.current.data?.n).toBe(2)
  vi.unstubAllGlobals()
})

test("poll='visible' polls an idle page even past the away timeout, pauses when hidden, and refreshes when shown again", async () => {
  let visibility: DocumentVisibilityState = "visible"
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => visibility })
  const get = vi.spyOn(api, "get")
  get.mockResolvedValueOnce({ n: 1 })
  get.mockResolvedValueOnce({ n: 2 })
  get.mockResolvedValueOnce({ n: 3 })
  get.mockResolvedValue({ n: 4 })

  const { result, unmount } = renderHook(() => usePage<{ n: number }>("/api/scorecard?days=30", 30_000, { poll: "visible" }))
  await act(async () => {})
  expect(result.current.data?.n).toBe(1)
  expect(get).toHaveBeenCalledTimes(1)

  // Advance past AWAY_AFTER_MS (10 min) with no user input, then verify visible polling keeps firing.
  await act(async () => {
    await vi.advanceTimersByTimeAsync(11 * 60_000)
  })
  expect(get).toHaveBeenCalledTimes(2)
  expect(result.current.data?.n).toBe(2)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(30_000)
  })
  expect(get).toHaveBeenCalledTimes(3)
  expect(result.current.data?.n).toBe(3)

  await act(async () => {
    await vi.advanceTimersByTimeAsync(30_000)
  })
  expect(get).toHaveBeenCalledTimes(4)
  expect(result.current.data?.n).toBe(4)

  const countBeforeHide = get.mock.calls.length
  visibility = "hidden"
  document.dispatchEvent(new Event("visibilitychange"))
  await act(async () => {
    await vi.advanceTimersByTimeAsync(5 * 60_000)
  })
  expect(get).toHaveBeenCalledTimes(countBeforeHide)

  visibility = "visible"
  await act(async () => {
    document.dispatchEvent(new Event("visibilitychange"))
  })
  expect(get).toHaveBeenCalledTimes(countBeforeHide + 1)

  unmount()
  await act(async () => {
    await vi.advanceTimersByTimeAsync(2 * 60_000)
  })
  expect(get).toHaveBeenCalledTimes(countBeforeHide + 1)
})
