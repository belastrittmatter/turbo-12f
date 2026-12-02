import { useEffect } from "react"

export function isTyping(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  if (target.isContentEditable) return true
  const tag = target.tagName
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT"
}

const focusable =
  'a[href],button:not([disabled]),input:not([disabled]):not([type="hidden"]),select:not([disabled]),textarea:not([disabled]),iframe,[tabindex]:not([tabindex="-1"])'

export function focusablesIn(root: HTMLElement): HTMLElement[] {
  return Array.from(root.querySelectorAll<HTMLElement>(focusable)).filter((el) => el.tabIndex >= 0 && !el.matches(":disabled") && !el.closest("[inert]"))
}

export function wrapTab(root: HTMLElement, shift: boolean, active: Element | null): boolean {
  const items = focusablesIn(root)
  if (items.length === 0) return false
  const first = items[0]!
  const last = items[items.length - 1]!
  if (!shift && (active === last || !root.contains(active))) {
    first.focus()
    return true
  }
  if (shift && (active === first || active === root || !root.contains(active))) {
    last.focus()
    return true
  }
  return false
}

export function wrapTabFromFrame(root: HTMLElement, shift: boolean, frame: HTMLElement | null) {
  const items = focusablesIn(root)
  if (items.length === 0) return
  const at = frame ? items.indexOf(frame) : -1
  const next = shift ? (items[at - 1] ?? items[items.length - 1]) : (items[at + 1] ?? items[0])
  next?.focus()
}

export function useModalFocus(root: React.RefObject<HTMLElement | null>, initial: React.RefObject<HTMLElement | null>) {
  useEffect(() => {
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const dialog = root.current
    const hushed: HTMLElement[] = []
    for (const el of Array.from(document.body.children)) {
      if (el instanceof HTMLElement && el !== dialog && !el.hasAttribute("inert")) {
        el.setAttribute("inert", "")
        hushed.push(el)
      }
    }
    initial.current?.focus()
    return () => {
      for (const el of hushed) el.removeAttribute("inert")
      if (opener && opener.isConnected) opener.focus()
    }
  }, [root, initial])
}
