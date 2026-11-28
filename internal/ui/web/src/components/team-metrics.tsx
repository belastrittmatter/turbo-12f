import { Crown, Lightning, SealCheck, Trophy, UsersThree } from "@phosphor-icons/react"

import type { ContributorStat, MilestoneStat, TeamRoleStat } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Card } from "@/components/optics/card"
import { ScrollRegion } from "@/components/scroll-region"
import { Meter, Tile } from "@/components/ui-kit"
import { formatDuration, formatNumber, formatPercent, formatUsd } from "@/lib/format"
import { cn } from "@/lib/utils"

function scoreTone(score: number): string {
  if (score >= 80) return "bg-emerald-500/15 text-emerald-700 dark:text-emerald-300 border-emerald-500/30"
  if (score >= 55) return "bg-amber-500/15 text-amber-700 dark:text-amber-300 border-amber-500/30"
  return "bg-muted text-muted-foreground border-border"
}

export function TeamRolesTile({
  roles,
  className,
  id = "team-roles",
}: {
  roles: TeamRoleStat[]
  className?: string
  id?: string
}) {
  return (
    <Tile
      id={id}
      title="Factory development team"
      info="Multi-role engineering team (Product Analyst, Tech Lead, Architect, Engineer, QA, Security, Reviewer, Release Manager) scored quantitatively by pass rate, reliability, and findings."
      icon={<UsersThree className="size-4" aria-hidden />}
      className={className}
    >
      {roles.length === 0 ? (
        <p className="text-muted-foreground text-sm">No role runs recorded yet.</p>
      ) : (
        <ScrollRegion label="Factory development team" className="rounded-lg border">
          <table className="w-full text-sm tabular-nums">
            <thead>
              <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                <th scope="col" className="px-3.5 py-2 font-medium">Role</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Score</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Share</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Runs</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Pass rate</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Findings</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Time</th>
                <th scope="col" className="px-3.5 py-2 text-right font-medium">Cost</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {roles.map((r) => {
                const cost = r.usd > 0 ? r.usd : (r.estimatedUsd ?? 0)
                return (
                  <tr key={r.role} className="hover:bg-muted/40 transition-colors">
                    <td className="px-3.5 py-2.5 text-left">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="font-medium">{r.title}</span>
                        <Badge variant="outline" className="font-mono text-[0.625rem]">
                          {r.role}
                        </Badge>
                      </div>
                      <p className="text-muted-foreground line-clamp-1 text-xs">{r.responsibility}</p>
                    </td>
                    <td className="px-3 py-2.5 text-right">
                      <span
                        className={cn(
                          "inline-flex items-center justify-center rounded-full border px-2 py-0.5 text-xs font-semibold",
                          scoreTone(r.effectiveness),
                        )}
                      >
                        {formatNumber(r.effectiveness)}/100
                      </span>
                    </td>
                    <td className="px-3 py-2.5 text-right">{formatPercent(r.contributionShare)}</td>
                    <td className="px-3 py-2.5 text-right">
                      {formatNumber(r.runs)}
                      {r.failed > 0 && (
                        <span className="text-muted-foreground ml-1 text-xs">({formatNumber(r.failed)} fail)</span>
                      )}
                    </td>
                    <td className="px-3 py-2.5 text-right">{formatPercent(r.passRate)}</td>
                    <td className="px-3 py-2.5 text-right">{formatNumber(r.findings)}</td>
                    <td className="px-3 py-2.5 text-right whitespace-nowrap">{formatDuration(r.seconds)}</td>
                    <td className="px-3.5 py-2.5 text-right">{cost > 0 ? formatUsd(cost) : "n/a"}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </ScrollRegion>
      )}
    </Tile>
  )
}

export function ContributorsTile({
  contributors,
  className,
  id = "contributors",
}: {
  contributors: ContributorStat[]
  className?: string
  id?: string
}) {
  return (
    <Tile
      id={id}
      title="People & operator contributions"
      info="Quantitative evaluation of operators running the factory: score combines delivery output (45%), ship rate (35%), and review/decision activity (20%)."
      icon={<Trophy className="size-4" aria-hidden />}
      className={className}
    >
      {contributors.length === 0 ? (
        <p className="text-muted-foreground text-sm">No operator activity recorded yet.</p>
      ) : (
        <ScrollRegion label="People and operator contributions" className="rounded-lg border">
          <table className="w-full text-sm tabular-nums">
            <thead>
              <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                <th scope="col" className="px-3.5 py-2 font-medium">Person</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Score</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Chats</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Released</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Ship rate</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Criteria</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Decisions</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Actions</th>
                <th scope="col" className="px-3.5 py-2 text-right font-medium">Spend</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {contributors.map((c) => {
                const cost = c.usd > 0 ? c.usd : (c.estimatedUsd ?? 0)
                return (
                  <tr key={c.actor} className="hover:bg-muted/40 transition-colors">
                    <td className="px-3.5 py-2.5 text-left">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="font-medium">{c.actor}</span>
                        {c.tags.map((tag) => (
                          <Badge
                            key={tag}
                            variant={tag === "Most Effective" ? "default" : "secondary"}
                            className="gap-1 text-[0.625rem]"
                          >
                            {tag === "Most Effective" ? (
                              <Crown className="size-2.5" weight="fill" aria-hidden />
                            ) : tag === "Most Active" ? (
                              <Lightning className="size-2.5" weight="fill" aria-hidden />
                            ) : (
                              <SealCheck className="size-2.5" weight="fill" aria-hidden />
                            )}
                            {tag}
                          </Badge>
                        ))}
                      </div>
                    </td>
                    <td className="px-3 py-2.5 text-right">
                      <span
                        className={cn(
                          "inline-flex items-center justify-center rounded-full border px-2 py-0.5 text-xs font-semibold",
                          scoreTone(c.score),
                        )}
                      >
                        {formatNumber(c.score)}/100
                      </span>
                    </td>
                    <td className="px-3 py-2.5 text-right">{formatNumber(c.requestsOpened)}</td>
                    <td className="px-3 py-2.5 text-right">{formatNumber(c.released)}</td>
                    <td className="px-3 py-2.5 text-right">
                      {c.requestsOpened > 0 ? formatPercent(c.shipRate) : "—"}
                    </td>
                    <td className="px-3 py-2.5 text-right">{formatNumber(c.criteriaShipped)}</td>
                    <td className="px-3 py-2.5 text-right">{formatNumber(c.decisionsAnswered)}</td>
                    <td className="px-3 py-2.5 text-right">{formatNumber(c.actions)}</td>
                    <td className="px-3.5 py-2.5 text-right">{cost > 0 ? formatUsd(cost) : "n/a"}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </ScrollRegion>
      )}
    </Tile>
  )
}

export function MilestonesTile({
  milestones,
  className,
}: {
  milestones: MilestoneStat[]
  className?: string
}) {
  if (milestones.length === 0) return null
  return (
    <Tile
      id="milestones"
      title="Roadmap & sprint milestones"
      info="Progress across planned sprints and roadmap checkpoints for this product."
      className={className}
    >
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {milestones.map((m) => (
          <Card key={m.name} className="gap-2.5 p-3.5">
            <div className="flex items-center justify-between gap-2">
              <span className="font-medium text-sm">{m.name}</span>
              <Badge variant={m.tasksDone === m.tasksTotal && m.tasksTotal > 0 ? "default" : "secondary"}>
                {formatNumber(m.tasksDone)} / {formatNumber(m.tasksTotal)} done
              </Badge>
            </div>
            <Meter value={m.tasksDone} max={Math.max(1, m.tasksTotal)} tone="bg-emerald-500" />
            <p className="text-muted-foreground text-xs tabular-nums">
              {formatNumber(m.tasksActive)} in progress · {formatNumber(m.tasksBlocked)} blocked ·{" "}
              {formatNumber(m.requests.length)} conversation{m.requests.length === 1 ? "" : "s"}
            </p>
          </Card>
        ))}
      </div>
    </Tile>
  )
}
