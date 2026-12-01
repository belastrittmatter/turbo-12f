import { ArrowClockwise, ArrowSquareOut, CaretDown, CircleDashed, GithubLogo, WarningCircle } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { CICandidate, CIPage, CIWorkflowRun } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Tip } from "@/components/optics/tooltip"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { checksStanding, DotWord, EmptyLine } from "@/components/project/standing"
import type { Tone } from "@/components/status"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"
import { Tile } from "@/components/ui-kit"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatAgo, formatAgoAt, formatDuration, formatNumber } from "@/lib/format"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { ProjectPageFrame, projectApi, projectPath, shortId, useProjectName } from "@/pages/project/shared"

const checkTone = (verdict: string): Tone => {
  const v = verdict.toLowerCase()
  return v === "pass" ? "success" : v === "fail" ? "danger" : "warn"
}

/** Failing versions first, then passing ones, each group newest first. */
function byUrgency(candidates: CICandidate[]): CICandidate[] {
  return candidates.toSorted((a, b) => Number(a.pass) - Number(b.pass) || b.at - a.at)
}

function Version({ c, latest, detailed }: { c: CICandidate; latest: boolean; detailed: boolean }) {
  const standing = checksStanding(c.checks)
  const checks = c.checks.toSorted((a, b) => Number(a.verdict.toLowerCase() === "pass") - Number(b.verdict.toLowerCase() === "pass"))
  return (
    <li className="relative">
      {!c.pass && <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />}
      <details open={!c.pass} className="group">
        <summary className="focus-visible:ring-ring/50 hover:bg-muted/40 flex list-none flex-wrap items-center justify-between gap-x-6 gap-y-1 px-4 py-3 outline-none focus-visible:ring-2 [&::-webkit-details-marker]:hidden">
          <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <DotWord tone={standing.tone}>{standing.word}</DotWord>
            <span className="text-muted-foreground text-xs tabular-nums">{standing.ratio}</span>
            <Tip label={c.signedOff.length > 0 ? `Signed off by ${c.signedOff.join(", ")}` : "Not signed off yet"}>
              <span className="font-mono text-xs">
                {shortId(c.tree)}
                {detailed && <span className="text-muted-foreground"> {shortId(c.commit)}</span>}
              </span>
            </Tip>
            {latest && <span className="text-muted-foreground text-xs">Latest</span>}
          </span>
          <span className="text-muted-foreground flex items-center gap-2 text-xs tabular-nums">
            {formatAgo(c.at)}
            <CaretDown className="size-4 transition-transform group-open:rotate-180 motion-reduce:transition-none" aria-hidden />
          </span>
        </summary>
        <ul className="grid gap-x-8 px-4 pt-1 pb-4 sm:grid-cols-2 @5xl/main:grid-cols-3">
          {checks.map((ck) => (
            <li key={ck.name} className="py-1.5 text-sm">
              <div className="flex items-center justify-between gap-3">
                <span className="font-medium">{ck.name}</span>
                <DotWord tone={checkTone(ck.verdict)} className="text-xs capitalize">
                  {ck.verdict}
                </DotWord>
              </div>
              {ck.findings > 0 && (
                <p className="text-muted-foreground text-xs">
                  {formatNumber(ck.findings)} {ck.findings === 1 ? "finding" : "findings"}
                </p>
              )}
              {ck.failed.length > 0 && <p className="text-danger line-clamp-2 text-xs">{ck.failed.join(", ")}</p>}
            </li>
          ))}
        </ul>
      </details>
    </li>
  )
}

const bad = new Set(["failure", "timed_out", "startup_failure"])

function runLook(run: CIWorkflowRun): { tone: Tone; label: string; rank: number } {
  if (run.status !== "completed") return { tone: "info", label: run.status.replace("_", " ").replace(/^./, (c) => c.toUpperCase()), rank: 1 }
  if (run.conclusion === "success") return { tone: "success", label: "Passed", rank: 2 }
  if (bad.has(run.conclusion)) return { tone: "danger", label: run.conclusion === "timed_out" ? "Timed out" : "Failed", rank: 0 }
  return { tone: "neutral", label: (run.conclusion || "completed").replace("_", " ").replace(/^./, (c) => c.toUpperCase()), rank: 2 }
}

/** How long a finished run took, from GitHub's created and updated times; unknown while it runs. */
function runSeconds(run: CIWorkflowRun): number | null {
  if (run.status !== "completed") return null
  const seconds = (Date.parse(run.updatedAt) - Date.parse(run.createdAt)) / 1000
  return Number.isFinite(seconds) && seconds >= 0 ? seconds : null
}

function WorkflowRuns({ d, detailed }: { d: CIPage; detailed: boolean }) {
  const repoUrl = d.repository ? safeGitHubRepoURL({ slug: d.repository, url: d.repositoryUrl }) : undefined
  const wf = d.workflows
  const runs = wf.runs
    .map((run) => ({ run, look: runLook(run) }))
    .sort((a, b) => a.look.rank - b.look.rank || Date.parse(b.run.updatedAt || b.run.createdAt) - Date.parse(a.run.updatedAt || a.run.createdAt))
  return (
    <Tile
      id="ci-actions"
      title="GitHub Actions"
      icon={<GithubLogo className="size-4" aria-hidden />}
      meta={runs.length > 0 ? runs.length : undefined}
      className="overflow-hidden"
      action={
        repoUrl && (
          <Tip label="Open on GitHub">
            <Button render={<a href={`${repoUrl}/actions`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="ghost" size="icon-sm" aria-label="Open on GitHub">
              <ArrowSquareOut aria-hidden />
            </Button>
          </Tip>
        )
      }
    >
      {!wf.available ? (
        <EmptyLine icon={d.repository ? WarningCircle : CircleDashed} tone={d.repository ? "warn" : "neutral"} tip={wf.reason}>
          {d.repository ? "GitHub Actions could not be read" : "No GitHub repository yet"}
        </EmptyLine>
      ) : runs.length === 0 ? (
        <EmptyLine icon={CircleDashed} tip={wf.reason}>
          No runs yet
        </EmptyLine>
      ) : (
        <ul className="-mx-4 -mb-4 divide-y border-t">
          {runs.map(({ run, look }) => {
            const seconds = runSeconds(run)
            const subtitle = run.title === run.name ? "" : run.title
            return (
              <li key={run.id} className="hover:bg-muted/40 relative grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-6 gap-y-1 px-4 py-3 transition-colors sm:grid-cols-[minmax(0,1fr)_7rem_4rem_5rem]">
                {look.tone === "danger" && <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />}
                <div className="min-w-0">
                  <div className="flex min-w-0 items-baseline gap-2">
                    {run.url ? (
                      <a href={run.url} target="_blank" rel="noopener noreferrer" className="focus-visible:ring-ring/50 rounded font-medium outline-none after:absolute after:inset-0 focus-visible:ring-2">
                        {run.name}
                      </a>
                    ) : (
                      <span className="font-medium">{run.name}</span>
                    )}
                    <span className="text-muted-foreground truncate font-mono text-xs">{run.branch}</span>
                  </div>
                  {(subtitle || detailed) && (
                    <p className="text-muted-foreground line-clamp-1 text-sm">
                      {subtitle}
                      {detailed && <span className={cn("font-mono text-xs", subtitle && "ml-2")}>{run.event} · {shortId(run.commit)}</span>}
                    </p>
                  )}
                </div>
                <DotWord tone={look.tone} pulse={look.tone === "info"} className="justify-self-end sm:justify-self-start">
                  {look.label}
                </DotWord>
                <span className="text-muted-foreground hidden text-right text-xs tabular-nums sm:block">{seconds === null ? "–" : formatDuration(seconds)}</span>
                <span className="text-muted-foreground hidden text-right text-xs tabular-nums sm:block">{formatAgoAt(run.updatedAt || run.createdAt)}</span>
              </li>
            )
          })}
        </ul>
      )}
    </Tile>
  )
}

export function ProjectCIPage() {
  useTopBarViewSwitch()
  const project = useProjectName()
  const detailed = useDetailed()
  const page = usePage<CIPage>(projectApi(project, "ci"))

  if (isTeamOnly(page)) return <TeamOnlyPage project={project} />

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const versions = byUrgency(d.candidates)
          const newest = d.candidates.reduce<CICandidate | undefined>((a, c) => (!a || c.at > a.at ? c : a), undefined)
          return (
            <ProjectPageFrame
              project={project}
              title="CI"
              actions={
                <Button type="button" variant="outline" size="sm" onClick={page.refetch}>
                  <ArrowClockwise aria-hidden /> Refresh
                </Button>
              }
            >
              <div className="space-y-4">
                <Tile id="ci-gate" title="Release checks" meta={versions.length > 0 ? versions.length : undefined} to={projectPath(project, "deployments")} className="overflow-hidden">
                  {versions.length === 0 ? (
                    <EmptyLine icon={CircleDashed}>Nothing checked yet</EmptyLine>
                  ) : (
                    <ul className="-mx-4 -mb-4 divide-y border-t">
                      {versions.map((c) => (
                        <Version key={c.tree} c={c} latest={c.tree === newest?.tree} detailed={detailed} />
                      ))}
                    </ul>
                  )}
                </Tile>

                <WorkflowRuns d={d} detailed={detailed} />
              </div>
            </ProjectPageFrame>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
