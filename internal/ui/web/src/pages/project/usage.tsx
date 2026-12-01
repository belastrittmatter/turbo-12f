import { useState } from "react"
import { useSearchParams } from "react-router"

import type { ScorecardPage } from "@/api/types"
import { Daily, DetailedTables, Models, Runs, UsageWindow } from "@/components/account/usage-sections"
import type { DayKey } from "@/components/charts"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { SloppinessMonitor } from "@/components/sloppiness-monitor"
import { WindowSwitch } from "@/components/telemetry/window-switch"
import { ContributorsTile, TeamRolesTile } from "@/components/team-metrics"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { usePage } from "@/lib/use-page"
import { ProjectPageFrame, projectApi, projectPath, useProjectName } from "@/pages/project/shared"

export function ProjectUsagePage() {
  useTopBarViewSwitch()
  const project = useProjectName()
  const detailed = useDetailed()
  const [params] = useSearchParams()
  const days = Number(params.get("days")) || 30
  const query = new URLSearchParams({ days: String(days) })
  if (detailed) query.set("view", "detailed")
  const page = usePage<ScorecardPage>(`${projectApi(project, "usage")}?${query.toString()}`)
  const [metric, setMetric] = useState<DayKey>("tokens")

  if (isTeamOnly(page)) return <TeamOnlyPage project={project} />

  return (
    <PageBody>
      <ProjectPageFrame project={project} title="Usage" actions={<WindowSwitch base={projectPath(project, "usage")} days={days} detailed={detailed} />}>
        <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
          {(d) => (
            <div className="grid gap-4">
              <UsageWindow d={d} days={days} />
              <Daily d={d} metric={metric} setMetric={setMetric} />
              <div className="grid items-start gap-4 @4xl/main:grid-cols-2">
                <Models d={d} />
                <Runs d={d} />
              </div>
              {detailed && (
                <>
                  <DetailedTables d={d} />
                  <ContributorsTile contributors={d.contributors ?? []} />
                  <TeamRolesTile roles={d.teamRoles ?? []} />
                  <SloppinessMonitor project={project} />
                </>
              )}
            </div>
          )}
        </Loaded>
      </ProjectPageFrame>
    </PageBody>
  )
}
