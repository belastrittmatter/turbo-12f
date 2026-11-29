import { ArrowClockwise, CheckCircle, CircleNotch, GithubLogo, MinusCircle, ShieldCheck, WarningCircle, XCircle } from "@phosphor-icons/react"

import type { CICandidate, CIPage, CIWorkflowRun } from "@/api/types"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ScrollRegion } from "@/components/scroll-region"
import { Tile } from "@/components/ui-kit"
import { formatAgoAt, formatAgo, formatNumber } from "@/lib/format"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { ProjectPageFrame, projectApi, shortId, useProjectName } from "@/pages/project/shared"

const tips = {
  gate: "The release gate's checks for each candidate (a source tree staged for release), with who has signed it off.",
  actions: "Recent GitHub Actions workflow runs of this project's repository.",
}

function VerdictIcon({ verdict }: { verdict: string }) {
  const v = verdict.toLowerCase()
  if (v === "pass") return <CheckCircle className="size-4 text-emerald-600" weight="fill" aria-label="pass" />
  if (v === "fail") return <XCircle className="text-danger size-4" weight="fill" aria-label="fail" />
  return <MinusCircle className="size-4 text-amber-600" weight="fill" aria-label={verdict} />
}

function Candidate({ c, first }: { c: CICandidate; first: boolean }) {
  return (
    <li className="space-y-2.5 px-3.5 py-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-mono text-sm font-medium">tree {shortId(c.tree)}</span>
          <span className="text-muted-foreground font-mono text-xs">commit {shortId(c.commit)}</span>
          <Badge variant={c.pass ? "secondary" : "destructive"}>{c.pass ? "All checks pass" : "Checks failing"}</Badge>
          {first && <Badge variant="outline">Latest</Badge>}
        </div>
        <span className="text-muted-foreground text-xs">{formatAgo(c.at)}</span>
      </div>
      <ul className="grid gap-1.5 sm:grid-cols-2 xl:grid-cols-3">
        {c.checks.map((ck) => (
          <li key={ck.name} className="rounded-md border px-2.5 py-1.5 text-xs">
            <div className="flex items-center justify-between gap-2">
              <span className="font-medium">{ck.name}</span>
              <span className="inline-flex items-center gap-1">
                <VerdictIcon verdict={ck.verdict} />
                {ck.verdict}
              </span>
            </div>
            {ck.findings > 0 && (
              <p className="text-muted-foreground mt-0.5">
                {formatNumber(ck.findings)} finding{ck.findings === 1 ? "" : "s"}
              </p>
            )}
            {ck.failed.length > 0 && <p className="text-danger mt-0.5 line-clamp-2">{ck.failed.join(", ")}</p>}
          </li>
        ))}
      </ul>
      <p className="text-muted-foreground text-xs">{c.signedOff.length > 0 ? `Signed off by ${c.signedOff.join(", ")}` : "Not signed off yet."}</p>
    </li>
  )
}

function RunStatus({ run }: { run: CIWorkflowRun }) {
  if (run.status !== "completed") {
    return (
      <Badge variant="outline" className="gap-1">
        <CircleNotch className="size-3 animate-spin" aria-hidden /> {run.status.replace("_", " ")}
      </Badge>
    )
  }
  const ok = run.conclusion === "success"
  const bad = run.conclusion === "failure" || run.conclusion === "timed_out" || run.conclusion === "startup_failure"
  return <Badge variant={ok ? "secondary" : bad ? "destructive" : "outline"}>{run.conclusion.replace("_", " ") || "completed"}</Badge>
}

function WorkflowRuns({ d }: { d: CIPage }) {
  const repoUrl = d.repository ? safeGitHubRepoURL({ slug: d.repository, url: d.repositoryUrl }) : undefined
  const wf = d.workflows
  return (
    <Tile
      id="ci-actions"
      info={tips.actions}
      title="GitHub Actions"
      icon={<GithubLogo aria-hidden />}
      action={
        repoUrl ? (
          <Button render={<a href={`${repoUrl}/actions`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="outline" size="xs">
            Open on GitHub
          </Button>
        ) : undefined
      }
    >
      {!wf.available ? (
        <Empty className="border">
          <EmptyHeader>
            <EmptyMedia variant="icon">{d.repository ? <WarningCircle /> : <GithubLogo />}</EmptyMedia>
            <EmptyTitle>{d.repository ? "GitHub Actions runs are unavailable" : "No GitHub repository yet"}</EmptyTitle>
            <EmptyDescription>{wf.reason}</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : wf.runs.length === 0 ? (
        <p className="text-muted-foreground text-sm">{wf.reason}</p>
      ) : (
        <ScrollRegion label="GitHub Actions runs" className="rounded-lg border">
          <table className="w-full text-sm">
            <thead>
              <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                <th scope="col" className="px-3 py-2 font-medium">Run</th>
                <th scope="col" className="px-3 py-2 font-medium">Status</th>
                <th scope="col" className="px-3 py-2 font-medium">Branch</th>
                <th scope="col" className="px-3 py-2 font-medium">Event</th>
                <th scope="col" className="px-3 py-2 font-medium">Actor</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">When</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {wf.runs.map((run) => (
                <tr key={run.id} className="align-top">
                  <td className="max-w-md px-3 py-2">
                    {run.url ? (
                      <a href={run.url} target="_blank" rel="noopener noreferrer" className="line-clamp-2 font-medium hover:underline">
                        {run.title || run.name}
                      </a>
                    ) : (
                      <span className="line-clamp-2 font-medium">{run.title || run.name}</span>
                    )}
                    <span className="text-muted-foreground text-xs">
                      {run.name} #{run.number} · <span className="font-mono">{shortId(run.commit)}</span>
                    </span>
                  </td>
                  <td className="px-3 py-2">
                    <RunStatus run={run} />
                  </td>
                  <td className="px-3 py-2 font-mono text-xs">{run.branch}</td>
                  <td className="px-3 py-2 text-xs">{run.event}</td>
                  <td className="px-3 py-2 text-xs">{run.actor}</td>
                  <td className={cn("px-3 py-2 text-right text-xs whitespace-nowrap")}>{formatAgoAt(run.updatedAt || run.createdAt)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollRegion>
      )}
    </Tile>
  )
}

export function ProjectCIPage() {
  const project = useProjectName()
  const page = usePage<CIPage>(projectApi(project, "ci"))

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <ProjectPageFrame
            project={project}
            title="CI"
            description="Release gate checks for every candidate, and the GitHub Actions runs of this project's repository."
            actions={
              <Button type="button" variant="outline" size="sm" onClick={page.refetch}>
                <ArrowClockwise aria-hidden /> Refresh
              </Button>
            }
          >
            <div className="space-y-4">
              <Tile id="ci-gate" info={tips.gate} title="Gate checks" icon={<ShieldCheck aria-hidden />}>
                {d.candidates.length === 0 ? (
                  <p className="text-muted-foreground text-sm">The release gate has not checked a candidate for this project yet. Checks appear here once a conversation is staged for release.</p>
                ) : (
                  <ul className="divide-y rounded-lg border">
                    {d.candidates.map((c, i) => (
                      <Candidate key={c.tree} c={c} first={i === 0} />
                    ))}
                  </ul>
                )}
              </Tile>

              <WorkflowRuns d={d} />

              {d.workflows.available && d.workflows.runs.some((r) => r.conclusion === "failure") && (
                <Alert variant="destructive">
                  <WarningCircle aria-hidden />
                  <AlertTitle>A recent GitHub Actions run failed</AlertTitle>
                  <AlertDescription>Open the failing run on GitHub for its logs.</AlertDescription>
                </Alert>
              )}
            </div>
          </ProjectPageFrame>
        )}
      </Loaded>
    </PageBody>
  )
}
