import { create } from "zustand"

import { api } from "@/api/client"
import type { PeoplePage, PersonView } from "@/api/types"

type People = { byEmail: Record<string, PersonView>; loadedAt: number }

const usePeopleStore = create<People>(() => ({ byEmail: {}, loadedAt: 0 }))

const FRESH_MS = 60_000
let inFlight: Promise<void> | null = null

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

export function refreshPeople() {
  return loadPeople(true)
}

export function resetPeople() {
  usePeopleStore.setState({ byEmail: {}, loadedAt: 0 })
}

export function usePerson(email: string | undefined): PersonView | undefined {
  const person = usePeopleStore((s) => (email ? s.byEmail[email.toLowerCase()] : undefined))
  return person
}
