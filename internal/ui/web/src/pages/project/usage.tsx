import { ScorecardView } from "@/pages/scorecard"
import { useProjectName } from "@/pages/project/shared"

export function ProjectUsagePage() {
  const project = useProjectName()
  return <ScorecardView key={project} project={project} />
}
