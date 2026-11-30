import type { TeamRole } from "@/api/types"
import type { ProjectRole } from "@/lib/persona"
import { useApp } from "@/lib/store"

const teamRoles: readonly string[] = ["owner", "member", "viewer", "client"] satisfies TeamRole[]

/**
 * The viewer's role for a project, as far as the home payload tells: an Operator, else their role in the team that
 * owns the project, else the client level the project was shared at. "" when nothing says.
 */
export function useProjectRole(project: string): ProjectRole | "" {
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const teamRole = useApp((s) => {
    const slug = s.home?.projectTeams?.[project]
    return slug ? s.home?.teams?.find((t) => t.slug === slug)?.role : undefined
  })
  const level = useApp((s) => s.home?.projectStats.find((p) => p.name === project)?.level)
  if (operator) return "operator"
  if (teamRole && teamRoles.includes(teamRole)) return teamRole as TeamRole
  return level === "client" ? "client" : ""
}
