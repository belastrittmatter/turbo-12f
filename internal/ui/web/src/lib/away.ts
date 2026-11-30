/**
 * Whether anyone is looking. A tab nobody uses must not keep polling the server, or the database behind it never
 * sleeps. The person is away when the tab is hidden or nothing has touched it for AWAY_AFTER_MS; polls skip while
 * away and refresh once through onBack when the person returns.
 */
export const AWAY_AFTER_MS = 10 * 60_000

const ACTIVITY = ["pointerdown", "pointermove", "keydown", "wheel", "touchstart", "focus"] as const

const listeners = new Set<() => void>()
let last = Date.now()
let awaySeen = false

export function isAway(): boolean {
  return document.visibilityState === "hidden" || Date.now() - last >= AWAY_AFTER_MS
}

/** Calls `fn` when the person comes back after being away. Returns the unsubscribe. */
export function onBack(fn: () => void): () => void {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}

/** `fn` every `ms` while the person is here, and once more at once when they come back. */
export function pollUnlessAway(fn: () => void, ms: number): () => void {
  const timer = setInterval(() => {
    if (!isAway()) fn()
  }, ms)
  const stop = onBack(fn)
  return () => {
    clearInterval(timer)
    stop()
  }
}

function back() {
  if (!awaySeen) return
  awaySeen = false
  for (const fn of [...listeners]) fn()
}

function onActivity() {
  const now = Date.now()
  if (now - last >= AWAY_AFTER_MS) awaySeen = true
  last = now
  if (document.visibilityState !== "hidden") back()
}

function onVisibility() {
  if (document.visibilityState === "hidden") {
    awaySeen = true
    return
  }
  const now = Date.now()
  if (now - last >= AWAY_AFTER_MS) awaySeen = true
  last = now
  back()
}

if (typeof window !== "undefined") {
  for (const type of ACTIVITY) window.addEventListener(type, onActivity, { capture: true, passive: true })
  document.addEventListener("visibilitychange", onVisibility)
}
