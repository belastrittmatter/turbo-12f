import { useState } from "react"
import { useSearchParams } from "react-router"

import type { ScorecardPage } from "@/api/types"
import { DetailedTables, Models, OverTime, Projects, Roles, RuleSuggestions } from "@/components/account/usage-sections"
import { TopBarActions } from "@/components/app-shell"
import type { DayKey } from "@/components/charts"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { SloppinessMonitor } from "@/components/sloppiness-monitor"
import { Headline, plural } from "@/components/telemetry/section"
import { WindowSwitch, windowLabel } from "@/components/telemetry/window-switch"
import { ContributorsTile, TeamRolesTile } from "@/components/team-metrics"
import { ViewSwitch, useDetailed } from "@/components/view-switch"
import { formatDay, formatPercent, formatUsd } from "@/lib/format"
import { usePage } from "@/lib/use-page"

const day = (seconds: number) => formatDay(new Date(seconds * 1000).toISOString().slice(0, 10))

/** Usage across everything the person can see: the total in one sentence, the days as a chart, then where it went. */
export function ScorecardPageView() {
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
          <ViewSwitch />
        </div>
      </TopBarActions>
      <PageHeader title="Usage" description={page.data ? `${day(page.data.from)} to ${day(page.data.to)}. What the factory cost and what it delivered.` : "What the factory cost and what it delivered."} />
      <div className="-mt-2 mb-6 flex flex-wrap items-center gap-2 md:hidden">
        <WindowSwitch base="/usage" days={days} detailed={detailed} />
        <ViewSwitch />
      </div>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const runs = d.totalRuns ?? d.roles.reduce((sum, r) => sum + r.runs, 0)
          const passed = d.roles.reduce((sum, r) => sum + r.passed, 0)
          const waiting = d.proposals.some((p) => p.status === "proposed")
          return (
            <div className="max-w-6xl">
              <Headline>
                {windowLabel(days)}: <strong>{plural(d.requests, "conversation")}</strong>, <strong>{formatUsd(d.usd)}</strong>,{" "}
                <strong>{runs === 0 ? "no runs yet" : `${formatPercent(passed / runs)} of runs passed`}</strong>.
              </Headline>
              {d.proposalErrors && d.proposalErrors.length > 0 && (
                <Alert variant="destructive" className="mb-6">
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
              <OverTime d={d} metric={metric} setMetric={setMetric} />
              <Models d={d} />
              <Projects d={d} detailed={detailed} detailedHref={`/usage?${new URLSearchParams({ days: String(days), view: "detailed" })}`} />
              {(detailed || waiting) && <RuleSuggestions d={d} />}
              {detailed && (
                <>
                  <Roles d={d} />
                  <DetailedTables d={d} />
                  <div className="space-y-6">
                    <ContributorsTile contributors={d.contributors ?? []} />
                    <TeamRolesTile roles={d.teamRoles ?? []} />
                    <SloppinessMonitor />
                  </div>
                </>
              )}
            </div>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
