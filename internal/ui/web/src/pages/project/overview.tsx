import { Archive, ArrowSquareOut, Plus, UsersThree, WarningCircle } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { ProjectPage } from "@/api/types"
import { RuleSuggestions } from "@/components/account/usage-sections"
import type { SelectedIssue } from "@/components/issue-picker"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ProjectShareDialog } from "@/components/project-share-dialog"
import { ProjectComposer } from "@/components/project/composer"
import { ConversationsTable } from "@/components/project/conversations-table"
import { ClientCharts, ProjectFacts, ProjectFigures } from "@/components/project/detail"
import { GitHubIssues } from "@/components/project/github-issues"
import { InProgress } from "@/components/project/in-progress"
import { NeedsYou } from "@/components/project/needs-you"
import { ChecksHealth, LatestRelease } from "@/components/project/pit-rail"
import { DotWord } from "@/components/project/standing"
import { MilestonesTile } from "@/components/team-metrics"
import { FactoryProjectPanels } from "@/components/views/factory-project"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { useAudience } from "@/lib/audience"
import { formatNumber } from "@/lib/format"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { fetchHome } from "@/lib/home"
import { factoryLayout } from "@/lib/persona"
import { refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"
import { ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"

export function ProjectOverviewPage() {
  useTopBarViewSwitch()
  const project = useProjectName()
  const page = usePage<ProjectPage>(projectApi(project), 5000)

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => <ProjectBody project={project} d={d} refetch={page.refetch} />}
      </Loaded>
    </PageBody>
  )
}

function ArchivedNotice({ project, canRestore, refetch }: { project: string; canRestore: boolean; refetch: () => void }) {
  const restore = async () => {
    try {
      const res = await api.post<{ notice: string }>(`${projectApi(project)}/archive`, { archived: "0" })
      toast.success(res.notice)
      await Promise.all([fetchHome().catch(() => undefined), refreshProjects()])
      refetch()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not restore project.")
    }
  }
  return (
    <Alert>
      <Archive aria-hidden />
      <AlertTitle>Archived</AlertTitle>
      {canRestore && (
        <AlertDescription>
          <Button type="button" variant="outline" size="sm" onClick={() => void restore()}>
            <Archive aria-hidden /> Restore project
          </Button>
        </AlertDescription>
      )}
    </Alert>
  )
}

function ProjectBody({ project, d, refetch }: { project: string; d: ProjectPage; refetch: () => void }) {
  const [composeOpen, setComposeOpen] = useState(false)
  const [shareOpen, setShareOpen] = useState(false)
  const [composeIssues, setComposeIssues] = useState<SelectedIssue[]>([])
  const detailed = useDetailed()
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const audience = useAudience({ operator, role: d.role })
  const layout = factoryLayout(audience.persona)
  const client = d.role === "client"
  const factory = audience.view === "factory" && !client
  const repo = d.repository
  const repoUrl = repo.slug ? safeGitHubRepoURL({ slug: repo.slug, url: repo.url }) : undefined
  const canStart = d.canStart && !d.archived
  const approvals = factory ? (d.approvals ?? []) : []
  const proposals = factory ? (d.proposals ?? []) : []
  const proposalErrors = factory ? (d.proposalErrors ?? []) : []
  const waitingProposals = proposals.some((p) => p.status === "proposed")
  const showRules = factory && (waitingProposals || detailed)

  return (
    <ProjectPageFrame
      project={project}
      eyebrow={
        d.team ? (
          <Link to={`/t/${encodeURIComponent(d.team.slug)}`} className="hover:text-foreground underline-offset-4 hover:underline">
            {d.team.name}
          </Link>
        ) : null
      }
      title={project}
      actions={
        <>
          {d.preview.running && (
            <Button render={<a href={d.preview.url} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="outline" size="sm">
              <ArrowSquareOut aria-hidden /> Open the test site
            </Button>
          )}
          {(d.canManageAccess || !client) && (
            <Button type="button" variant="outline" size="sm" onClick={() => setShareOpen(true)}>
              <UsersThree aria-hidden />
              {d.canManageAccess ? ((d.memberCount ?? 0) > 0 ? `Share (${d.memberCount})` : "Share") : "Access"}
            </Button>
          )}
          {canStart && (
            <Button type="button" size="sm" onClick={() => setComposeOpen((o) => !o)}>
              <Plus aria-hidden /> {composeOpen ? "Hide composer" : "New conversation"}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-8">
        <ProjectShareDialog key={project} project={project} open={shareOpen} onOpenChange={setShareOpen} onChanged={refetch} />
        {d.archived && <ArchivedNotice project={project} canRestore={d.canManageAccess} refetch={refetch} />}

        {!repo.healthy && (
          <Alert variant="destructive">
            <WarningCircle aria-hidden />
            <AlertTitle>Repository unavailable</AlertTitle>
            <AlertDescription>{repo.diagnostic || "The local Git repository is missing or its configuration cannot be read."}</AlertDescription>
          </Alert>
        )}

        {composeOpen && canStart && (
          <ProjectComposer
            key={composeIssues.map((i) => i.ref).join(",")}
            project={project}
            repoSlug={repo.slug}
            initialIssues={composeIssues}
            onCancel={() => {
              setComposeOpen(false)
              setComposeIssues([])
            }}
          />
        )}

        <div className="space-y-4">
          <NeedsYou d={d} approvals={approvals} canStart={canStart} onChanged={refetch} />
          <InProgress d={d} canStart={canStart} onStart={() => setComposeOpen(true)} />
          <section aria-label="Release and checks" className="grid gap-4 @3xl/main:grid-cols-2">
            <LatestRelease project={project} release={d.release} />
            <ChecksHealth project={project} release={d.release} showChecks={!client} />
          </section>
          {proposalErrors.length > 0 && (
            <Alert variant="destructive">
              <WarningCircle aria-hidden />
              <AlertTitle>Rule suggestions could not be fully loaded or saved</AlertTitle>
              <AlertDescription>
                <ul className="list-disc space-y-0.5 pl-4 text-xs">
                  {proposalErrors.map((e) => (
                    <li key={e}>{e}</li>
                  ))}
                </ul>
              </AlertDescription>
            </Alert>
          )}
          {showRules && <RuleSuggestions d={{ proposals }} />}
        </div>

        {detailed && (
          <div className="space-y-4">
            <ProjectFigures d={d} milestone={!factory} />
            {factory ? <FactoryProjectPanels layout={layout} project={project} d={d} /> : <ClientCharts d={d} />}
            {d.requests.length > 0 && <ConversationsTable d={d} />}
            {factory && layout !== "checks" && d.milestones.length > 0 && <MilestonesTile milestones={d.milestones} />}
            {factory && layout !== "checks" && repo.slug && (
              <GitHubIssues
                repoSlug={repo.slug}
                repoUrl={repoUrl ?? undefined}
                canStart={canStart}
                onWorkOnIssue={(iss) => {
                  setComposeIssues([{ ref: iss.ref, url: iss.url, title: iss.title, state: iss.state, author: iss.author }])
                  setComposeOpen(true)
                  window.scrollTo({ top: 0, behavior: "smooth" })
                }}
              />
            )}
            <ProjectFacts d={d} />
          </div>
        )}

        {d.unreadable > 0 && (
          <DotWord tone="warn" tip="These conversations could not be read and are not counted.">
            {formatNumber(d.unreadable)} unreadable
          </DotWord>
        )}
      </div>
    </ProjectPageFrame>
  )
}
