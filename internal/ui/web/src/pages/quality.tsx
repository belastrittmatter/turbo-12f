import type { ReactNode } from "react"

import type { QualityPage } from "@/api/types"
import { BarList, StackedRoles, chartColors } from "@/components/charts"
import { FindingsList } from "@/components/lane-grid"
import { Loaded, PageSkeleton } from "@/components/page"
import { Badge } from "@/components/optics/badge"
import { ScrollRegion } from "@/components/scroll-region"
import { BentoGrid, ClampText, Meter, Tile } from "@/components/ui-kit"

import { formatNumber, formatPercent } from "@/lib/format"
import { apiPath } from "@/lib/request-tabs"
import { usePage } from "@/lib/use-page"
import { StepLabel } from "@/components/step-name"
import { stepLabel } from "@/lib/steps"

const tips = {
  severity: "How serious the findings were. Blocking findings stop a release.",
  rework: "How often work was sent back, and from which step.",
  open: "Blocking problems that are not fixed yet.",
  roles: "How each role's runs ended on this conversation.",
}

function verdictSentence(d: QualityPage): string {
  if (d.catchRate === null) return "There is not enough data yet to say."
  if (d.catchRate >= 0.9 && d.escaped.length === 0) return "Problems are being caught before release. Nothing has reached people."
  if (d.escaped.length > 0) return "Some problems reached people. Look at the escaped bugs below."
  return "Most problems are caught before release; keep an eye on the open findings."
}

function Figure({ label, children, hint }: { label: string; children: ReactNode; hint?: ReactNode }) {
  return (
    <div className="min-w-0 space-y-1 py-1 sm:px-5 sm:first:pl-0">
      <dt className="text-muted-foreground text-sm">{label}</dt>
      <dd className="text-3xl font-semibold tracking-tight tabular-nums">{children}</dd>
      {hint && <dd className="text-muted-foreground text-xs">{hint}</dd>}
    </div>
  )
}

export function QualitySection({ id, detailed }: { id: string; detailed: boolean }) {
  const page = usePage<QualityPage>(apiPath(id, "quality", detailed), 5000)
  return (
    <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
      {(d) => {
        const sev = d.findingsBySeverity
        const triesTotal = d.extraTries.used + d.extraTries.free
        return (
          <div className="space-y-5">
            <p className="max-w-3xl text-2xl font-semibold tracking-tight text-balance md:text-3xl">{verdictSentence(d)}</p>
            <dl className="grid gap-3 sm:grid-cols-3 sm:divide-x">
              <Figure label="Caught before release" hint="Problems the factory found itself, before a person had to.">
                {d.catchRate === null ? "n/a" : formatPercent(d.catchRate)}
              </Figure>
              <Figure label="Reached people" hint={`${formatNumber(d.found)} found by the factory`}>
                {formatNumber(d.escaped.length)}
              </Figure>
              <Figure label="Extra tries" hint={`${formatNumber(d.extraTries.used)} used, ${formatNumber(d.extraTries.free)} free`}>
                {formatNumber(d.extraTries.used)}
                <Meter value={d.extraTries.used} max={Math.max(1, triesTotal)} tone="bg-warning" className="mt-2 h-1.5 max-w-40" />
              </Figure>
            </dl>

            {d.escaped.length > 0 && (
              <section aria-labelledby="escaped-title" className="space-y-2">
                <h2 id="escaped-title" className="px-1 text-sm font-medium">
                  Bugs that reached people
                </h2>
                <ScrollRegion label="Escaped bugs" className="bg-card rounded-xl border">
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                        <th scope="col" className="px-3 py-2 font-medium">Bug</th>
                        <th scope="col" className="px-3 py-2 font-medium">Severity</th>
                        <th scope="col" className="px-3 py-2 font-medium">Cause</th>
                        {detailed && <th scope="col" className="px-3 py-2 font-medium">Conversation</th>}
                      </tr>
                    </thead>
                    <tbody>
                      {d.escaped.map((e, i) => (
                        <tr key={i} className="border-t align-top">
                          <td className="min-w-56 px-3 py-2">
                            <ClampText text={e.title} title="Bug" lines={2} />
                            {detailed && <p className="text-muted-foreground font-mono text-xs">{e.task}</p>}
                          </td>
                          <td className="px-3 py-2"><Badge variant="outline">{e.severity}</Badge></td>
                          <td className="px-3 py-2">{e.causeClass}</td>
                          {detailed && <td className="px-3 py-2 font-mono text-xs">{e.request}</td>}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </ScrollRegion>
              </section>
            )}

            {detailed && (
              <BentoGrid>
                <Tile id="severity" info={tips.severity} title="Findings by severity" className="md:col-span-3 xl:col-span-4">
                  <BarList
                    rows={[
                      { label: "Blocking", value: sev.blocking, tone: "bg-danger" },
                      { label: "Should fix", value: sev.shouldFix, tone: "bg-warning" },
                      { label: "Note", value: sev.note, tone: "bg-muted-foreground" },
                    ]}
                  />
                </Tile>
                <Tile id="rework" info={tips.rework} title="Rework by step" className="md:col-span-3 xl:col-span-4">
                  <BarList rows={d.reworkByStep.map((r) => ({ label: `${stepLabel(r.from)} (${r.kind})`, value: r.count, tone: "bg-warning" }))} empty="Nothing was sent back." />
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
              </BentoGrid>
            )}
          </div>
        )
      }}
    </Loaded>
  )
}
