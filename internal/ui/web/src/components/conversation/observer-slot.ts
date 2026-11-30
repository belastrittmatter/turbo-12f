import { useSyncExternalStore } from "react"

/**
 * Where the Observer docks on a page that has room for it. The conversation registers three things:
 * - `trigger`: the element its eye button is drawn into while the drawer is closed;
 * - `drawer`: the element the drawer panel is drawn into, beside the conversation, while it is open;
 * - `room`: whether the page is wide enough to show the drawer beside the conversation at all.
 * Without `room` the Observer opens as a sheet over the page instead.
 */
type Dock = { trigger: HTMLElement | null; drawer: HTMLElement | null; room: boolean }

let dock: Dock = { trigger: null, drawer: null, room: false }
const dockListeners = new Set<() => void>()

function patchDock(next: Partial<Dock>): void {
  const merged = { ...dock, ...next }
  if (merged.trigger === dock.trigger && merged.drawer === dock.drawer && merged.room === dock.room) return
  dock = merged
  for (const l of dockListeners) l()
}

export const setObserverSlot = (el: HTMLElement | null): void => patchDock({ trigger: el })
export const setObserverDrawerSlot = (el: HTMLElement | null): void => patchDock({ drawer: el })
export const setObserverRoom = (room: boolean): void => patchDock({ room })

const subscribeDock = (l: () => void) => {
  dockListeners.add(l)
  return () => dockListeners.delete(l)
}

export function useObserverDock(): Dock {
  return useSyncExternalStore(
    subscribeDock,
    () => dock,
    () => dock,
  )
}

const OPEN_KEY = "t12.observer-drawer"

function readOpen(): boolean {
  try {
    return window.sessionStorage.getItem(OPEN_KEY) === "1"
  } catch {
    return false
  }
}

let open = readOpen()
const openListeners = new Set<() => void>()

/** The drawer stays open or closed for the rest of the browser session, across conversations and reloads. */
export function setObserverDrawerOpen(next: boolean): void {
  if (open === next) return
  open = next
  try {
    if (next) window.sessionStorage.setItem(OPEN_KEY, "1")
    else window.sessionStorage.removeItem(OPEN_KEY)
  } catch {
    // Storage can be unavailable (private mode); the drawer then lasts until the page unloads.
  }
  for (const l of openListeners) l()
}

const subscribeOpen = (l: () => void) => {
  openListeners.add(l)
  return () => openListeners.delete(l)
}

export function useObserverDrawerOpen(): boolean {
  return useSyncExternalStore(
    subscribeOpen,
    () => open,
    () => false,
  )
}
