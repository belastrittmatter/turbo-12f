import { afterEach, expect, test, vi } from "vite-plus/test"

import { clearCache, invalidateCache, readCache, writeCache } from "@/lib/cache"
import { resetAppStore, useApp } from "@/lib/store"
import { operatorUser, viewerUser } from "@/lib/test-utils"

afterEach(() => {
  vi.useRealTimers()
  clearCache()
  resetAppStore()
})

test("stores entries per user in memory and sessionStorage, expires by maxAge, and invalidates by prefix", () => {
  vi.useFakeTimers()
  vi.setSystemTime(new Date("2026-11-28T10:00:00Z"))
  useApp.setState({ session: operatorUser })

  writeCache("/api/github/repos", { authenticated: true, repos: [{ fullName: "acme/app" }] })
  writeCache("/api/scorecard?days=30", { tokens: 1200 })

  expect(readCache<{ repos: { fullName: string }[] }>("/api/github/repos")?.repos[0]?.fullName).toBe("acme/app")

  useApp.setState({ session: viewerUser })
  expect(readCache("/api/github/repos")).toBeNull()

  useApp.setState({ session: operatorUser })
  invalidateCache("/api/github")
  expect(readCache("/api/github/repos")).toBeNull()
  expect(readCache<{ tokens: number }>("/api/scorecard?days=30")?.tokens).toBe(1200)

  vi.advanceTimersByTime(11 * 60_000)
  expect(readCache("/api/scorecard?days=30")).toBeNull()
})
