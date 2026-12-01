import type { ReactNode } from "react"

import type { ProjectPage } from "@/api/types"
import { compactNumber } from "@/components/charts"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { Tip } from "@/components/optics/tooltip"
import { SloppinessMonitor } from "@/components/sloppiness-monitor"
import { DrivenTrack } from "@/components/telemetry/driven-track"
import { modelLabel } from "@/components/telemetry/model-label"
import { ContributorsTile, MilestonesTile, TeamRolesTile } from "@/components/team-metrics"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"
import { MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatDuration, formatNumber, formatPercent, formatUsd } from "@/lib/format"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { ProjectPageFrame, projectApi, projectPath, useProjectName } from "@/pages/project/shared"

/** One label and its value, left and right, with a dot in the colour the bar above uses. */
function Legend({ items }: { items: { color?: string; label: string; value: ReactNode; tip?: string }[] }) {
  return (
    <ul className="space-y-1.5 text-sm">
      {items.map((i) => (
        <li key={i.label} className="flex items-center justify-between gap-3">
          <Tip label={i.tip}>
            <span className="text-muted-foreground flex min-w-0 items-center gap-2">
              {i.color && <span aria-hidden className={cn("size-2 shrink-0 rounded-full", i.color)} />}
              {i.label}
            </span>
          </Tip>
          <span className="font-medium tabular-nums">{i.value}</span>
        </li>
      ))}
    </ul>
  )
}

function Split({ parts, label }: { parts: { value: number; color: string }[]; label: string }) {
  const total = parts.reduce((sum, p) => sum + p.value, 0)
  return (
    <div role="img" aria-label={label} className="bg-muted flex h-2 w-full gap-px overflow-hidden rounded-full">
      {parts.map((p, i) => (
        <span key={i} className={`h-full ${p.color}`} style={{ width: `${total > 0 ? (p.value / total) * 100 : 0}%` }} />
      ))}
    </div>
  )
}

const dash = "–"

function Summary({ d, project }: { d: ProjectPage; project: string }) {
  const found = d.found ?? 0
  const escaped = d.escaped ?? 0
  const total = d.requests.length
  const working = d.spend.seconds
  const share = working + d.waiting > 0 ? formatPercent(working / (working + d.waiting)) : dash
  const cost = d.spend.usd > 0 || d.spend.tokens === 0 ? formatUsd(d.spend.usd) : dash
  return (
    <MetricRow label="Project summary" className="mx-0 border-b-0 @4xl/main:grid-cols-4">
      <MetricCell label="Caught" value={d.catchRate == null ? dash : formatPercent(d.catchRate)} hint={found + escaped > 0 ? `${formatNumber(found)} of ${formatNumber(found + escaped)} problems` : "No problems found"} tip="Problems the checks found before release, out of all the problems found." />
      <MetricCell label="Released" value={total === 0 ? dash : `${formatNumber(d.released ?? 0)}/${formatNumber(total)}`} hint="conversations" />
      <MetricCell label="Working" value={share} hint={working + d.waiting > 0 ? `${formatDuration(working)} of ${formatDuration(working + d.waiting)}` : undefined} tip="Share of the time the factory worked rather than waited for people or checks." />
      <MetricCell label="Spend" value={cost} hint={d.spend.tokens > 0 ? `${compactNumber(d.spend.tokens)} tokens` : undefined} to={projectPath(project, "usage")} />
    </MetricRow>
  )
}

function QualityTile({ d }: { d: ProjectPage }) {
  const found = d.found ?? 0
  const escaped = d.escaped ?? 0
  const slop = d.advisorySlop ?? 0
  const questions = d.questions ?? 0
  return (
    <Tile id="quality" title="Quality">
      <Split
        label={`${found} caught before release, ${escaped} escaped`}
        parts={[
          { value: found, color: "bg-muted-foreground/50" },
          { value: escaped, color: "bg-warning" },
        ]}
      />
      <Legend
        items={[
          { color: "bg-muted-foreground/50", label: "Caught", value: formatNumber(found), tip: "Found by the checks before release." },
          { color: "bg-warning", label: "Escaped", value: formatNumber(escaped), tip: "Got through to release." },
          { label: "Advisory findings", value: formatNumber(slop) },
          { label: "Follow-up questions", value: formatNumber(questions), tip: "Asked by the factory after plans were confirmed." },
        ]}
      />
    </Tile>
  )
}

function DeliveryTile({ d }: { d: ProjectPage }) {
  const total = d.requests.length
  const released = d.released ?? 0
  const met = d.criteriaMet ?? 0
  const planned = d.criteriaTotal ?? 0
  return (
    <Tile id="delivery" title="Delivery">
      <DrivenTrack value={released} max={total} label={`${released} of ${total} conversations released`} />
      <Legend
        items={[
          { label: "Released", value: total === 0 ? dash : `${formatNumber(released)} of ${formatNumber(total)}` },
          { label: "Criteria done", value: planned > 0 ? `${formatNumber(met)} of ${formatNumber(planned)}` : dash, tip: "Agreed criteria met across all conversations." },
        ]}
      />
    </Tile>
  )
}

function TimeTile({ d }: { d: ProjectPage }) {
  const working = d.spend.seconds
  const waiting = d.waiting
  return (
    <Tile id="time" title="Time">
      <Split
        label={`Working ${formatDuration(working)}, waiting ${formatDuration(waiting)}`}
        parts={[
          { value: working, color: "bg-info" },
          { value: waiting, color: "bg-muted-foreground/40" },
        ]}
      />
      <Legend
        items={[
          { color: "bg-info", label: "Working", value: formatDuration(working) },
          { color: "bg-muted-foreground/40", label: "Waiting", value: formatDuration(waiting), tip: "Waiting for people or checks." },
        ]}
      />
    </Tile>
  )
}

function SpendTile({ d, project }: { d: ProjectPage; project: string }) {
  const models = d.models
    .filter((m) => m.tokens > 0)
    .sort((a, b) => b.tokens - a.tokens)
    .slice(0, 5)
  const max = Math.max(1, ...models.map((m) => m.tokens))
  return (
    <Tile id="spend" title="Spend" meta="Tokens" to={projectPath(project, "usage")}>
      {models.length === 0 ? (
        <p className="text-muted-foreground text-sm">–</p>
      ) : (
        <ul className="space-y-1">
          {models.map((m, i) => (
            <li key={`${modelLabel(m)}-${i}`} className="relative flex items-center justify-between gap-3 rounded px-2 py-1.5 text-sm">
              <span aria-hidden className="bg-foreground/[0.07] absolute inset-y-0 left-0 rounded" style={{ width: `${Math.max(2, (m.tokens / max) * 100)}%` }} />
              <span className="relative min-w-0 truncate">{modelLabel(m)}</span>
              <span className="relative font-mono text-xs tabular-nums">{compactNumber(m.tokens)}</span>
            </li>
          ))}
        </ul>
      )}
    </Tile>
  )
}

export function ProjectAnalyticsPage() {
  useTopBarViewSwitch()
  const project = useProjectName()
  const page = usePage<ProjectPage>(projectApi(project))
  const detailed = useDetailed()

  if (isTeamOnly(page)) return <TeamOnlyPage project={project} />

  return (
    <PageBody>
      <ProjectPageFrame project={project} title="Analytics">
        <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
          {(d) => (
            <div className="space-y-4">
              <Summary d={d} project={project} />
              <div className="grid gap-4 md:grid-cols-2">
                <QualityTile d={d} />
                <DeliveryTile d={d} />
                <TimeTile d={d} />
                <SpendTile d={d} project={project} />
              </div>
              {detailed && (
                <div className="space-y-4">
                  <ContributorsTile contributors={d.contributors ?? []} />
                  <TeamRolesTile roles={d.teamRoles ?? []} />
                  <MilestonesTile milestones={d.milestones ?? []} />
                  <SloppinessMonitor project={project} />
                </div>
              )}
            </div>
          )}
        </Loaded>
      </ProjectPageFrame>
    </PageBody>
  )
}
