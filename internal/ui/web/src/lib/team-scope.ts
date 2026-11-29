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
  const productTeams = useApp((s) => s.home?.productTeams)
  const products = useApp((s) => s.seen)
  return useMemo(() => {
    const list = teams ?? []
    const current = list.find((t) => t.slug === activeTeam) ?? list[0] ?? null
    if (!current) return { teams: list, current, own: [], unassigned: products }
    return {
      teams: list,
      current,
      own: products.filter((p) => productTeams?.[p] === current.slug),
      unassigned: products.filter((p) => !productTeams?.[p]),
    }
  }, [teams, activeTeam, productTeams, products])
}
