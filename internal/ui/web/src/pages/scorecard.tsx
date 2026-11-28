import { Link, useSearchParams } from "react-router"
import { useState } from "react"

import type { ScorecardPage } from "@/api/types"
import { TopBarActions } from "@/components/app-shell"
import { BarList, DaysChart, StackedRoles, type DayKey } from "@/components/charts"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { ScrollRegion } from "@/components/scroll-region"
import { BentoGrid, Chips, ClampText, StatTile, Tile } from "@/components/ui-kit"
import { ViewSwitch, useDetailed } from "@/components/view-switch"
import { formatDay, formatDuration, formatNumber, formatPercent } from "@/lib/format"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { stat } from "@/lib/tips"
import { StepLabel } from "@/components/step-name"

const tips = {
  days: "One measure per day over the time window. Switch the measure above the chart.",
  proposals: "Changes to the factory's rules that the numbers suggest, with their status.",
  roles: "How each role's runs ended in this time window: passed, failed or blocked.",
  causes: "Why work had to be escalated to a person, and how often.",
  table: "The same numbers per role in a table, with pass rate, tokens and time.",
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

export function ScorecardPageView() {
  const detailed = useDetailed()
  const [params] = useSearchParams()
  const days = Number(params.get("days")) || 30
  const query = new URLSearchParams({ days: String(days) })
  if (detailed) query.set("view", "detailed")
  const page = usePage<ScorecardPage>(`/api/scorecard?${query.toString()}`)
  const [metric, setMetric] = useState<DayKey>("requests")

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
                to={`/scorecard?${q.toString()}`}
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
      <PageHeader title="Scorecard" description={page.data ? `${formatDay(new Date(page.data.from * 1000).toISOString().slice(0, 10))} to ${formatDay(new Date(page.data.to * 1000).toISOString().slice(0, 10))}: how the factory has done.` : "How the factory has done."} />
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const passRate = (r: ScorecardPage["roles"][number]) => (r.runs > 0 ? r.passed / r.runs : 0)
          return (
            <div className="space-y-4">
              <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
                <StatTile compact label="Criteria shipped" info={stat["Criteria shipped"]} value={d.criteriaMet ?? 0} hint={`of ${formatNumber(d.criteriaTotal ?? 0)} planned`} />
                <StatTile compact label="Released" info={stat["Released"]} value={d.released} />
                <StatTile compact label="Catch rate" info={stat["Catch rate"]} text={d.catchRate == null ? "n/a" : formatPercent(d.catchRate)} hint={`${formatNumber(d.foundDefects ?? 0)} caught`} />
                <StatTile compact label="Escaped defects" info={stat["Escaped defects"]} value={d.escapedDefects ?? 0} />
                <StatTile compact label="Questions after confirm" info={stat["Questions after confirm"]} value={d.questions} />
                <StatTile compact label="Advisory slop" info={stat["Advisory slop"]} text={(d.advisorySlop ?? 0) === 0 ? "0 findings" : formatNumber(d.advisorySlop ?? 0)} />
              </div>

              <div className="grid grid-cols-2 gap-3 md:grid-cols-5">
                <StatTile compact label="Conversations" info={stat["Conversations"]} value={d.requests} />
                <StatTile compact label="Parts merged" info={stat["Parts merged"]} value={d.merged} />
                <StatTile compact label="Tokens" info={stat["Tokens"]} value={d.tokens} />
                <StatTile compact label="Cost" info={stat["Cost"]} value={d.usd} kind="usd" />
                <StatTile compact label="Work time" info={stat["Work time"]} seconds={d.seconds} />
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
                <Tile id="days" info={tips.days} title="Day by day" className="md:col-span-6 xl:col-span-8" action={<Chips label="Measure" value={metric} onChange={setMetric} options={[{ value: "requests", label: "Conversations" }, { value: "usd", label: "Cost" }, { value: "tokens", label: "Tokens" }]} />}>
                  <DaysChart data={d.byDay} metric={metric} />
                </Tile>

                <Tile id="proposals" info={tips.proposals} title="Proposals" className="md:col-span-6 xl:col-span-4">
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

                {detailed && (
                  <>
                    <Tile id="roles" info={tips.roles} title="Runs by role" className="md:col-span-6 xl:col-span-7">
                      {d.roles.length === 0 ? <p className="text-muted-foreground text-sm">No runs in this window.</p> : <StackedRoles rows={d.roles} />}
                    </Tile>
                    <Tile id="causes" info={tips.causes} title="Why work was escalated" className="md:col-span-6 xl:col-span-5">
                      <BarList rows={d.escalated.map((e) => ({ label: e.cause, value: e.count, tone: "bg-amber-500" }))} empty="Nothing was escalated." />
                    </Tile>
                    <Tile id="table" info={tips.table} title="Roles" className="md:col-span-6 xl:col-span-12">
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
              </BentoGrid>
            </div>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
