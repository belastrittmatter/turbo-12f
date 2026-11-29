import { Bug, Gauge as GaugeIcon, SealCheck } from "@phosphor-icons/react"

import type { QualityPage } from "@/api/types"
import { BarList, Gauge, StackedRoles, chartColors } from "@/components/charts"
import { FindingsList } from "@/components/lane-grid"
import { Loaded, PageSkeleton } from "@/components/page"
import { Badge } from "@/components/optics/badge"
import { ScrollRegion } from "@/components/scroll-region"
import { BentoGrid, ClampText, Meter, StatTile, Tile } from "@/components/ui-kit"

import { formatNumber } from "@/lib/format"
import { apiPath } from "@/lib/request-tabs"
import { usePage } from "@/lib/use-page"
import { stat } from "@/lib/tips"
import { StepLabel } from "@/components/step-name"
import { stepLabel } from "@/lib/steps"

const tips = {
  catch: "The share of problems the factory found itself, before a person had to. Higher is better.",
  found: "Problems found before release against problems that reached people.",
  tries: "Extra attempts used after a blocking finding, against the free ones.",
  severity: "How serious the findings were. Blocking findings stop a release.",
  rework: "How often work was sent back, and from which step.",
  open: "Blocking problems that are not fixed yet.",
  roles: "How each role's runs ended on this conversation.",
  escaped: "Bugs found only after people used the project, with their cause.",
}

function verdictSentence(d: QualityPage): string {
  if (d.catchRate === null) return "There is not enough data yet to say."
  if (d.catchRate >= 0.9 && d.escaped.length === 0) return "Problems are being caught before release. Nothing has reached people."
  if (d.escaped.length > 0) return "Some problems reached people. Look at the escaped bugs below."
  return "Most problems are caught before release; keep an eye on the open findings."
}

export function QualitySection({ id, detailed }: { id: string; detailed: boolean }) {
  const page = usePage<QualityPage>(apiPath(id, "quality", detailed), 5000)
  return (
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const sev = d.findingsBySeverity
          return (
            <div className="space-y-4">
              <p className="font-serif text-2xl text-balance md:text-3xl">{verdictSentence(d)}</p>
              <BentoGrid>
                <Tile id="catch" info={tips.catch} title="Caught before release" icon={<SealCheck aria-hidden />} className="md:col-span-3 xl:col-span-4">
                  <Gauge value={d.catchRate} label="catch rate" />
                  <p className="text-muted-foreground text-center text-sm">Share of problems the factory found itself, before a person had to.</p>
                </Tile>
                <Tile id="found" info={tips.found} title="Found and escaped" icon={<Bug aria-hidden />} className="md:col-span-3 xl:col-span-4">
                  <div className="grid grid-cols-2 gap-3">
                    <StatTile label="Found by the factory" info={stat["Found by the factory"]} value={d.found} />
                    <StatTile label="Reached people" info={stat["Reached people"]} value={d.escaped.length} />
                  </div>
                  <p className="text-muted-foreground text-sm">{formatNumber(d.questions)} questions were asked after the plan was confirmed.</p>
                </Tile>
                <Tile id="tries" info={tips.tries} title="Extra tries" icon={<GaugeIcon aria-hidden />} className="md:col-span-6 xl:col-span-4">
                  <p className="text-3xl font-semibold tabular-nums">
                    {formatNumber(d.extraTries.used)} <span className="text-muted-foreground text-base font-normal">used, {formatNumber(d.extraTries.free)} free</span>
                  </p>
                  <Meter value={d.extraTries.used} max={Math.max(1, d.extraTries.used + d.extraTries.free)} tone="bg-amber-500" className="h-2.5" />
                  <p className="text-muted-foreground text-sm">Each extra try is another attempt after a blocking finding.</p>
                </Tile>

                {detailed && (
                  <>
                    <Tile id="severity" info={tips.severity} title="Findings by severity" className="md:col-span-3 xl:col-span-4">
                      <BarList
                        rows={[
                          { label: "Blocking", value: sev.blocking, tone: "bg-red-500" },
                          { label: "Should fix", value: sev.shouldFix, tone: "bg-amber-500" },
                          { label: "Note", value: sev.note, tone: "bg-zinc-400" },
                        ]}
                      />
                    </Tile>
                    <Tile id="rework" info={tips.rework} title="Rework by step" className="md:col-span-3 xl:col-span-4">
                      <BarList rows={d.reworkByStep.map((r) => ({ label: `${stepLabel(r.from)} (${r.kind})`, value: r.count, tone: "bg-amber-500" }))} empty="Nothing was sent back." />
                    </Tile>
                    <Tile id="open" info={tips.open} title="Open blocking findings" className="md:col-span-6 xl:col-span-4">
                      <FindingsList findings={d.openFindings} />
                    </Tile>
                    <Tile id="roles" info={tips.roles} title="Verdicts by role" className="md:col-span-6 xl:col-span-12">
                      <div className="grid gap-4 xl:grid-cols-2">
                        <StackedRoles rows={d.roles} />
                        <ScrollRegion label="Role verdicts" className="rounded-lg border">
                          <table className="w-full text-sm tabular-nums">
                            <thead>
                              <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                                <th scope="col" className="px-3 py-2 font-medium">Role</th>
                                <th scope="col" className="px-3 py-2 text-right font-medium">Runs</th>
                                <th scope="col" className="px-3 py-2 text-right font-medium">Passed</th>
                                <th scope="col" className="px-3 py-2 text-right font-medium">Failed</th>
                                <th scope="col" className="px-3 py-2 text-right font-medium">Blocked</th>
                                <th scope="col" className="px-3 py-2 text-right font-medium">Findings</th>
                              </tr>
                            </thead>
                            <tbody>
                              {d.roles.map((r) => (
                                <tr key={r.role} className="border-t">
                                  <th scope="row" className="px-3 py-2 text-left font-normal"><StepLabel id={r.role} /></th>
                                  <td className="px-3 py-2 text-right">{formatNumber(r.runs)}</td>
                                  <td className="px-3 py-2 text-right" style={{ color: chartColors.pass }}>{formatNumber(r.passed)}</td>
                                  <td className="text-danger px-3 py-2 text-right">{formatNumber(r.failed)}</td>
                                  <td className="px-3 py-2 text-right">{formatNumber(r.blocked)}</td>
                                  <td className="px-3 py-2 text-right">{formatNumber(r.findings)}</td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </ScrollRegion>
                      </div>
                    </Tile>
                  </>
                )}

                <Tile id="escaped" info={tips.escaped} title="Bugs that reached people" className="md:col-span-6 xl:col-span-12">
                  {d.escaped.length === 0 ? (
                    <p className="flex items-center gap-2 text-sm">
                      <SealCheck className="size-5 text-emerald-600" weight="fill" aria-hidden /> None so far.
                    </p>
                  ) : (
                    <ScrollRegion label="Escaped bugs" className="rounded-lg border">
                      <table className="w-full text-sm">
                        <thead>
                          <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                            <th scope="col" className="px-3 py-2 font-medium">Bug</th>
                            <th scope="col" className="px-3 py-2 font-medium">Severity</th>
                            <th scope="col" className="px-3 py-2 font-medium">Cause</th>
                            <th scope="col" className="px-3 py-2 font-medium">Conversation</th>
                          </tr>
                        </thead>
                        <tbody>
                          {d.escaped.map((e, i) => (
                            <tr key={i} className="border-t align-top">
                              <td className="min-w-56 px-3 py-2">
                                <ClampText text={e.title} title="Bug" lines={2} />
                                <p className="text-muted-foreground font-mono text-xs">{e.task}</p>
                              </td>
                              <td className="px-3 py-2"><Badge variant="outline">{e.severity}</Badge></td>
                              <td className="px-3 py-2">{e.causeClass}</td>
                              <td className="px-3 py-2 font-mono text-xs">{e.request}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </ScrollRegion>
                  )}
                </Tile>
              </BentoGrid>
            </div>
          )
        }}
      </Loaded>
  )
}
