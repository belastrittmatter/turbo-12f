import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test"

import { AWAY_AFTER_MS, isAway, onBack, pollUnlessAway } from "@/lib/away"

let visibility: DocumentVisibilityState = "visible"
const stops: Array<() => void> = []

beforeEach(() => {
  vi.useFakeTimers()
  visibility = "visible"
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => visibility })
  window.dispatchEvent(new Event("pointerdown"))
})

afterEach(() => {
  for (const stop of stops.splice(0)) stop()
  vi.useRealTimers()
})

function watchBack() {
  const fn = vi.fn()
  stops.push(onBack(fn))
  return fn
}

test("a tab nobody touched for ten minutes is away, and activity brings the person back once", () => {
  const back = watchBack()
  vi.advanceTimersByTime(AWAY_AFTER_MS - 1)
  expect(isAway()).toBe(false)
  vi.advanceTimersByTime(1)
  expect(isAway()).toBe(true)
  expect(back).not.toHaveBeenCalled()

  window.dispatchEvent(new Event("pointermove"))
  expect(isAway()).toBe(false)
  expect(back).toHaveBeenCalledTimes(1)

  window.dispatchEvent(new Event("keydown"))
  window.dispatchEvent(new Event("pointermove"))
  expect(back).toHaveBeenCalledTimes(1)
})

test("activity keeps the person here", () => {
  const back = watchBack()
  for (let i = 0; i < 5; i++) {
    vi.advanceTimersByTime(AWAY_AFTER_MS - 1000)
    window.dispatchEvent(new Event("wheel"))
  }
  expect(isAway()).toBe(false)
  expect(back).not.toHaveBeenCalled()
})

test("a hidden tab is away and showing it again brings the person back", () => {
  const back = watchBack()
  visibility = "hidden"
  document.dispatchEvent(new Event("visibilitychange"))
  expect(isAway()).toBe(true)
  expect(back).not.toHaveBeenCalled()

  visibility = "visible"
  document.dispatchEvent(new Event("visibilitychange"))
  expect(isAway()).toBe(false)
  expect(back).toHaveBeenCalledTimes(1)
})

test("a tab shown after sitting idle is back as soon as it is shown", () => {
  const back = watchBack()
  vi.advanceTimersByTime(AWAY_AFTER_MS)
  document.dispatchEvent(new Event("visibilitychange"))
  expect(back).toHaveBeenCalledTimes(1)
  expect(isAway()).toBe(false)
})

test("pollUnlessAway skips ticks while away and runs once when the person returns", () => {
  const fn = vi.fn()
  stops.push(pollUnlessAway(fn, 1000))
  vi.advanceTimersByTime(3000)
  expect(fn).toHaveBeenCalledTimes(3)

  vi.advanceTimersByTime(AWAY_AFTER_MS)
  const before = fn.mock.calls.length
  vi.advanceTimersByTime(5000)
  expect(fn).toHaveBeenCalledTimes(before)

  window.dispatchEvent(new Event("keydown"))
  expect(fn).toHaveBeenCalledTimes(before + 1)
})
