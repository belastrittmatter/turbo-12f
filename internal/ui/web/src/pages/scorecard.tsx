import { useState } from "react"
import { useSearchParams } from "react-router"

import type { ScorecardPage } from "@/api/types"
import { Daily, DatabaseUsage, DetailedTables, Models, Projects, RuleSuggestions, Runs, UsageWindow } from "@/components/account/usage-sections"
import { TopBarActions } from "@/components/app-shell"
import type { DayKey } from "@/components/charts"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { SloppinessMonitor } from "@/components/sloppiness-monitor"
import { WindowSwitch } from "@/components/telemetry/window-switch"
import { ContributorsTile, TeamRolesTile } from "@/components/team-metrics"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { usePage } from "@/lib/use-page"

/** Usage across everything the person can see: the totals, the days as a chart, then where it went. */
export function ScorecardPageView() {
  useTopBarViewSwitch()
  const detailed = useDetailed()
  const [params] = useSearchParams()
  const days = Number(params.get("days")) || 30
  const query = new URLSearchParams({ days: String(days) })
  if (detailed) query.set("view", "detailed")
  const page = usePage<ScorecardPage>(`/api/scorecard?${query.toString()}`)
  const [metric, setMetric] = useState<DayKey>("tokens")

  return (
    <PageBody>
      <TopBarActions>
        <div className="hidden items-center gap-2 md:flex">
          <WindowSwitch base="/usage" days={days} detailed={detailed} />
        </div>
      </TopBarActions>
      <PageHeader title="Usage" />
      <div className="-mt-2 mb-6 flex flex-wrap items-center gap-2 md:hidden">
        <WindowSwitch base="/usage" days={days} detailed={detailed} />
      </div>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const waiting = d.proposals.some((p) => p.status === "proposed")
          return (
            <div className="grid gap-4">
              {d.proposalErrors && d.proposalErrors.length > 0 && (
                <Alert variant="destructive">
                  <AlertTitle>Rule suggestions could not be fully loaded or saved</AlertTitle>
                  <AlertDescription>
                    <ul className="list-disc space-y-0.5 pl-4 text-xs">
                      {d.proposalErrors.map((e) => (
                        <li key={e}>{e}</li>
                      ))}
                    </ul>
                  </AlertDescription>
                </Alert>
              )}
              <UsageWindow d={d} days={days} />
              <DatabaseUsage d={d} />
              <Daily d={d} metric={metric} setMetric={setMetric} />
              <div className="grid items-start gap-4 @4xl/main:grid-cols-2">
                <Models d={d} />
                <Runs d={d} />
              </div>
              <Projects d={d} detailed={detailed} detailedHref={`/usage?${new URLSearchParams({ days: String(days), view: "detailed" })}`} />
              {(detailed || waiting) && <RuleSuggestions d={d} />}
              {detailed && (
                <>
                  <DetailedTables d={d} />
                  <ContributorsTile contributors={d.contributors ?? []} />
                  <TeamRolesTile roles={d.teamRoles ?? []} />
                  <SloppinessMonitor />
                </>
              )}
            </div>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
