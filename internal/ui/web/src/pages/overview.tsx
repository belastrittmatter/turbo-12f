import NumberFlow from "@number-flow/react"
import { ArrowRight, Brain, ChartBar, ChartLineUp, Eye, FlowArrow, Gauge as GaugeIcon, Hammer, Pulse, Rows, Scales, ShieldWarning } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { OverviewPage } from "@/api/types"
import { ActivityLog } from "@/components/activity-log"
import { BusyBanner, FailedBanner } from "@/components/banners"
import { BarList, Gauge } from "@/components/charts"
import { FactoryDiagram } from "@/components/factory-diagram"
import { FindingsList, LaneGrid, ModelUseTable, PipelineSummary } from "@/components/lane-grid"
import { NeedsYou } from "@/components/needs-you"
import { Loaded, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { RequestFrame } from "@/components/request-frame"
import { toneClasses } from "@/components/status"
import { PartRow } from "@/components/part-row"
import { TimelineTile } from "@/components/timeline-tile"
import { BentoGrid, Meter, Tile } from "@/components/ui-kit"
import { formatCost } from "@/lib/cost"
import { formatDuration, formatNumber } from "@/lib/format"
import { conversationPath } from "@/lib/request-tabs"
import { stepLabel } from "@/lib/steps"
import { useApp } from "@/lib/store"
import { useActions, type RunAction } from "@/lib/use-actions"
import { useRequestPage } from "@/lib/use-request"
import { cn } from "@/lib/utils"
import { ClientConversationView } from "@/components/views/client-conversation"
import { FactoryConversationPanels } from "@/components/views/factory-conversation"
import { useAudience } from "@/lib/audience"
import { factoryLayout } from "@/lib/persona"

const tips = {
  status: "What the factory is doing now, the current conversation state, and release readiness.",
  flow: "Live preview focused on what is running now, or zoomed out once finished. Drag to pan, click any node to inspect, or open the full map under Evidence.",
  pipeline: "How many parts of the plan are in each state, plus criteria shipped.",
  findings: "Blocking problems found by the checks that are not fixed yet.",
  verification: "Bug bash progress and decisions the factory resolved on its own.",
  recent: "The latest things that happened on this conversation.",
  spend: "Tokens, cost, active work time, and how token effort breaks down by role.",
  quality: "How many problems the factory caught before release. Higher is better.",
  models: "Which AI model each step used and how hard it was asked to think (its reasoning level), with runs, tokens, time and cost. Steps done by a script, with no model, show Script. A default effort is the harness's own level when the factory set none.",
  grid: "Every part against every step. Hover an icon for the step and its result.",
  parts: "The parts of the plan and where each one stands.",
}

function More({ to, children }: { to: string; children: string }) {
  return (
    <Link to={to} className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 inline-flex items-center gap-1 rounded text-xs outline-none focus-visible:ring-2">
      {children} <ArrowRight className="size-3" aria-hidden />
    </Link>
  )
}

const releaseText: Record<OverviewPage["release"]["state"], string> = {
  none: "Nothing to release yet",
  red: "Not ready to release",
  green: "Ready to release",
  delivered: "Released",
}

export function OverviewTab() {
  const { id, detailed, page } = useRequestPage<OverviewPage>("overview")
  const { pending, run } = useActions(page.refetch)

  const refetch = page.refetch

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={4} />}>
        {(d) => <OverviewBody id={id} detailed={detailed} d={d} pending={pending} run={run} refetch={refetch} />}
      </Loaded>
    </RequestFrame>
  )
}

function OverviewBody({ id, detailed, d, pending, run, refetch }: { id: string; detailed: boolean; d: OverviewPage; pending: boolean; run: RunAction; refetch: () => void }) {
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const testing = useApp((s) => s.home?.testing.includes(id) ?? false)
  const audience = useAudience({ operator, access: d.access, inProject: d.project !== "", testing })
  const layout = factoryLayout(audience.persona)
  const ops = layout === "operator"
  const lead = layout === "lead"
  const checks = layout === "checks"

  if (audience.view === "client") return <ClientConversationView id={id} d={d} detailed={detailed} pending={pending} run={run} />

          const working = d.busy || d.building
          const factory = conversationPath(id, "evidence/factory", detailed)
          const signoff = conversationPath(id, "signoff", detailed)
          const gateTone = d.release.state === "red" ? toneClasses.danger : d.release.state === "none" ? toneClasses.neutral : toneClasses.success
          const roleSpend = d.roles
            .map((r) => ({
              label: stepLabel(r.role),
              value: r.models.reduce((sum, m) => sum + m.tokens, 0),
              tone: "bg-blue-500",
            }))
            .filter((r) => r.value > 0)
            .sort((a, b) => b.value - a.value)
            .slice(0, 5)
          const bb = d.bugbash
          const bbTotal = bb ? Math.max(1, bb.total) : 1
          const bbPassPct = bb ? Math.round((bb.pass / bbTotal) * 100) : 0
          const bbFailPct = bb ? Math.round((bb.fail / bbTotal) * 100) : 0

          return (
            <div>
              {working && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
              <FailedBanner failed={d.failed} />
              <NeedsYou id={id} lanes={d.lanes} access={d.access} working={working} pending={pending} run={run} />
              <FactoryConversationPanels layout={layout} id={id} d={d} />
              <BentoGrid>
                <Tile id="status" info={tips.status} title="Status" icon={<Pulse aria-hidden />} action={<More to="#flow">Live map</More>} className="md:col-span-6 xl:col-span-7">
                  <p className="font-serif text-2xl leading-snug text-balance md:text-3xl">{d.now || "Waiting for the first update."}</p>
                  <div className="flex flex-wrap items-center gap-2">
                    <Badge variant="secondary" className="h-6 px-2.5 text-xs capitalize">{d.state}</Badge>
                    {d.access.run && d.bound && !working && (
                      <Button size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/build`, {}, "The build has started.")}>
                        <Hammer aria-hidden /> Build it
                      </Button>
                    )}
                    {d.bound &&
                      (d.preview.running ? (
                        <Button variant="ghost" size="sm" render={<a href={d.preview.url} target="_blank" rel="noopener noreferrer" />}>
                          <Eye aria-hidden /> Open the preview
                        </Button>
                      ) : d.preview.other ? (
                        <span className="text-muted-foreground text-xs">A preview of {d.preview.other} holds the port.</span>
                      ) : (
                        <Button variant="ghost" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/preview`, {}, "The preview is starting.")}>
                          <Eye aria-hidden /> Open the blog
                        </Button>
                      ))}
                  </div>
                  {d.preview.failed && <p className="text-danger text-sm">The blog did not start: {d.preview.failed}</p>}
                  {d.authorship && <p className="text-muted-foreground text-xs">{d.authorship}</p>}
                  <div className="mt-auto space-y-1.5 border-t pt-3">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <p className="flex items-center gap-2 text-sm font-medium">
                        <span aria-hidden className={cn("size-2.5 rounded-full", gateTone.dot)} />
                        {releaseText[d.release.state]}
                        {d.release.standing && (
                          <span className="text-muted-foreground font-normal">· {d.release.standing}</span>
                        )}
                      </p>
                      <More to={signoff}>Sign-off</More>
                    </div>
                    {d.release.reasons.length > 0 && (
                      <ul className="text-muted-foreground list-disc space-y-0.5 pl-5 text-xs">
                        {d.release.reasons.slice(0, 2).map((r) => (
                          <li key={r} className="text-pretty">{r}</li>
                        ))}
                      </ul>
                    )}
                  </div>
                </Tile>

                <Tile id="pipeline" info={tips.pipeline} title="Parts" icon={<ChartLineUp aria-hidden />} action={<More to={factory}>Inside the factory</More>} className="md:col-span-6 xl:col-span-5">
                  <PipelineSummary lanes={d.lanes} />
                  {d.outcomes && (
                    <div className="mt-auto space-y-2 border-t pt-3">
                      <div className="flex items-center justify-between text-xs tabular-nums">
                        <span className="text-muted-foreground">Criteria shipped</span>
                        <span className="font-medium">
                          {formatNumber(d.outcomes.criteriaMet)} of {formatNumber(d.outcomes.criteriaTotal)}
                        </span>
                      </div>
                      <Meter value={d.outcomes.criteriaMet} max={Math.max(1, d.outcomes.criteriaTotal)} tone="bg-emerald-500" />
                      <div className="flex items-center justify-between text-xs">
                        <span className="text-muted-foreground">Advisory slop</span>
                        <Badge variant="outline" className="tabular-nums">
                          {d.outcomes.advisorySlopCount === 0 ? "0 findings" : formatNumber(d.outcomes.advisorySlopCount)}
                        </Badge>
                      </div>
                    </div>
                  )}
                </Tile>

                {d.warnings && d.warnings.length > 0 && (
                  <Alert variant="destructive" className="md:col-span-6 xl:col-span-12">
                    <ShieldWarning aria-hidden />
                    <AlertTitle>Checks or guardrail records incomplete</AlertTitle>
                    <AlertDescription>
                      <ul className="list-disc space-y-0.5 pl-4 text-xs">
                        {d.warnings.map((w) => <li key={w}>{w}</li>)}
                      </ul>
                    </AlertDescription>
                  </Alert>
                )}

                {!checks && (
                <Tile id="flow" info={tips.flow} title="Live pipeline" icon={<FlowArrow aria-hidden />} action={<More to={factory}>Open full map</More>} className="md:col-span-6 xl:col-span-12">
                  <FactoryDiagram id={id} detailed={false} variant="preview" onSeqAdvance={refetch} />
                </Tile>
                )}

                <TimelineTile id={id} className="md:col-span-6 xl:col-span-12" />

                {!checks && d.lanes.length > 0 && (
                  <Tile id="parts" info={tips.parts} title="Part by part" icon={<Rows aria-hidden />} className="md:col-span-6 xl:col-span-12">
                    <ul className="grid gap-2 [grid-template-columns:repeat(auto-fill,minmax(20rem,1fr))]">
                      {d.lanes.map((l) => (
                        <PartRow key={l.lane} title={l.title} lane={l.lane} state={l.state} reason={l.reason} />
                      ))}
                    </ul>
                  </Tile>
                )}

                <Tile id="quality" info={tips.quality} title="Quality" icon={<GaugeIcon aria-hidden />} action={operator ? <More to={conversationPath(id, "signoff?section=quality", detailed)}>Open</More> : undefined} className="md:col-span-3 xl:col-span-4">
                  <Gauge value={d.quality.catchRate} label="catch rate" />
                  <div className="mt-auto grid grid-cols-3 divide-x rounded-lg border py-2.5 text-center text-xs tabular-nums">
                    <div className="px-2">
                      <p className="text-muted-foreground">Found</p>
                      <p className="mt-0.5 text-base font-semibold">{d.quality.found.toLocaleString("en-US")}</p>
                    </div>
                    <div className="px-2">
                      <p className="text-muted-foreground">Escaped</p>
                      <p className="mt-0.5 text-base font-semibold">{d.quality.escaped.toLocaleString("en-US")}</p>
                    </div>
                    <div className="px-2">
                      <p className="text-muted-foreground">Questions</p>
                      <p className="mt-0.5 text-base font-semibold">{d.quality.questions.toLocaleString("en-US")}</p>
                    </div>
                  </div>
                </Tile>

                <Tile id="verification" info={tips.verification} title="Bug bash & decisions" icon={<Scales aria-hidden />} className="md:col-span-3 xl:col-span-4">
                  <div className="space-y-2">
                    <div className="flex items-center justify-between text-xs">
                      <span className="font-medium">Bug bash</span>
                      <More to={conversationPath(id, "signoff?section=bugbash", detailed)}>Open</More>
                    </div>
                    {bb ? (
                      <div className="space-y-2">
                        <p className="text-muted-foreground text-sm">
                          <span className="text-foreground text-2xl font-semibold tabular-nums">
                            <NumberFlow value={bb.tried} locales="en-US" />
                          </span>{" "}
                          of <NumberFlow value={bb.total} locales="en-US" /> steps tried
                        </p>
                        <div className="bg-muted flex h-2.5 w-full overflow-hidden rounded-full" role="img" aria-label={`${bb.pass} pass, ${bb.fail} fail`}>
                          <div className="bg-emerald-500 h-full" style={{ width: `${bbPassPct}%` }} />
                          <div className="bg-red-500 h-full" style={{ width: `${bbFailPct}%` }} />
                        </div>
                        <p className="text-muted-foreground text-xs tabular-nums">
                          {bb.pass.toLocaleString("en-US")} pass · {bb.fail.toLocaleString("en-US")} fail · {bb.bugs.toLocaleString("en-US")} bugs reported
                        </p>
                      </div>
                    ) : (
                      <p className="text-muted-foreground text-sm">No bug bash yet.</p>
                    )}
                  </div>
                  <div className="mt-auto space-y-2 border-t pt-3">
                    <div className="flex items-center justify-between text-xs">
                      <span className="font-medium">Decisions</span>
                      <More to={conversationPath(id, "evidence/decisions", detailed)}>Open</More>
                    </div>
                    <p className="text-muted-foreground text-sm">
                      <span className="text-foreground text-xl font-semibold tabular-nums">{d.decisions.chosen.toLocaleString("en-US")}</span> of {d.decisions.total.toLocaleString("en-US")} chosen for you
                    </p>
                    <Meter value={d.decisions.chosen} max={Math.max(1, d.decisions.total)} tone="bg-blue-500" />
                  </div>
                </Tile>

                {ops && (
                <Tile id="spend" info={tips.spend} title="Spend & role effort" icon={<ChartBar aria-hidden />} className="md:col-span-6 xl:col-span-4">
                  <div className="grid grid-cols-2 gap-x-4 gap-y-2.5 rounded-lg border p-3 text-xs tabular-nums">
                    <div>
                      <p className="text-muted-foreground">Tokens used</p>
                      <p className="mt-0.5 text-base font-semibold">{formatNumber(d.spend.tokens)}</p>
                    </div>
                    <div>
                      <p className="text-muted-foreground">Cost</p>
                      <p className="mt-0.5 text-base font-semibold">{formatCost(d.spend.usd, d.costSource)}</p>
                    </div>
                    <div>
                      <p className="text-muted-foreground">Work time</p>
                      <p className="mt-0.5 text-base font-semibold">{formatDuration(d.spend.seconds)}</p>
                    </div>
                    <div>
                      <p className="text-muted-foreground">Extra tries used</p>
                      <p className="mt-0.5 text-base font-semibold">{formatNumber(d.extraTries)}</p>
                    </div>
                  </div>
                  <BarList rows={roleSpend} empty="No spend yet." />
                </Tile>
                )}

                {!lead && (
                <Tile id="findings" info={tips.findings} title="Open blocking findings" icon={<ShieldWarning aria-hidden />} action={<More to={factory}>Details</More>} className="md:col-span-3 xl:col-span-5">
                  <FindingsList findings={d.openFindings.slice(0, 4)} />
                  {d.openFindings.length > 4 && <p className="text-muted-foreground text-xs">and {(d.openFindings.length - 4).toLocaleString("en-US")} more</p>}
                </Tile>
                )}

                <Tile id="recent" info={tips.recent} title="Recent activity" icon={<Pulse aria-hidden />} action={<More to={conversationPath(id, "evidence/logs", detailed)}>All activity</More>} className="md:col-span-3 xl:col-span-7">
                  {d.recent.length === 0 ? <p className="text-muted-foreground text-sm">Nothing has happened yet.</p> : <ActivityLog events={d.recent} filters={false} pageSize={8} />}
                </Tile>

                {ops && (
                <Tile id="models" info={tips.models} title="Models and reasoning" icon={<Brain aria-hidden />} action={<More to={factory}>Inside the factory</More>} className="md:col-span-6 xl:col-span-12">
                  <ModelUseTable roles={d.roles} />
                </Tile>
                )}
              </BentoGrid>

              {detailed && (
                <div className="mt-4">
                  <Tile id="grid" info={tips.grid} title="Parts by step" icon={<ChartLineUp aria-hidden />}>
                    <LaneGrid steps={d.steps} lanes={d.lanes} />
                  </Tile>
                </div>
              )}
            </div>
          )
}
