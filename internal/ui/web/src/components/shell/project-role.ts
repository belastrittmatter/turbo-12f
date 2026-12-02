import type { ProjectRole } from "@/lib/persona"
import { useApp } from "@/lib/store"

export function useProjectRole(project: string): ProjectRole | "" {
  const own = useApp((s) => s.home?.projectStats.find((p) => p.name === project)?.role)
  const teamRole = useApp((s) => {
    const slug = s.home?.projectTeams?.[project]
    return slug ? s.home?.teams?.find((t) => t.slug === slug)?.role : undefined
  })
  return own || teamRole || ""
}
