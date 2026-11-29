import { ScorecardView } from "@/pages/scorecard"
import { useProjectName } from "@/pages/project/shared"

export function ProjectUsagePage() {
  const product = useProjectName()
  return <ScorecardView key={product} product={product} />
}
