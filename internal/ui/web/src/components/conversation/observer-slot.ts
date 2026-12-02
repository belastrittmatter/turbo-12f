import { useSyncExternalStore } from "react"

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

export function setObserverDrawerOpen(next: boolean): void {
  if (open === next) return
  open = next
  try {
    if (next) window.sessionStorage.setItem(OPEN_KEY, "1")
    else window.sessionStorage.removeItem(OPEN_KEY)
  } catch {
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
