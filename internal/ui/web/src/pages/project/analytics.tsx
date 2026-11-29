import { ChartBar, Clock, SealCheck } from "@phosphor-icons/react"

import type { ProjectPage } from "@/api/types"
import { formatModelName, harnessLabel } from "@/components/agent-tile"
import { BarList, Gauge } from "@/components/charts"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ScrollRegion } from "@/components/scroll-region"
import { SloppinessMonitor } from "@/components/sloppiness-monitor"
import { ContributorsTile, TeamRolesTile } from "@/components/team-metrics"
import { BentoGrid, Meter, Tile } from "@/components/ui-kit"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import { formatReasoning } from "@/lib/reasoning"
import { usePage } from "@/lib/use-page"
import { ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"

const tips = {
  quality: "Share of problems caught before release, escaped defects, and advisory slop findings across this project.",
  delivery: "Released conversations, criteria shipped, and how elapsed wall time divides between active work and waiting.",
  spend: "Model spend and token share across all conversations on this project.",
  models: "Detailed breakdown of each harness, model, and reasoning effort used across conversations.",
}

function modelLabel(m: { harness: string; model: string; thinking: string }): string {
  return [harnessLabel(m.harness), m.model ? formatModelName(m.model) : "Default", m.thinking ? formatReasoning(m.thinking) : ""].filter(Boolean).join(" · ")
}

export function ProjectAnalyticsPage() {
  const project = useProjectName()
  const page = usePage<ProjectPage>(projectApi(project))

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const totalTime = Math.max(1, d.spend.seconds + d.waiting)
          const workPct = Math.round((d.spend.seconds / totalTime) * 100)
          const waitPct = 100 - workPct
          return (
            <ProjectPageFrame project={project} title="Analytics" description="Quality, delivery, time split, spend and model share for this project.">
              <div className="space-y-4">
                <BentoGrid>
                  <Tile id="project-quality" info={tips.quality} title="Quality & catch rate" icon={<SealCheck aria-hidden />} className="md:col-span-3 xl:col-span-4">
                    <Gauge value={d.catchRate ?? null} label="catch rate" />
                    <div className="grid grid-cols-3 divide-x rounded-lg border py-2.5 text-center text-xs tabular-nums">
                      <div className="px-2">
                        <p className="text-muted-foreground">Found</p>
                        <p className="mt-0.5 text-base font-semibold">{formatNumber(d.found ?? 0)}</p>
                      </div>
                      <div className="px-2">
                        <p className="text-muted-foreground">Escaped</p>
                        <p className="mt-0.5 text-base font-semibold">{formatNumber(d.escaped ?? 0)}</p>
                      </div>
                      <div className="px-2">
                        <p className="text-muted-foreground">Advisory slop</p>
                        <p className="mt-0.5 text-base font-semibold">{(d.advisorySlop ?? 0) === 0 ? "0 findings" : formatNumber(d.advisorySlop ?? 0)}</p>
                      </div>
                    </div>
                    <p className="text-muted-foreground text-center text-xs tabular-nums">
                      {formatNumber(d.questions ?? 0)} follow-up question{d.questions === 1 ? "" : "s"} asked after plan confirmation.
                    </p>
                  </Tile>

                  <Tile id="project-delivery" info={tips.delivery} title="Delivery & time split" icon={<Clock aria-hidden />} className="md:col-span-3 xl:col-span-4">
                    <div className="space-y-3">
                      <div className="space-y-1.5">
                        <div className="flex items-baseline justify-between text-xs">
                          <span className="text-muted-foreground">Released</span>
                          <span className="font-medium tabular-nums">
                            {formatNumber(d.released ?? 0)} of {formatNumber(d.requests.length)}
                          </span>
                        </div>
                        <Meter value={d.released ?? 0} max={Math.max(1, d.requests.length)} tone="bg-emerald-500" />
                      </div>
                      <div className="space-y-1.5">
                        <div className="flex items-baseline justify-between text-xs">
                          <span className="text-muted-foreground">Criteria shipped</span>
                          <span className="font-medium tabular-nums">
                            {formatNumber(d.criteriaMet ?? 0)} of {formatNumber(d.criteriaTotal ?? 0)}
                          </span>
                        </div>
                        <Meter value={d.criteriaMet ?? 0} max={Math.max(1, d.criteriaTotal ?? 0)} tone="bg-blue-500" />
                      </div>
                      <div className="space-y-2 border-t pt-3">
                        <div className="flex items-baseline justify-between text-xs">
                          <span className="text-muted-foreground">Elapsed wall time</span>
                          <span className="font-semibold tabular-nums">{formatDuration(d.elapsed)}</span>
                        </div>
                        <div className="bg-muted flex h-2.5 w-full overflow-hidden rounded-full" role="img" aria-label={`Working ${workPct}%, Waiting ${waitPct}%`}>
                          <div className="h-full bg-blue-500" style={{ width: `${workPct}%` }} />
                          <div className="h-full bg-zinc-400/60" style={{ width: `${waitPct}%` }} />
                        </div>
                        <div className="text-muted-foreground flex items-center justify-between text-xs tabular-nums">
                          <span className="inline-flex items-center gap-1.5">
                            <span className="size-2 rounded-full bg-blue-500" aria-hidden />
                            Working: {formatDuration(d.spend.seconds)}
                          </span>
                          <span className="inline-flex items-center gap-1.5">
                            <span className="size-2 rounded-full bg-zinc-400/60" aria-hidden />
                            Waiting: {formatDuration(d.waiting)}
                          </span>
                        </div>
                      </div>
                    </div>
                  </Tile>

                  <Tile id="project-spend" info={tips.spend} title="Spend & model share" icon={<ChartBar aria-hidden />} className="md:col-span-6 xl:col-span-4">
                    <div className="grid grid-cols-2 gap-3 rounded-lg border p-3 tabular-nums">
                      <div>
                        <p className="text-muted-foreground text-xs">Cost</p>
                        <p className="mt-0.5 text-xl font-semibold">{d.spend.usd > 0 || d.spend.tokens === 0 ? formatUsd(d.spend.usd) : "n/a"}</p>
                      </div>
                      <div>
                        <p className="text-muted-foreground text-xs">Tokens</p>
                        <p className="mt-0.5 text-xl font-semibold">{formatNumber(d.spend.tokens)}</p>
                      </div>
                    </div>
                    <BarList
                      rows={d.models
                        .slice()
                        .sort((a, b) => b.tokens - a.tokens)
                        .slice(0, 5)
                        .map((m) => ({ label: modelLabel(m), value: m.tokens, tone: "bg-violet-500" }))}
                      empty="No model usage yet."
                    />
                  </Tile>
                </BentoGrid>

                <BentoGrid>
                  <ContributorsTile contributors={d.contributors ?? []} className="md:col-span-6 xl:col-span-12" />
                  <TeamRolesTile roles={d.teamRoles ?? []} className="md:col-span-6 xl:col-span-12" />
                </BentoGrid>

                {d.models.length > 0 && (
                  <Tile id="project-models" info={tips.models} title="Models">
                    <ScrollRegion label="Models" className="rounded-lg border">
                      <table className="w-full text-sm tabular-nums">
                        <thead>
                          <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                            <th scope="col" className="px-3 py-2 font-medium">Model</th>
                            <th scope="col" className="px-3 py-2 text-right font-medium">Runs</th>
                            <th scope="col" className="px-3 py-2 text-right font-medium">Tokens</th>
                            <th scope="col" className="px-3 py-2 text-right font-medium">Cost</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y">
                          {d.models.map((m) => (
                            <tr key={`${m.harness}/${m.model}/${m.thinking}`}>
                              <td className="px-3 py-2 text-xs font-medium">{modelLabel(m) || "Unknown"}</td>
                              <td className="px-3 py-2 text-right">{formatNumber(m.runs)}</td>
                              <td className="px-3 py-2 text-right">{formatNumber(m.tokens)}</td>
                              <td className="px-3 py-2 text-right">{m.usd > 0 || m.tokens === 0 ? formatUsd(m.usd) : "n/a"}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </ScrollRegion>
                  </Tile>
                )}

                <SloppinessMonitor project={project} />
              </div>
            </ProjectPageFrame>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
