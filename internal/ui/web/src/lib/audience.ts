import { useLayoutEffect, useMemo, useSyncExternalStore } from "react"
import { create } from "zustand"

import { api } from "@/api/client"
import { derivePersona, parseView, resolveView, viewStorageKey, type AudienceView, type Persona, type PersonaFacts } from "@/lib/persona"
import { useApp } from "@/lib/store"

const listeners = new Set<() => void>()
const memory = new Map<string, AudienceView>()

function notify() {
  for (const l of listeners) l()
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  window.addEventListener("storage", listener)
  return () => {
    listeners.delete(listener)
    window.removeEventListener("storage", listener)
  }
}

function readSaved(email: string): AudienceView | null {
  const key = viewStorageKey(email)
  const kept = memory.get(key)
  if (kept) return kept
  try {
    return parseView(localStorage.getItem(key))
  } catch {
    return null
  }
}

function keep(email: string, view: AudienceView) {
  const key = viewStorageKey(email)
  memory.set(key, view)
  try {
    localStorage.setItem(key, view)
  } catch {
    // The choice then lasts only until the page is reloaded.
  }
  notify()
}

/**
 * Remember the viewer's choice. The server keeps the copy that follows the user between browsers; localStorage and
 * memory are an optimistic cache so the next paint already has it. A failed save leaves the choice on this device.
 */
export function saveView(email: string, view: AudienceView) {
  keep(email, view)
  api.post("/api/account/audience", { view }).catch(() => {})
}

// The last server value taken in per user, so a session object that outlives a newer local choice cannot undo it.
const adopted = new Map<string, string>()

/** Take in the choice the server has for this user: it wins over what this browser cached. */
function adoptServerView(email: string, raw: string | undefined) {
  const view = parseView(raw)
  if (!email || !view || adopted.get(email) === view) return
  adopted.set(email, view)
  keep(email, view)
}

export function forgetSavedViews() {
  memory.clear()
  adopted.clear()
  notify()
}

type PersonaSlot = { persona: Persona | null; set: (persona: Persona | null) => void }

/** The persona of the page on screen, so the top bar can offer the switch only where a page honours it. */
export const usePersonaSlot = create<PersonaSlot>((set) => ({ persona: null, set: (persona) => set({ persona }) }))

function useEmail(): string {
  return useApp((s) => (s.session?.signedIn === true ? s.session.email : ""))
}

export function useSavedView(): AudienceView | null {
  const email = useEmail()
  const served = useApp((s) => (s.session?.signedIn === true ? s.session.audienceView : undefined))
  // Layout effects: the choice and the switch must be in place in the commit that shows the page, not one paint later.
  useLayoutEffect(() => {
    adoptServerView(email, served)
  }, [email, served])
  return useSyncExternalStore(
    subscribe,
    () => (email ? readSaved(email) : null),
    () => null,
  )
}

export type Audience = { persona: Persona; view: AudienceView; setView: (view: AudienceView) => void }

/** Derive who is looking from the page's facts, register them for the top-bar switch, and resolve which view to show. */
export function useAudience(facts: PersonaFacts): Audience {
  const email = useEmail()
  const saved = useSavedView()
  const setSlot = usePersonaSlot((s) => s.set)
  const { operator, projectLevel, access, inProject, testing } = facts
  const persona = useMemo(
    () => derivePersona({ operator, projectLevel, access, inProject, testing }),
    [operator, projectLevel, access, inProject, testing],
  )

  useLayoutEffect(() => {
    setSlot(persona)
    return () => setSlot(null)
  }, [persona, setSlot])

  return { persona, view: resolveView(persona, saved), setView: (view) => email && saveView(email, view) }
}
