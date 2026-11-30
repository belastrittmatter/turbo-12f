import { WarningCircle } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { ProjectPage } from "@/api/types"
import { BarList, compactNumber } from "@/components/charts"
import { buttonVariants } from "@/components/optics/button"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { SloppinessMonitor } from "@/components/sloppiness-monitor"
import { DrivenTrack } from "@/components/telemetry/driven-track"
import { modelLabel } from "@/components/telemetry/model-label"
import { plural, TelemetrySection } from "@/components/telemetry/section"
import { ContributorsTile, MilestonesTile, TeamRolesTile } from "@/components/team-metrics"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatDuration, formatNumber, formatPercent, formatUsd } from "@/lib/format"
import { usePage } from "@/lib/use-page"
import { ProjectPageFrame, projectApi, projectPath, useProjectName } from "@/pages/project/shared"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"

function Legend({ items }: { items: { color: string; label: string; value: string }[] }) {
  return (
    <ul className="text-muted-foreground mt-3 flex flex-wrap gap-x-6 gap-y-1 text-sm">
      {items.map((i) => (
        <li key={i.label} className="flex items-center gap-2">
          <span className={`size-2.5 rounded-full ${i.color}`} aria-hidden />
          {i.label}
          <span className="text-foreground font-medium tabular-nums">{i.value}</span>
        </li>
      ))}
    </ul>
  )
}

function Split({ parts, label }: { parts: { value: number; color: string }[]; label: string }) {
  const total = parts.reduce((sum, p) => sum + p.value, 0)
  return (
    <div role="img" aria-label={label} className="bg-muted flex h-3 w-full gap-px overflow-hidden rounded-full">
      {parts.map((p, i) => (
        <span key={i} className={`h-full ${p.color}`} style={{ width: `${total > 0 ? (p.value / total) * 100 : 0}%` }} />
      ))}
    </div>
  )
}

function QualitySection({ d }: { d: ProjectPage }) {
  const found = d.found ?? 0
  const escaped = d.escaped ?? 0
  const slop = d.advisorySlop ?? 0
  const questions = d.questions ?? 0
  const answer = d.catchRate == null ? "No problems have been found yet." : `${formatPercent(d.catchRate)} of problems were caught before release.`
  return (
    <TelemetrySection id="quality" title="Quality" answer={answer}>
      <Split
        label={`${found} caught before release, ${escaped} escaped`}
        parts={[
          { value: found, color: "bg-success" },
          { value: escaped, color: "bg-danger" },
        ]}
      />
      <Legend
        items={[
          { color: "bg-success", label: "Caught before release", value: formatNumber(found) },
          { color: "bg-danger", label: "Escaped to release", value: formatNumber(escaped) },
        ]}
      />
      {escaped > 0 && (
        <p className="text-danger mt-4 flex items-center gap-1.5 text-sm">
          <WarningCircle className="size-4 shrink-0" weight="fill" aria-hidden />
          {plural(escaped, "problem")} got through to release.
        </p>
      )}
      <p className="text-muted-foreground mt-4 text-sm">
        {slop === 0 ? "No advisory findings." : `${plural(slop, "advisory finding")} for the team to look at.`}{" "}
        {questions > 0 && `The factory asked ${plural(questions, "follow-up question")} after plans were confirmed.`}
      </p>
    </TelemetrySection>
  )
}

function DeliverySection({ d }: { d: ProjectPage }) {
  const total = d.requests.length
  const released = d.released ?? 0
  const met = d.criteriaMet ?? 0
  const planned = d.criteriaTotal ?? 0
  return (
    <TelemetrySection id="delivery" title="Delivery" answer={total === 0 ? "Nothing has been asked for yet." : `${released} of ${plural(total, "conversation")} released.`}>
      <DrivenTrack value={released} max={total} label={`${released} of ${total} conversations released`} />
      {planned > 0 && (
        <p className="text-muted-foreground mt-4 text-sm tabular-nums">
          <span className="text-foreground font-medium">{formatNumber(met)}</span> of {formatNumber(planned)} agreed criteria are done across all conversations.
        </p>
      )}
    </TelemetrySection>
  )
}

function TimeSection({ d }: { d: ProjectPage }) {
  const working = d.spend.seconds
  const waiting = d.waiting
  const share = working + waiting > 0 ? working / (working + waiting) : 0
  return (
    <TelemetrySection id="time" title="Time" answer={working + waiting === 0 ? "No time recorded yet." : `The factory worked ${formatPercent(share)} of the time; the rest it waited.`}>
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
          { color: "bg-muted-foreground/40", label: "Waiting for people or checks", value: formatDuration(waiting) },
        ]}
      />
    </TelemetrySection>
  )
}

function SpendSection({ d, project }: { d: ProjectPage; project: string }) {
  const models = d.models
    .filter((m) => m.tokens > 0)
    .sort((a, b) => b.tokens - a.tokens)
    .slice(0, 5)
  const cost = d.spend.usd > 0 || d.spend.tokens === 0 ? formatUsd(d.spend.usd) : "Cost not reported"
  return (
    <TelemetrySection
      id="spend"
      title="Spend"
      answer={d.spend.tokens === 0 ? "Nothing spent yet." : `${cost} for ${compactNumber(d.spend.tokens)} tokens.`}
      action={
        <Link to={projectPath(project, "usage")} className={buttonVariants({ variant: "outline", size: "sm" })}>
          See usage over time
        </Link>
      }
    >
      <BarList rows={models.map((m) => ({ label: modelLabel(m), value: m.tokens, tone: "bg-chart-2" }))} format={compactNumber} empty="No model usage yet." />
    </TelemetrySection>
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
      <ProjectPageFrame project={project} title="Analytics" description="How well, how fast and at what cost this project's conversations are going.">
        <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
          {(d) => (
            <div>
              <QualitySection d={d} />
              <DeliverySection d={d} />
              <TimeSection d={d} />
              <SpendSection d={d} project={project} />
              {detailed && (
                <div className="space-y-4 border-t pt-7">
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
