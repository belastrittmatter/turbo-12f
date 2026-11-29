import { useSyncExternalStore } from "react"

/**
 * The place the Observer's eye button docks to. A page that has room for it (the conversation, whose chat column
 * leaves side space) registers an element here; the Observer then draws its button inside that element instead of
 * floating over the page.
 */
let slot: HTMLElement | null = null
const listeners = new Set<() => void>()

export function setObserverSlot(el: HTMLElement | null): void {
  if (slot === el) return
  slot = el
  for (const l of listeners) l()
}

const subscribe = (l: () => void) => {
  listeners.add(l)
  return () => listeners.delete(l)
}

export function useObserverSlot(): HTMLElement | null {
  return useSyncExternalStore(
    subscribe,
    () => slot,
    () => null,
  )
}
