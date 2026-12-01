import { api } from "@/api/client"
import { refreshLive, subscribeLive, useLive, type Live } from "@/api/live"
import type { ApprovalsPage, CommandDecision, ModeId, ModePage, ObserverPage } from "@/api/types"

export const paths = { mode: "/api/mode", approvals: "/api/approvals", observer: "/api/observer" } as const

const pollMs = 10000
const modePollMs = 15000

export const useMode = (): Live<ModePage> => useLive<ModePage>(paths.mode, modePollMs)
export const useApprovals = (): Live<ApprovalsPage> => useLive<ApprovalsPage>(paths.approvals, pollMs)
export const useObserver = (): Live<ObserverPage> => useLive<ObserverPage>(paths.observer, pollMs)
export const subscribeObserver = (onUpdate: (snap: Live<ObserverPage>) => void): (() => void) => subscribeLive<ObserverPage>(paths.observer, pollMs, onUpdate)

export async function setMode(mode: ModeId) {
  try {
    await api.post(paths.mode, { mode })
  } finally {
    refreshLive(paths.mode)
  }
}

export async function decideCommand(id: string, decision: CommandDecision, reason: string) {
  try {
    await api.post(`${paths.approvals}/${encodeURIComponent(id)}`, { decision, reason })
  } finally {
    refreshLive(paths.approvals)
  }
}

export type ObserverScope = {
  projects?: string[]
  conversations?: string[]
}

export async function setObserver(on: boolean, scope?: ObserverScope) {
  try {
    const form: Record<string, string | string[]> = { on: String(on) }
    if (on && scope) {
      if (scope.projects && scope.projects.length > 0) form.projects = scope.projects
      if (scope.conversations && scope.conversations.length > 0) form.conversations = scope.conversations
    }
    await api.post(paths.observer, form)
  } finally {
    refreshLive(paths.observer)
  }
}
