import { useContext, useEffect, useSyncExternalStore } from "react"
import { Link, useLocation, useSearchParams } from "react-router"

import { TopBarContext } from "@/components/shell/top-bar"
import { cn } from "@/lib/utils"

/** Opt the page into the Simple/Detailed switch in the top bar. Call it once in the page; there is no switch to render. */
export function useTopBarViewSwitch(enabled = true) {
  const { registerViewSwitch } = useContext(TopBarContext)
  useEffect(() => (enabled ? registerViewSwitch() : undefined), [enabled, registerViewSwitch])
}

// The level of detail is the person's choice, not the page's: it stays as they move around and survives reloads.
// `?view=detailed` in a shared link still opens the detailed view and makes it the choice from then on.
const storageKey = "t12:view"
const listeners = new Set<() => void>()

function readStored(): boolean {
  try {
    return localStorage.getItem(storageKey) === "detailed"
  } catch {
    return false
  }
}

let stored = readStored()

export function setDetailedPreference(on: boolean) {
  if (on === stored) return
  stored = on
  try {
    if (on) localStorage.setItem(storageKey, "detailed")
    else localStorage.removeItem(storageKey)
  } catch {
    // Storage can be off (private mode); the choice then lasts for this tab only.
  }
  for (const l of listeners) l()
}

function subscribe(l: () => void) {
  listeners.add(l)
  const fromOtherTab = (e: StorageEvent) => {
    if (e.key !== storageKey) return
    stored = readStored()
    l()
  }
  window.addEventListener("storage", fromOtherTab)
  return () => {
    listeners.delete(l)
    window.removeEventListener("storage", fromOtherTab)
  }
}

export function useDetailed(): boolean {
  const [params] = useSearchParams()
  const choice = useSyncExternalStore(subscribe, () => stored, () => false)
  return params.get("view") === "detailed" || choice
}

/** The Simple/Detailed control. Only the top bar renders it. */
export function ViewSwitchControl({ className }: { className?: string }) {
  const { pathname, search } = useLocation()
  const detailed = useDetailed()
  const params = new URLSearchParams(search)
  const linked = params.get("view") === "detailed"
  useEffect(() => {
    if (linked) setDetailedPreference(true)
  }, [linked])
  params.delete("view")
  const plain = params.toString()
  const to = plain ? `${pathname}?${plain}` : pathname
  const items = [
    { label: "Simple", on: !detailed },
    { label: "Detailed", on: detailed },
  ]
  return (
    <nav aria-label="Level of detail" className={className}>
      <div className="bg-muted/60 inline-flex rounded-lg border p-0.5">
        {items.map((item) => (
          <Link
            key={item.label}
            to={to}
            replace
            onClick={() => setDetailedPreference(item.label === "Detailed")}
            aria-current={item.on ? "true" : undefined}
            className={cn(
              "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 rounded-md px-3 py-1 text-xs font-medium outline-none transition-colors focus-visible:ring-2",
              item.on && "bg-background text-foreground shadow-sm ring-1 ring-black/5 dark:ring-white/10",
            )}
          >
            {item.label}
          </Link>
        ))}
      </div>
    </nav>
  )
}
