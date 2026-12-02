import { useMemo } from "react"

import type { TeamSummary } from "@/api/types"
import { useApp } from "@/lib/store"

export type TeamScope = {
  teams: TeamSummary[]
  current: TeamSummary | null
  own: string[]
  unassigned: string[]
}

export function useTeamScope(): TeamScope {
  const teams = useApp((s) => s.home?.teams)
  const activeTeam = useApp((s) => s.activeTeam)
  const projectTeams = useApp((s) => s.home?.projectTeams)
  const projects = useApp((s) => s.seen)
  return useMemo(() => {
    const list = teams ?? []
    const current = list.find((t) => t.slug === activeTeam) ?? list[0] ?? null
    if (!current) return { teams: list, current, own: [], unassigned: projects }
    return {
      teams: list,
      current,
      own: projects.filter((p) => projectTeams?.[p] === current.slug),
      unassigned: projects.filter((p) => !projectTeams?.[p]),
    }
  }, [teams, activeTeam, projectTeams, projects])
}
