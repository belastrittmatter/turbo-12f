import { useMemo } from "react"

import type { TeamSummary } from "@/api/types"
import { useApp } from "@/lib/store"

export type TeamScope = {
  teams: TeamSummary[]
  /** The selected team: the saved choice if the user still belongs to it, else their first team; null with no team. */
  current: TeamSummary | null
  /** Projects of the selected team. */
  own: string[]
  /** Projects in no team; they stay visible next to the selected team's own. */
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
