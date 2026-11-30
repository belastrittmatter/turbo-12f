import { create } from "zustand"

import { api } from "@/api/client"
import type { PeoplePage, PersonView } from "@/api/types"

type People = { byEmail: Record<string, PersonView>; loadedAt: number }

const usePeopleStore = create<People>(() => ({ byEmail: {}, loadedAt: 0 }))

const FRESH_MS = 60_000
let inFlight: Promise<void> | null = null

/** Load who the viewer shares a team with (handles and pictures). Calls within a minute share one answer. */
export function loadPeople(force = false): Promise<void> {
  if (!force && Date.now() - usePeopleStore.getState().loadedAt < FRESH_MS) return Promise.resolve()
  inFlight ??= api
    .get<PeoplePage>("/api/people")
    .then((page) => {
      const byEmail: Record<string, PersonView> = {}
      for (const p of page.people ?? []) byEmail[p.email.toLowerCase()] = p
      usePeopleStore.setState({ byEmail, loadedAt: Date.now() })
    })
    .catch(() => undefined)
    .finally(() => {
      inFlight = null
    })
  return inFlight
}

/** After someone changes their picture or handle, so the next paint shows it. */
export function refreshPeople() {
  return loadPeople(true)
}

export function resetPeople() {
  usePeopleStore.setState({ byEmail: {}, loadedAt: 0 })
}

/** A person's handle and picture, when the viewer may see them. Undefined for someone they share no team with. */
export function usePerson(email: string | undefined): PersonView | undefined {
  const person = usePeopleStore((s) => (email ? s.byEmail[email.toLowerCase()] : undefined))
  return person
}
