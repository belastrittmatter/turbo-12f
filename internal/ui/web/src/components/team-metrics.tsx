import { Trophy, UsersThree } from "@phosphor-icons/react"

import type { ContributorStat, MilestoneStat, TeamRoleStat } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Tip } from "@/components/optics/tooltip"
import { Card } from "@/components/optics/card"
import { ScrollRegion } from "@/components/scroll-region"
import { Meter, Tile } from "@/components/ui-kit"
import { formatDuration, formatNumber, formatPercent, formatUsd } from "@/lib/format"
import { cn } from "@/lib/utils"

/**
 * Below `@2xl/main` each table row stacks into a small card: the name and score share the first line, the other
 * numbers follow as "Label value" pairs that wrap. The labels come from `data-label`, so the markup stays one table.
 */
const tableClass = "w-full text-sm tabular-nums @max-2xl/main:block"
const headClass = "@max-2xl/main:hidden"
const bodyClass = "divide-y @max-2xl/main:block"
const rowClass = "hover:bg-muted/40 transition-colors @max-2xl/main:flex @max-2xl/main:flex-wrap @max-2xl/main:items-start @max-2xl/main:px-3.5 @max-2xl/main:py-3"
const nameCell = "@max-2xl/main:block @max-2xl/main:w-[calc(100%-6rem)] @max-2xl/main:p-0"
const scoreCell = "@max-2xl/main:block @max-2xl/main:w-24 @max-2xl/main:p-0"
const pairCell =
  "@max-2xl/main:inline-flex @max-2xl/main:gap-1 @max-2xl/main:p-0 @max-2xl/main:pt-1.5 @max-2xl/main:pr-4 @max-2xl/main:text-xs @max-2xl/main:before:text-muted-foreground @max-2xl/main:before:content-[attr(data-label)]"

function scoreTone(score: number): string {
  if (score >= 80) return "bg-success/15 text-success border-success/30"
  if (score >= 55) return "bg-warning/15 text-warning border-warning/30"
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
      title="Roles in the factory team"
      info="Multi-role engineering team (Product Analyst, Tech Lead, Architect, Engineer, QA, Security, Reviewer, Release Manager) scored quantitatively by pass rate, reliability, and findings."
      icon={<UsersThree className="size-4" aria-hidden />}
      className={className}
    >
      {roles.length === 0 ? (
        <p className="text-muted-foreground text-sm">No role runs recorded yet.</p>
      ) : (
        <ScrollRegion label="Roles in the factory team" className="rounded-lg border">
          <table className={tableClass}>
            <thead className={headClass}>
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
            <tbody className={bodyClass}>
              {roles.map((r) => {
                const cost = r.usd > 0 ? r.usd : (r.estimatedUsd ?? 0)
                return (
                  <tr key={r.role} className={rowClass}>
                    <td className={cn("px-3.5 py-2.5 text-left", nameCell)}>
                      <div className="flex flex-wrap items-center gap-1.5">
                        <span className="font-medium">{r.title}</span>
                        <Badge variant="outline" className="font-mono text-[0.625rem]">
                          {r.role}
                        </Badge>
                      </div>
                      <p className="text-muted-foreground line-clamp-1 text-xs @max-2xl/main:line-clamp-none">{r.responsibility}</p>
                    </td>
                    <td className={cn("px-3 py-2.5 text-right", scoreCell)}>
                      <span
                        className={cn(
                          "inline-flex items-center justify-center rounded-full border px-2 py-0.5 text-xs font-semibold",
                          scoreTone(r.effectiveness),
                        )}
                      >
                        {formatNumber(r.effectiveness)}/100
                      </span>
                    </td>
                    <td data-label="Share" className={cn("px-3 py-2.5 text-right", pairCell)}>{formatPercent(r.contributionShare)}</td>
                    <td data-label="Runs" className={cn("px-3 py-2.5 text-right", pairCell)}>
                      {formatNumber(r.runs)}
                      {r.failed > 0 && (
                        <span className="text-muted-foreground ml-1 text-xs">({formatNumber(r.failed)} fail)</span>
                      )}
                    </td>
                    <td data-label="Pass rate" className={cn("px-3 py-2.5 text-right", pairCell)}>{formatPercent(r.passRate)}</td>
                    <td data-label="Findings" className={cn("px-3 py-2.5 text-right", pairCell)}>{formatNumber(r.findings)}</td>
                    <td data-label="Time" className={cn("px-3 py-2.5 text-right whitespace-nowrap", pairCell)}>{formatDuration(r.seconds)}</td>
                    <td data-label="Cost" className={cn("px-3.5 py-2.5 text-right", pairCell)}>{cost > 0 ? formatUsd(cost) : "n/a"}</td>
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
      title="Contributions by person"
      info="Quantitative evaluation of operators running the factory: score combines delivery output (45%), ship rate (35%), and review/decision activity (20%)."
      icon={<Trophy className="size-4" aria-hidden />}
      className={className}
    >
      {contributors.length === 0 ? (
        <p className="text-muted-foreground text-sm">No operator activity recorded yet.</p>
      ) : (
        <ScrollRegion label="Contributions by person" className="rounded-lg border">
          <table className={tableClass}>
            <thead className={headClass}>
              <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                <th scope="col" className="px-3.5 py-2 font-medium">Person</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Score</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Conversations</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Released</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Ship rate</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Criteria</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Decisions</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Actions</th>
                <th scope="col" className="px-3.5 py-2 text-right font-medium">Spend</th>
              </tr>
            </thead>
            <tbody className={bodyClass}>
              {contributors.map((c) => {
                const cost = c.usd > 0 ? c.usd : (c.estimatedUsd ?? 0)
                return (
                  <tr key={c.actor} className={rowClass}>
                    <td className={cn("px-3.5 py-2.5 text-left", nameCell)}>
                      <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                        <span className="font-medium">{c.actor}</span>
                        {c.tags[0] && (
                          <Tip label={c.tags.length > 1 ? c.tags.join(" · ") : undefined}>
                            <span className="text-muted-foreground text-xs">{c.tags[0]}</span>
                          </Tip>
                        )}
                      </div>
                    </td>
                    <td data-label="Score" className={cn("px-3 py-2.5 text-right", scoreCell, "@max-2xl/main:inline-flex @max-2xl/main:justify-end @max-2xl/main:gap-1 @max-2xl/main:font-medium @max-2xl/main:before:text-muted-foreground @max-2xl/main:before:font-normal @max-2xl/main:before:content-[attr(data-label)]")}>
                      {formatNumber(c.score)}
                    </td>
                    <td data-label="Conversations" className={cn("px-3 py-2.5 text-right", pairCell)}>{formatNumber(c.requestsOpened)}</td>
                    <td data-label="Released" className={cn("px-3 py-2.5 text-right", pairCell)}>{formatNumber(c.released)}</td>
                    <td data-label="Ship rate" className={cn("px-3 py-2.5 text-right", pairCell)}>{c.requestsOpened > 0 ? formatPercent(c.shipRate) : "–"}</td>
                    <td data-label="Criteria" className={cn("px-3 py-2.5 text-right", pairCell)}>{formatNumber(c.criteriaShipped)}</td>
                    <td data-label="Decisions" className={cn("px-3 py-2.5 text-right", pairCell)}>{formatNumber(c.decisionsAnswered)}</td>
                    <td data-label="Actions" className={cn("px-3 py-2.5 text-right", pairCell)}>{formatNumber(c.actions)}</td>
                    <td data-label="Spend" className={cn("px-3.5 py-2.5 text-right", pairCell)}>{cost > 0 ? formatUsd(cost) : "–"}</td>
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
      info="Progress across planned sprints and roadmap checkpoints for this project."
      className={className}
    >
      <div className="grid gap-3 sm:grid-cols-2 @4xl/main:grid-cols-3">
        {milestones.map((m) => (
          <Card key={m.name} className="gap-2.5 p-3.5">
            <div className="flex items-center justify-between gap-2">
              <span className="font-medium text-sm">{m.name}</span>
              <Badge variant={m.tasksDone === m.tasksTotal && m.tasksTotal > 0 ? "default" : "secondary"}>
                {formatNumber(m.tasksDone)} / {formatNumber(m.tasksTotal)} done
              </Badge>
            </div>
            <Meter value={m.tasksDone} max={Math.max(1, m.tasksTotal)} tone="bg-success" />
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
