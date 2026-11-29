import type { BoardPage, ProjectMetricsPage, TimelinePage } from "@/api/types"
import { projectApi } from "@/pages/project/shared"
import { usePage, type Page } from "@/lib/use-page"

export type MetricsRange = "7d" | "30d" | "90d"

/** Spans, human waits and totals for one conversation. */
export function useTimeline(id: string): Page<TimelinePage> {
  return usePage<TimelinePage>(`/api/c/${encodeURIComponent(id)}/timeline`, 15000)
}

export function useProjectMetrics(project: string, range: MetricsRange = "30d"): Page<ProjectMetricsPage> {
  return usePage<ProjectMetricsPage>(`${projectApi(project, "metrics")}?range=${range}`, 30000)
}

export function useBoard(project: string): Page<BoardPage> {
  return usePage<BoardPage>(projectApi(project, "board"), 30000)
}
