import { create } from "zustand"

import type { Home, NotificationItem, PageBase, RequestRepository, RequestSource, Session } from "@/api/types"
import { clearCache } from "@/lib/cache"
import {
  applyScheme,
  readThemePref,
  resolveScheme,
  saveThemePref,
  watchSystemScheme,
  type ColorScheme,
  type ThemePref,
} from "@/lib/theme"

let seenClock = 0

export function nextSeenSeq(): number {
  return ++seenClock
}

function sameStrings(a: readonly string[], b: readonly string[]): boolean {
  if (a === b) return true
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) {
    if (a[i] !== b[i]) return false
  }
  return true
}

function sameSource(a: RequestSource | undefined, b: RequestSource | undefined): boolean {
  if (a === b) return true
  if (!a || !b) return false
  return a.ref === b.ref && a.url === b.url && a.title === b.title && a.state === b.state && a.author === b.author
}

function sameSources(a: readonly RequestSource[] | undefined, b: readonly RequestSource[] | undefined): boolean {
  if (a === b) return true
  if (!a || !b) return (!a || a.length === 0) && (!b || b.length === 0)
  if (a.length !== b.length) return false
  for (let i = 0; i < a.length; i++) {
    if (!sameSource(a[i], b[i])) return false
  }
  return true
}

function sameRepository(a: RequestRepository | undefined, b: RequestRepository | undefined): boolean {
  if (a === b) return true
  if (!a || !b) return false
  return a.slug === b.slug && a.url === b.url && a.defaultBranch === b.defaultBranch
}

function sameHead(a: RequestHead | undefined, b: RequestHead): boolean {
  if (a === b) return true
  if (!a) return false
  return (
    a.title === b.title &&
    a.fullTitle === b.fullTitle &&
    a.now === b.now &&
    a.state === b.state &&
    a.waitPaused === b.waitPaused &&
    a.project === b.project &&
    a.maxIssues === b.maxIssues &&
    sameRepository(a.repository, b.repository) &&
    sameSource(a.source, b.source) &&
    sameSources(a.sources, b.sources)
  )
}

export type RequestHead = Pick<PageBase, "title" | "fullTitle" | "now" | "state" | "waitPaused" | "project" | "repository" | "source" | "sources" | "maxIssues">
type AppState = {
  session: Session | null
  setSession: (session: Session) => void
  themePref: ThemePref
  scheme: ColorScheme
  setThemePref: (pref: ThemePref) => void
  commandOpen: boolean
  setCommandOpen: (open: boolean) => void
  home: Home | null
  homeAt: number
  homeEpoch: number
  setHome: (home: Home, seq?: number) => void
  updateHomeNotifications: (updater: (items: NotificationItem[]) => NotificationItem[]) => void
  activeTeam: string | null
  setActiveTeam: (slug: string | null) => void
  seen: string[]
  seenSeq: number
  setSeen: (seen: string[], epoch: number, seq?: number) => void
  heads: Record<string, RequestHead>
  setHead: (id: string, head: RequestHead) => void
}

const initialPref = readThemePref()

const activeTeamKey = "t12:active-team"

function readActiveTeam(): string | null {
  try {
    return localStorage.getItem(activeTeamKey)
  } catch {
    return null
  }
}

function saveActiveTeam(slug: string | null) {
  try {
    if (slug) localStorage.setItem(activeTeamKey, slug)
    else localStorage.removeItem(activeTeamKey)
  } catch {
    // The choice then lasts only for this page load.
  }
}

const clearedCache = {
  home: null as Home | null,
  homeAt: 0,
  activeTeam: readActiveTeam(),
  seen: [] as string[],
  seenSeq: 0,
  commandOpen: false,
  heads: {} as Record<string, RequestHead>,
}

function clearedState(s: AppState, session: Session | null) {
  clearCache()
  return {
    ...clearedCache,
    session,
    homeEpoch: s.homeEpoch + 1,
  }
}

export const useApp = create<AppState>((set) => ({
  ...clearedCache,
  session: null,
  setSession: (session) =>
    set((s) => {
      const sameUser = s.session?.signedIn && session.signedIn && s.session.email === session.email
      if (!session.signedIn || (s.session?.signedIn && !sameUser)) {
        return clearedState(s, session)
      }
      return { session }
    }),
  themePref: initialPref,
  scheme: resolveScheme(initialPref),
  setThemePref: (pref) => {
    saveThemePref(pref)
    const scheme = resolveScheme(pref)
    applyScheme(scheme)
    set({ themePref: pref, scheme })
  },
  setCommandOpen: (commandOpen) => set({ commandOpen }),
  homeEpoch: 0,
  setHome: (home, seq = nextSeenSeq()) =>
    set((s) => {
      const homeAt = Date.now()
      if (seq <= s.seenSeq) return { home, homeAt }
      return {
        home,
        homeAt,
        seen: sameStrings(s.seen, home.seen) ? s.seen : home.seen,
        seenSeq: seq,
      }
    }),
  updateHomeNotifications: (updater) =>
    set((s) => {
      if (!s.home) return s
      const cur: NotificationItem[] = s.home.notifications ?? [
        ...s.home.inbox.map((i) => ({
          id: `inbox:${i.request}:${i.what}`,
          kind: "needs" as const,
          request: i.request,
          title: i.title,
          what: i.what,
          read: false,
        })),
        ...s.home.testing.map((id) => ({
          id: `testing:${id}`,
          kind: "testing" as const,
          request: id,
          title: id,
          what: "Bug bash invitation",
          read: false,
        })),
      ]
      const next = updater(cur)
      return {
        home: {
          ...s.home,
          notifications: next,
        },
      }
    }),
  setActiveTeam: (activeTeam) => {
    saveActiveTeam(activeTeam)
    set({ activeTeam })
  },
  setSeen: (seen, epoch, seq = nextSeenSeq()) =>
    set((s) => {
      if (epoch !== s.homeEpoch || seq <= s.seenSeq) return s
      if (sameStrings(s.seen, seen)) return { seenSeq: seq }
      return { seen, seenSeq: seq }
    }),
  setHead: (id, head) => set((s) => (sameHead(s.heads[id], head) ? s : { heads: { ...s.heads, [id]: head } })),
}))

export function resetAppStore(session: Session | null = null) {
  useApp.setState((s) => clearedState(s, session))
}

applyScheme(useApp.getState().scheme)
watchSystemScheme(() => {
  if (useApp.getState().themePref !== "system") return
  const scheme = resolveScheme("system")
  applyScheme(scheme)
  useApp.setState({ scheme })
})
