import { CheckCircle } from "@phosphor-icons/react"

import type { QualityPage } from "@/api/types"
import { FindingsList } from "@/components/lane-grid"
import { Loaded, PageSkeleton } from "@/components/page"
import { Badge } from "@/components/optics/badge"
import { ScrollRegion } from "@/components/scroll-region"
import { StatusDot, type Tone } from "@/components/status"
import { StepLabel } from "@/components/step-name"
import { BentoGrid, ClampText, MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { formatNumber, formatPercent } from "@/lib/format"
import { ownerOf } from "@/lib/owners"
import { apiPath } from "@/lib/request-tabs"
import { stepLabel } from "@/lib/steps"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"

function status(d: QualityPage): { tone: Tone; word: string } {
  if (d.escaped.length > 0) return { tone: "warn", word: "Some reached people" }
  if (d.catchRate === null) return { tone: "neutral", word: "Not enough data yet" }
  if (d.catchRate >= 0.9) return { tone: "success", word: "Nothing reached people" }
  return { tone: "info", word: "Most caught before release" }
}

const kindWord: Record<string, string> = { "retry-token": "extra try", "fix-attempt": "fix" }

/** A ranked row: the label left, the number right, a faint bar behind for the share. */
function RankedRow({ label, value, max, lead }: { label: string; value: number; max: number; lead?: string }) {
  return (
    <li className="relative flex items-center justify-between gap-3 overflow-hidden rounded-md px-2 py-1.5 text-sm">
      <span aria-hidden className="bg-foreground/[0.07] absolute inset-y-0 left-0 rounded-md" style={{ width: `${max > 0 ? (value / max) * 100 : 0}%` }} />
      <span className="relative flex min-w-0 items-center gap-2">
        {lead && <span aria-hidden className={cn("size-2 shrink-0 rounded-full", lead)} />}
        <span className="truncate">{label}</span>
      </span>
      <span className="relative tabular-nums">{formatNumber(value)}</span>
    </li>
  )
}

export function QualitySection({ id, detailed }: { id: string; detailed: boolean }) {
  const page = usePage<QualityPage>(apiPath(id, "quality", detailed), 5000)
  return (
    <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
      {(d) => {
        const sev = d.findingsBySeverity
        const st = status(d)
        const severity = [
          { label: "Blocking", value: sev.blocking, lead: "bg-danger" },
          { label: "Should fix", value: sev.shouldFix, lead: "bg-warning" },
          { label: "Note", value: sev.note, lead: "bg-muted-foreground" },
        ]
        const severityMax = Math.max(...severity.map((s) => s.value))
        const rework = d.reworkByStep.map((r) => ({ key: `${r.from}-${r.kind}`, from: r.from, label: `${stepLabel(r.from)} · ${kindWord[r.kind] ?? r.kind.replaceAll("-", " ")}`, value: r.count }))
        const reworkMax = Math.max(...rework.map((r) => r.value))
        return (
          <div className="space-y-4">
            <Tile id="quality" title="Quality">
              <p className="flex items-center gap-2 text-sm font-medium">
                <StatusDot tone={st.tone} />
                {st.word}
              </p>
              <MetricRow label="Quality" className="-mb-4 grid-cols-3 border-b-0 [&>*]:border-b-0">
                <MetricCell label="Caught" value={d.catchRate === null ? "–" : formatPercent(d.catchRate)} hint="before release" tip="Problems the factory found itself, before a person had to." />
                <MetricCell label="Got through" value={formatNumber(d.escaped.length)} tone={d.escaped.length > 0 ? "text-warning" : undefined} hint={`${formatNumber(d.found)} found`} />
                <MetricCell label="Extra tries" value={formatNumber(d.extraTries.used)} hint={`${formatNumber(d.extraTries.free)} free`} />
              </MetricRow>
            </Tile>

            {d.escaped.length > 0 && (
              <Tile id="escaped" title="Got through" meta={formatNumber(d.escaped.length)}>
                <ScrollRegion label="Escaped bugs" className="rounded-lg border">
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
              </Tile>
            )}

            {detailed && (
              <BentoGrid>
                <Tile id="severity" title="Findings" className="@3xl/main:col-span-3 @5xl/main:col-span-4">
                  <ul className="-mx-2 space-y-1">
                    {severity.map((s) => (
                      <RankedRow key={s.label} label={s.label} value={s.value} max={severityMax} lead={s.lead} />
                    ))}
                  </ul>
                </Tile>
                <Tile id="rework" title="Rework" className="@3xl/main:col-span-3 @5xl/main:col-span-4">
                  {rework.length === 0 ? (
                    <p className="text-muted-foreground flex items-center gap-2 text-sm">
                      <CheckCircle className="text-success size-4" weight="fill" aria-hidden /> Nothing was sent back
                    </p>
                  ) : (
                    <ul className="-mx-2 space-y-1">
                      {rework.map((r) => (
                        <RankedRow key={r.key} label={r.label} value={r.value} max={reworkMax} lead={ownerOf(r.from).bg} />
                      ))}
                    </ul>
                  )}
                </Tile>
                <Tile id="open" title="Blockers" meta={d.openFindings.length > 0 ? formatNumber(d.openFindings.length) : undefined} className="@3xl/main:col-span-6 @5xl/main:col-span-4">
                  <FindingsList findings={d.openFindings} empty="No blockers" />
                </Tile>
                <Tile id="roles" title="Verdicts" className="@3xl/main:col-span-6 @5xl/main:col-span-12">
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
                            <th scope="row" className="px-3 py-2 text-left font-normal">
                              <span className="inline-flex items-center gap-2">
                                <span aria-hidden className={cn("size-2 shrink-0 rounded-full", ownerOf(r.role).bg)} />
                                <StepLabel id={r.role} />
                              </span>
                            </th>
                            <td className="px-3 py-2 text-right">{formatNumber(r.runs)}</td>
                            <td className="text-muted-foreground px-3 py-2 text-right">{formatNumber(r.passed)}</td>
                            <td className={cn("px-3 py-2 text-right", r.failed > 0 ? "text-warning" : "text-muted-foreground")}>{formatNumber(r.failed)}</td>
                            <td className={cn("px-3 py-2 text-right", r.blocked > 0 ? "text-warning" : "text-muted-foreground")}>{formatNumber(r.blocked)}</td>
                            <td className="px-3 py-2 text-right">{formatNumber(r.findings)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </ScrollRegion>
                </Tile>
              </BentoGrid>
            )}
          </div>
        )
      }}
    </Loaded>
  )
}
