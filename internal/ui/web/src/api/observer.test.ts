import { act, cleanup, renderHook } from "@testing-library/react"
import { afterEach, expect, test, vi } from "vite-plus/test"

import { api, ApiError } from "@/api/client"
import { decideCommand, paths, setMode, setObserver, useApprovals, useMode, useObserver } from "@/api/observer"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const cases = [
  { name: "decideCommand", path: paths.approvals, hook: useApprovals, act: () => decideCommand("a1", "allow", "") },
  { name: "setMode", path: paths.mode, hook: useMode, act: () => setMode("auto") },
  { name: "setObserver", path: paths.observer, hook: useObserver, act: () => setObserver(true, { products: ["bakery"] }) },
]

test.each(cases)("$name refreshes its feed when the request is refused", async ({ path, hook, act: run }) => {
  const get = vi.spyOn(api, "get").mockResolvedValue({} as never)
  vi.spyOn(api, "post").mockRejectedValue(new ApiError(409, "Someone else decided first."))
  renderHook(() => hook())
  await act(async () => {})
  expect(get).toHaveBeenCalledTimes(1)
  await act(async () => {
    await expect(run()).rejects.toThrow("Someone else decided first.")
  })
  expect(get).toHaveBeenCalledTimes(2)
  expect(get).toHaveBeenLastCalledWith(path, expect.any(AbortSignal))
})
