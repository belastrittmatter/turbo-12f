import { ArrowClockwise, ArrowSquareOut, CaretDown, GithubLogo, WarningCircle } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { CICandidate, CIPage, CIWorkflowRun } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { Outcome, type OutcomeTone } from "@/components/project/outcome"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatAgo, formatAgoAt, formatNumber } from "@/lib/format"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { ProjectPageFrame, projectApi, projectPath, shortId, useProjectName } from "@/pages/project/shared"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"

const checkTone = (verdict: string): OutcomeTone => {
  const v = verdict.toLowerCase()
  return v === "pass" ? "success" : v === "fail" ? "danger" : "warning"
}

/** Failing versions first, then passing ones, each group newest first. */
function byUrgency(candidates: CICandidate[]): CICandidate[] {
  return [...candidates].sort((a, b) => Number(a.pass) - Number(b.pass) || b.at - a.at)
}

function Version({ c, latest, detailed }: { c: CICandidate; latest: boolean; detailed: boolean }) {
  const failing = c.checks.filter((ck) => ck.verdict.toLowerCase() !== "pass")
  const checks = [...c.checks].sort((a, b) => Number(a.verdict.toLowerCase() === "pass") - Number(b.verdict.toLowerCase() === "pass"))
  const summary = c.pass ? (c.checks.length === 1 ? "The check passes" : `All ${formatNumber(c.checks.length)} checks pass`) : `${formatNumber(failing.length)} of ${formatNumber(c.checks.length)} ${c.checks.length === 1 ? "check fails" : "checks fail"}`
  return (
    <li className="relative">
      {!c.pass && <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />}
      <details open={!c.pass} className={cn("group", !c.pass && "pl-5")}>
        <summary className="focus-visible:ring-ring/50 hover:bg-muted/40 flex cursor-pointer list-none flex-wrap items-center justify-between gap-x-6 gap-y-1 px-1 py-3 outline-none focus-visible:ring-2 [&::-webkit-details-marker]:hidden">
          <span className="flex flex-wrap items-center gap-x-4 gap-y-1">
            <Outcome tone={c.pass ? "success" : "danger"}>{summary}</Outcome>
            <span className="text-muted-foreground font-mono text-xs">
              version {shortId(c.tree)}
              {detailed ? ` · commit ${shortId(c.commit)}` : ""}
            </span>
            {latest && <span className="text-muted-foreground text-xs">Latest</span>}
          </span>
          <span className="text-muted-foreground flex items-center gap-2 text-sm">
            {c.signedOff.length > 0 ? `Signed off by ${c.signedOff.join(", ")}` : "Not signed off yet"}
            <span aria-hidden>·</span>
            {formatAgo(c.at)}
            <CaretDown className="size-4 transition-transform group-open:rotate-180 motion-reduce:transition-none" aria-hidden />
          </span>
        </summary>
        <ul className="grid gap-x-8 pt-1 pb-4 pl-1 sm:grid-cols-2 xl:grid-cols-3">
          {checks.map((ck) => (
            <li key={ck.name} className="py-1.5 text-sm">
              <div className="flex items-center justify-between gap-3">
                <span className="font-medium">{ck.name}</span>
                <Outcome tone={checkTone(ck.verdict)} className="text-xs">
                  {ck.verdict}
                </Outcome>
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

function runLook(run: CIWorkflowRun): { tone: OutcomeTone; label: string; rank: number } {
  if (run.status !== "completed") return { tone: "info", label: run.status.replace("_", " "), rank: 1 }
  if (run.conclusion === "success") return { tone: "success", label: "Passed", rank: 2 }
  if (bad.has(run.conclusion)) return { tone: "danger", label: run.conclusion === "timed_out" ? "Timed out" : "Failed", rank: 0 }
  return { tone: "neutral", label: (run.conclusion || "completed").replace("_", " ").replace(/^./, (c) => c.toUpperCase()), rank: 2 }
}

function WorkflowRuns({ d, detailed }: { d: CIPage; detailed: boolean }) {
  const repoUrl = d.repository ? safeGitHubRepoURL({ slug: d.repository, url: d.repositoryUrl }) : undefined
  const wf = d.workflows
  const runs = wf.runs
    .map((run) => ({ run, look: runLook(run) }))
    .sort((a, b) => a.look.rank - b.look.rank || Date.parse(b.run.updatedAt || b.run.createdAt) - Date.parse(a.run.updatedAt || a.run.createdAt))
  return (
    <section aria-labelledby="ci-actions" className="space-y-1">
      <div className="flex flex-wrap items-end justify-between gap-2">
        <h2 id="ci-actions" className="flex items-center gap-2 text-lg font-semibold">
          <GithubLogo className="size-5" aria-hidden /> GitHub Actions
        </h2>
        {repoUrl && (
          <Button render={<a href={`${repoUrl}/actions`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="outline" size="sm">
            Open on GitHub <ArrowSquareOut aria-hidden />
          </Button>
        )}
      </div>
      {!wf.available ? (
        <Empty className="mt-3 border">
          <EmptyHeader>
            <EmptyMedia variant="icon">{d.repository ? <WarningCircle /> : <GithubLogo />}</EmptyMedia>
            <EmptyTitle>{d.repository ? "GitHub Actions runs are unavailable" : "No GitHub repository yet"}</EmptyTitle>
            <EmptyDescription>{wf.reason}</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : runs.length === 0 ? (
        <p className="text-muted-foreground pt-2 text-sm">{wf.reason}</p>
      ) : (
        <ul className="divide-y">
          {runs.map(({ run, look }) => (
            <li key={run.id} className="relative flex flex-wrap items-center justify-between gap-x-6 gap-y-2 py-3 pr-1 pl-1">
              {look.tone === "danger" && <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />}
              <div className={cn("flex min-w-0 flex-1 basis-80 items-start gap-4", look.tone === "danger" && "pl-4")}>
                <Outcome tone={look.tone} className="w-24 shrink-0">
                  {look.label}
                </Outcome>
                <div className="min-w-0">
                  <p className="line-clamp-2 font-medium text-pretty">{run.title || run.name}</p>
                  <p className="text-muted-foreground text-sm">
                    {run.name} #{run.number} on <span className="font-mono text-xs">{run.branch}</span> by {run.actor}, {formatAgoAt(run.updatedAt || run.createdAt)}
                    {detailed && (
                      <>
                        {" "}
                        <span className="font-mono text-xs">
                          {run.event} · {shortId(run.commit)}
                        </span>
                      </>
                    )}
                  </p>
                </div>
              </div>
              {run.url && (
                <Button render={<a href={run.url} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant={look.tone === "danger" ? "outline" : "ghost"} size="sm">
                  View logs <ArrowSquareOut aria-hidden />
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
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
              description="Whether the checks pass on each version of the project, and what GitHub Actions says."
              actions={
                <>
                  <Button type="button" variant="outline" size="sm" onClick={page.refetch}>
                    <ArrowClockwise aria-hidden /> Refresh
                  </Button>
                </>
              }
            >
              <div className="space-y-10">
                <section aria-labelledby="ci-gate" className="space-y-1">
                  <div className="flex flex-wrap items-end justify-between gap-2">
                    <h2 id="ci-gate" className="text-lg font-semibold">
                      Release checks
                    </h2>
                    <Button render={<Link to={projectPath(project, "deployments")} />} nativeButton={false} variant="ghost" size="sm">
                      Open deployments
                    </Button>
                  </div>
                  {versions.length === 0 ? (
                    <p className="text-muted-foreground text-sm text-pretty">Nothing has been checked yet. Checks run once a conversation is lined up for release.</p>
                  ) : (
                    <ul className="divide-y">
                      {versions.map((c) => (
                        <Version key={c.tree} c={c} latest={c.tree === newest?.tree} detailed={detailed} />
                      ))}
                    </ul>
                  )}
                </section>

                <WorkflowRuns d={d} detailed={detailed} />
              </div>
            </ProjectPageFrame>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
