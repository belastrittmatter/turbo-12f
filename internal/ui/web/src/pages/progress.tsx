import { useCallback, useEffect, useState } from "react"
import { Brain, FlowArrow, Pulse, Rows, ShieldWarning, SquaresFour } from "@phosphor-icons/react"

import type { ProgressPage, TracePage } from "@/api/types"
import { ActivityLog } from "@/components/activity-log"
import { BusyBanner, FailedBanner } from "@/components/banners"
import { FactoryDiagram } from "@/components/factory-diagram"
import { FindingsList, LaneGrid, PipelineSummary, ModelUseTable, SpendTiles } from "@/components/lane-grid"
import { LaneSummaryCard } from "@/components/lane-summary"
import { NeedsYou } from "@/components/needs-you"
import { Loaded, PageSkeleton } from "@/components/page"
import { RequestFrame } from "@/components/request-frame"
import { Tile } from "@/components/ui-kit"
import { apiPath } from "@/lib/request-tabs"
import { useActions } from "@/lib/use-actions"
import { usePage } from "@/lib/use-page"
import { useRequestPage } from "@/lib/use-request"
import { PartRow } from "@/components/part-row"

const tips = {
  flow: "Live map of the conversation from prompt to release. Drag to pan, zoom or open fullscreen, and click any node for details.",
  lanes: "Each part with the steps it went through. Open a part to see what each step did.",
  events: "Every event on this conversation in order. Search or filter, and open a line for its details.",
  grid: "Every part against every step. Hover an icon for the step and its result.",
  parts: "The parts of the plan and where each one stands.",
  summary: "The parts counted by state.",
  roles: "Which AI model each step used and how hard it was asked to think (its reasoning level), with runs, tokens, time and cost. Steps done by a script, with no model, show Script. A default effort is the harness's own level when the factory set none.",
  findings: "Blocking problems found by the checks that are not fixed yet.",
  log: "The latest things that happened on this conversation.",
}

function Activity({ id, bump }: { id: string; bump: number }) {
  const page = usePage<TracePage>(apiPath(id, "trace", true), 5000)
  const refetch = page.refetch

  useEffect(() => {
    if (bump > 0) refetch()
  }, [bump, refetch])

  return (
    <Loaded page={page} skeleton={<PageSkeleton rows={2} />}>
      {(d) => (
        <>
          <Tile id="lanes" info={tips.lanes} title="Parts, step by step" icon={<Rows aria-hidden />}>
            {d.lanes.length === 0 ? (
              <p className="text-muted-foreground text-sm">Nothing has run yet.</p>
            ) : (
              <div className="space-y-3">
                {d.lanes.map((l) => (
                  <LaneSummaryCard key={l.lane} lane={l} />
                ))}
              </div>
            )}
          </Tile>
          <Tile id="events" info={tips.events} title="Every event" icon={<Pulse aria-hidden />}>
            <ActivityLog events={d.events} pageSize={80} />
          </Tile>
        </>
      )}
    </Loaded>
  )
}

export function ProgressTab() {
  const { id, detailed, page } = useRequestPage<ProgressPage>("progress")
  const { pending, run } = useActions(page.refetch)
  const [bump, setBump] = useState(0)
  const refetchPage = page.refetch
  const handleSeqAdvance = useCallback(() => {
    refetchPage()
    setBump((n) => n + 1)
  }, [refetchPage])

  return (
    <RequestFrame id={id} tab="progress" page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={4} />}>
        {(d) => {
          const working = d.busy || d.building
          return (
            <div className="space-y-4">
              {working && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
              <FailedBanner failed={d.failed} />
              <NeedsYou id={id} lanes={d.lanes} access={d.access} working={working} pending={pending} run={run} />
              <Tile id="flow" info={tips.flow} title="Live pipeline" icon={<FlowArrow aria-hidden />}>
                <FactoryDiagram id={id} detailed={detailed} onSeqAdvance={handleSeqAdvance} />
              </Tile>
              <SpendTiles spend={d.spend} extraTries={d.extraTries} />

              {detailed ? (
                <Tile id="grid" info={tips.grid} title="Parts by step" icon={<SquaresFour aria-hidden />}>
                  <LaneGrid steps={d.steps} lanes={d.lanes} />
                </Tile>
              ) : (
                <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_22rem]">
                  <Tile id="parts" info={tips.parts} title="Parts" icon={<SquaresFour aria-hidden />}>
                    <ul className="grid gap-2 [grid-template-columns:repeat(auto-fill,minmax(20rem,1fr))]">
                      {d.lanes.map((l) => (
                        <PartRow key={l.lane} title={l.title} lane={l.lane} state={l.state} reason={l.reason} />
                      ))}
                    </ul>
                  </Tile>
                  <Tile id="summary" info={tips.summary} title="Summary">
                    <PipelineSummary lanes={d.lanes} />
                  </Tile>
                </div>
              )}

              <Tile id="roles" info={tips.roles} title="Models and reasoning" icon={<Brain aria-hidden />}>
                <ModelUseTable roles={d.roles} />
              </Tile>
              <Tile id="findings" info={tips.findings} title="Open blocking findings" icon={<ShieldWarning aria-hidden />}>
                <FindingsList findings={d.openFindings} />
              </Tile>

              {detailed ? (
                <Activity id={id} bump={bump} />
              ) : (
                <Tile id="log" info={tips.log} title="Recent activity" icon={<Pulse aria-hidden />}>
                  <ActivityLog events={d.recent} filters={false} pageSize={12} />
                </Tile>
              )}
            </div>
          )
        }}
      </Loaded>
    </RequestFrame>
  )
}
