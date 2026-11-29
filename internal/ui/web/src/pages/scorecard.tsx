import { ChartBar, ChatCircleText, Clock, CurrencyDollar, Cpu, Folder, Lightning } from "@phosphor-icons/react"
import { useState } from "react"
import { Link, useSearchParams } from "react-router"

import type { ScorecardPage } from "@/api/types"
import { formatModelName, harnessLabel } from "@/components/agent-tile"
import { TopBarActions } from "@/components/app-shell"
import { BarList, DaysChart, ModelShareChart, StackedRoles, type DayChartType, type DayKey } from "@/components/charts"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Card } from "@/components/optics/card"
import { ScrollRegion } from "@/components/scroll-region"
import { SloppinessMonitor } from "@/components/sloppiness-monitor"
import { StepLabel } from "@/components/step-name"
import { ContributorsTile, TeamRolesTile } from "@/components/team-metrics"
import { BentoGrid, Chips, ClampText, Meter, StatTile, Tile } from "@/components/ui-kit"
import { ViewSwitch, useDetailed } from "@/components/view-switch"
import { formatDay, formatDuration, formatNumber, formatPercent, formatUsd } from "@/lib/format"
import { formatReasoning } from "@/lib/reasoning"
import { stat } from "@/lib/tips"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"

const tips = {
  days: "Daily tokens, API spend, or conversation count across the selected window. Switch metric or chart style.",
  models: "Token and spend distribution broken down by AI harness, model, and reasoning level.",
  projects: "Usage and delivery output grouped per project or repository.",
  proposals: "Changes to the factory's rules that the numbers suggest, with their status.",
  roles: "How each role's runs ended in this time window: passed, failed or blocked.",
  causes: "Why work had to be escalated to a person, and how often.",
  table: "Detailed performance, token count, and execution time per factory role.",
  outcomes: "Decisions the factory made that people later changed, with the reason.",
}

const windows = [7, 30, 90]

const statusTone: Record<string, "default" | "secondary" | "outline" | "destructive"> = {
  approved: "default",
  applied: "default",
  proposed: "secondary",
  pending: "secondary",
  rejected: "destructive",
}

function HeroMetricCard({
  label,
  value,
  sub,
  icon,
}: {
  label: string
  value: string
  sub: string
  icon: React.ReactNode
}) {
  return (
    <Card className="gap-1.5 p-4">
      <div className="text-muted-foreground flex items-center justify-between gap-2 text-xs font-medium">
        <span>{label}</span>
        {icon}
      </div>
      <p className="font-serif text-2xl font-semibold tracking-tight tabular-nums sm:text-3xl">{value}</p>
      <p className="text-muted-foreground text-xs tabular-nums">{sub}</p>
    </Card>
  )
}

export function ScorecardView({ project }: { project?: string }) {
  const detailed = useDetailed()
  const [params] = useSearchParams()
  const days = Number(params.get("days")) || 30
  const query = new URLSearchParams({ days: String(days) })
  if (detailed) query.set("view", "detailed")
  const base = project ? `/p/${encodeURIComponent(project)}/usage` : "/usage"
  const apiBase = project ? `/api/p/${encodeURIComponent(project)}/usage` : "/api/scorecard"
  const page = usePage<ScorecardPage>(`${apiBase}?${query.toString()}`)
  const [metric, setMetric] = useState<DayKey>("tokens")
  const [chartType, setChartType] = useState<DayChartType>("area")

  return (
    <PageBody>
      <TopBarActions>
        <nav aria-label="Time window" className="bg-muted/60 inline-flex rounded-lg border p-0.5">
          {windows.map((w) => {
            const q = new URLSearchParams({ days: String(w) })
            if (detailed) q.set("view", "detailed")
            return (
              <Link
                key={w}
                to={`${base}?${q.toString()}`}
                replace
                aria-current={w === days ? "true" : undefined}
                className={cn(
                  "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 rounded-md px-3 py-1 text-xs font-medium outline-none transition-colors focus-visible:ring-2",
                  w === days && "bg-background text-foreground shadow-sm ring-1 ring-black/5 dark:ring-white/10",
                )}
              >
                {w} days
              </Link>
            )
          })}
        </nav>
        <ViewSwitch />
      </TopBarActions>
      <PageHeader
        title="Usage"
        description={
          page.data
            ? `${project ? `${project}: ` : ""}${formatDay(new Date(page.data.from * 1000).toISOString().slice(0, 10))} to ${formatDay(new Date(page.data.to * 1000).toISOString().slice(0, 10))}: tokens, spend, compute time, and delivery metrics.`
            : "Tokens, spend, compute time, and delivery metrics."
        }
      />
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const passRate = (r: ScorecardPage["roles"][number]) => (r.runs > 0 ? r.passed / r.runs : 0)
          const totalRuns = d.totalRuns ?? d.roles.reduce((sum, r) => sum + r.runs, 0)
          const totalPassed = d.roles.reduce((sum, r) => sum + r.passed, 0)
          const overallPassRate = totalRuns > 0 ? totalPassed / totalRuns : null
          const activeDays = d.activeDays ?? d.byDay.filter((x) => x.requests > 0 || x.tokens > 0).length
          const avgTokensPerReq = d.avgTokensPerReq ?? (d.requests > 0 ? Math.round(d.tokens / d.requests) : 0)
          const avgUsdPerReq = d.avgUsdPerReq ?? (d.requests > 0 ? d.usd / d.requests : 0)
          const releaseRate = d.requests > 0 ? d.released / d.requests : 0
          const usdPerMillion = d.tokens > 0 ? (d.usd / d.tokens) * 1_000_000 : 0

          const modelRows = (d.models ?? []).map((m) => ({
            label: [harnessLabel(m.harness), m.model ? formatModelName(m.model) : "Default", m.thinking ? formatReasoning(m.thinking) : ""].filter(Boolean).join(" · "),
            tokens: m.tokens,
            usd: m.usd,
            runs: m.runs,
          }))

          const projectRows = d.projects ?? []
          const peakDayValue = d.byDay.reduce((best, item) => Math.max(best, item[metric]), 0)
          const dailyAverage = d.byDay.length > 0 ? d.byDay.reduce((sum, item) => sum + item[metric], 0) / d.byDay.length : 0

          return (
            <div className="space-y-4">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4">
                <HeroMetricCard
                  label="Total Spend"
                  value={formatUsd(d.usd)}
                  sub={`${formatUsd(avgUsdPerReq)}/conv · ${usdPerMillion > 0 ? `${formatUsd(usdPerMillion)}/1M tok` : "n/a"}`}
                  icon={<CurrencyDollar className="text-muted-foreground size-4" aria-hidden />}
                />
                <HeroMetricCard
                  label="Tokens Consumed"
                  value={formatNumber(d.tokens)}
                  sub={`${formatNumber(avgTokensPerReq)} avg/conv · ${formatNumber(activeDays)} active day${activeDays === 1 ? "" : "s"}`}
                  icon={<Lightning className="text-muted-foreground size-4" aria-hidden />}
                />
                <HeroMetricCard
                  label="Conversations & Shipped"
                  value={`${formatNumber(d.requests)} chats`}
                  sub={`${formatNumber(d.released)} released (${formatPercent(releaseRate)}) · ${formatNumber(d.merged)} merged`}
                  icon={<ChatCircleText className="text-muted-foreground size-4" aria-hidden />}
                />
                <HeroMetricCard
                  label="Agent Runs & Compute"
                  value={`${formatNumber(totalRuns)} runs`}
                  sub={`${formatDuration(d.seconds)} work time · ${overallPassRate === null ? "no role runs" : `${formatPercent(overallPassRate)} pass rate`}`}
                  icon={<Clock className="text-muted-foreground size-4" aria-hidden />}
                />
              </div>

              <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
                <StatTile compact label="Criteria shipped" info={stat["Criteria shipped"]} value={d.criteriaMet ?? 0} hint={`of ${formatNumber(d.criteriaTotal ?? 0)} planned`} />
                <StatTile compact label="Catch rate" info={stat["Catch rate"]} text={d.catchRate == null ? "n/a" : formatPercent(d.catchRate)} hint={`${formatNumber(d.foundDefects ?? 0)} caught`} />
                <StatTile compact label="Escaped defects" info={stat["Escaped defects"]} value={d.escapedDefects ?? 0} />
                <StatTile compact label="Advisory slop" info={stat["Advisory slop"]} text={(d.advisorySlop ?? 0) === 0 ? "0 findings" : formatNumber(d.advisorySlop ?? 0)} />
              </div>

              {d.proposalErrors && d.proposalErrors.length > 0 && (
                <Alert variant="destructive">
                  <AlertTitle>Guardrail proposal load or save warnings</AlertTitle>
                  <AlertDescription>
                    <ul className="list-disc space-y-0.5 pl-4 text-xs">
                      {d.proposalErrors.map((e) => <li key={e}>{e}</li>)}
                    </ul>
                  </AlertDescription>
                </Alert>
              )}

              <BentoGrid>
                <Tile
                  id="days"
                  info={tips.days}
                  title="Daily usage trend"
                  className="md:col-span-6 xl:col-span-8"
                  action={
                    <div className="flex flex-wrap items-center gap-2">
                      <Chips
                        label="Measure"
                        value={metric}
                        onChange={setMetric}
                        options={[
                          { value: "tokens", label: "Tokens" },
                          { value: "usd", label: "Cost" },
                          { value: "requests", label: "Conversations" },
                        ]}
                      />
                      <Chips
                        label="Chart style"
                        value={chartType}
                        onChange={setChartType}
                        options={[
                          { value: "area", label: "Area" },
                          { value: "bar", label: "Bars" },
                        ]}
                      />
                    </div>
                  }
                >
                  <div className="text-muted-foreground mb-2 flex flex-wrap gap-4 text-xs tabular-nums">
                    <span>Peak day: <strong className="text-foreground font-medium">{metric === "usd" ? formatUsd(peakDayValue) : formatNumber(peakDayValue)}</strong></span>
                    <span>Daily avg: <strong className="text-foreground font-medium">{metric === "usd" ? formatUsd(dailyAverage) : formatNumber(Math.round(dailyAverage))}</strong></span>
                  </div>
                  <DaysChart data={d.byDay} metric={metric} chartType={chartType} />
                </Tile>

                <Tile id="models" info={tips.models} title="Models & harnesses" icon={<Cpu className="size-4" aria-hidden />} className="md:col-span-6 xl:col-span-4">
                  <ModelShareChart rows={modelRows} />
                </Tile>

                {!project && (
                <Tile id="projects" info={tips.projects} title="Usage by project" icon={<Folder className="size-4" aria-hidden />} className="md:col-span-6 xl:col-span-6">
                  {projectRows.length === 0 ? (
                    <p className="text-muted-foreground text-sm">No project usage recorded yet.</p>
                  ) : (
                    <div className="space-y-4">
                      <BarList
                        rows={projectRows.slice(0, 6).map((p) => ({
                          label: p.project,
                          value: p.tokens,
                          tone: "bg-blue-500",
                        }))}
                      />
                      <ScrollRegion label="Project usage breakdown" className="rounded-lg border">
                        <table className="w-full text-xs tabular-nums">
                          <thead>
                            <tr className="bg-muted/50 text-muted-foreground text-left">
                              <th scope="col" className="px-3 py-2 font-medium">Project</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Chats</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Released</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Tokens</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Cost</th>
                            </tr>
                          </thead>
                          <tbody className="divide-y">
                            {projectRows.map((p) => (
                              <tr key={p.project}>
                                <th scope="row" className="px-3 py-2 text-left font-mono font-medium">
                                  {p.project !== "Unassigned" ? (
                                    <Link to={`/p/${encodeURIComponent(p.project)}`} className="hover:underline">
                                      {p.project}
                                    </Link>
                                  ) : (
                                    p.project
                                  )}
                                </th>
                                <td className="px-3 py-2 text-right">{formatNumber(p.requests)}</td>
                                <td className="px-3 py-2 text-right">{formatNumber(p.released)}</td>
                                <td className="px-3 py-2 text-right">{formatNumber(p.tokens)}</td>
                                <td className="px-3 py-2 text-right">{formatUsd(p.usd)}</td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </ScrollRegion>
                    </div>
                  )}
                </Tile>
                )}

                <Tile id="roles" info={tips.roles} title="Runs by role" icon={<ChartBar className="size-4" aria-hidden />} className="md:col-span-6 xl:col-span-6">
                  {d.roles.length === 0 ? <p className="text-muted-foreground text-sm">No runs in this window.</p> : <StackedRoles rows={d.roles} />}
                  {d.criteriaTotal > 0 && (
                    <div className="mt-3 space-y-1.5 border-t pt-3">
                      <div className="flex items-baseline justify-between text-xs">
                        <span className="text-muted-foreground">Planned criteria progress</span>
                        <span className="font-medium tabular-nums">{formatNumber(d.criteriaMet)} / {formatNumber(d.criteriaTotal)}</span>
                      </div>
                      <Meter value={d.criteriaMet} max={Math.max(1, d.criteriaTotal)} tone="bg-emerald-500" />
                    </div>
                  )}
                </Tile>

                <ContributorsTile contributors={d.contributors ?? []} className="md:col-span-6 xl:col-span-12" />
                <TeamRolesTile roles={d.teamRoles ?? []} className="md:col-span-6 xl:col-span-12" />

                {!project && (
                <Tile id="proposals" info={tips.proposals} title="Guardrail proposals" className="md:col-span-6 xl:col-span-12">
                  {d.proposals.length === 0 ? (
                    <p className="text-muted-foreground text-sm">0 findings: no decision kind or guardrail crossed its threshold.</p>
                  ) : (
                    <ul className="divide-y">
                      {d.proposals.map((p, i) => (
                        <li key={i} className="space-y-1 py-2.5 first:pt-0 last:pb-0">
                          <p className="flex flex-wrap items-center gap-1.5 text-sm">
                            <span className="font-mono text-xs">{p.rule || p.kind}</span>
                            <Badge variant={statusTone[p.status] ?? "outline"}>{p.status}</Badge>
                            {p.manifesto?.map((m) => (
                              <Badge key={m} variant="outline" className="font-mono text-[0.6875rem]">{m}</Badge>
                            ))}
                          </p>
                          <ClampText text={p.propose} title={p.kind} lines={2} className="text-sm" />
                          <p className="text-muted-foreground text-xs tabular-nums">
                            {p.kind.startsWith("guardrail-")
                              ? `${formatNumber(p.bad)} finding(s) across ${formatNumber(p.count)} run(s), window ${p.window}`
                              : `${formatNumber(p.bad)} of ${formatNumber(p.count)} overturned (${formatPercent(p.ratio)}), window ${p.window}`}
                          </p>
                          {p.name && p.status === "proposed" && (
                            p.preview ? (
                              <p className="text-muted-foreground text-xs">
                                Preview only: run <span className="font-mono text-[0.6875rem]">t12 scorecard</span> to write <span className="font-mono text-[0.6875rem]">{p.name}</span> before approving.
                              </p>
                            ) : (
                              <p className="text-muted-foreground font-mono text-[0.6875rem]">t12 rules approve --proposal {p.name}</p>
                            )
                          )}
                        </li>
                      ))}
                    </ul>
                  )}
                </Tile>
                )}

                {detailed && (
                  <>
                    <Tile id="causes" info={tips.causes} title="Why work was escalated" className="md:col-span-6 xl:col-span-5">
                      <BarList rows={d.escalated.map((e) => ({ label: e.cause, value: e.count, tone: "bg-amber-500" }))} empty="Nothing was escalated." />
                    </Tile>
                    <Tile id="table" info={tips.table} title="Roles breakdown" className="md:col-span-6 xl:col-span-7">
                      <ScrollRegion label="Roles" className="rounded-lg border">
                        <table className="w-full text-sm tabular-nums">
                          <thead>
                            <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                              <th scope="col" className="px-3 py-2 font-medium">Role</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Runs</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Passed</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Failed</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Blocked</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Pass rate</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Findings</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Tokens</th>
                              <th scope="col" className="px-3 py-2 text-right font-medium">Time</th>
                            </tr>
                          </thead>
                          <tbody>
                            {d.roles.map((r) => (
                              <tr key={r.role} className="border-t">
                                <th scope="row" className="px-3 py-2 text-left font-normal"><StepLabel id={r.role} /></th>
                                <td className="px-3 py-2 text-right">{formatNumber(r.runs)}</td>
                                <td className="px-3 py-2 text-right">{formatNumber(r.passed)}</td>
                                <td className="px-3 py-2 text-right">{formatNumber(r.failed)}</td>
                                <td className="px-3 py-2 text-right">{formatNumber(r.blocked)}</td>
                                <td className="px-3 py-2 text-right">{formatPercent(passRate(r))}</td>
                                <td className="px-3 py-2 text-right">{formatNumber(r.findings)}</td>
                                <td className="px-3 py-2 text-right">{formatNumber(r.tokens)}</td>
                                <td className="px-3 py-2 text-right whitespace-nowrap">{formatDuration(r.seconds)}</td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      </ScrollRegion>
                    </Tile>
                    <Tile id="outcomes" info={tips.outcomes} title="Decisions that were overturned" className="md:col-span-6 xl:col-span-12">
                      {d.outcomes.length === 0 ? (
                        <p className="text-muted-foreground text-sm">None.</p>
                      ) : (
                        <ScrollRegion label="Outcomes" className="rounded-lg border">
                          <table className="w-full text-sm">
                            <thead>
                              <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                                <th scope="col" className="px-3 py-2 font-medium">Conversation</th>
                                <th scope="col" className="px-3 py-2 font-medium">Decision</th>
                                <th scope="col" className="px-3 py-2 font-medium">Kind</th>
                                <th scope="col" className="px-3 py-2 font-medium">Value</th>
                                <th scope="col" className="px-3 py-2 font-medium">Why</th>
                              </tr>
                            </thead>
                            <tbody>
                              {d.outcomes.map((o, i) => (
                                <tr key={i} className="border-t align-top">
                                  <td className="px-3 py-2 font-mono text-xs">{o.request}<br />{o.lane}</td>
                                  <td className="min-w-48 px-3 py-2"><ClampText text={o.decision} title="Decision" lines={2} /></td>
                                  <td className="px-3 py-2">{o.kind}</td>
                                  <td className="min-w-40 px-3 py-2"><ClampText text={o.value} title="Value" lines={2} /></td>
                                  <td className="min-w-48 px-3 py-2"><ClampText text={o.why} title="Why" lines={2} /></td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </ScrollRegion>
                      )}
                    </Tile>
                  </>
                )}
                {!project && <SloppinessMonitor className="md:col-span-6 xl:col-span-12" />}
              </BentoGrid>
            </div>
          )
        }}
      </Loaded>
    </PageBody>
  )
}

export function ScorecardPageView() {
  return <ScorecardView />
}
