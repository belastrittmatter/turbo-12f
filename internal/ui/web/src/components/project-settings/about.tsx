import { CheckCircle, WarningCircle } from "@phosphor-icons/react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import type { ProjectPage } from "@/api/types"
import { formatTime } from "@/lib/format"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { projectPath } from "@/pages/project/shared"

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-0.5 py-3 sm:grid-cols-[12rem_minmax(0,1fr)] sm:gap-4">
      <dt className="text-muted-foreground text-sm">{label}</dt>
      <dd className="min-w-0 text-sm break-words">{children}</dd>
    </div>
  )
}

const none = (text: string) => <span className="text-muted-foreground">{text}</span>

export function AboutProject({ d, detailed }: { d: ProjectPage; detailed: boolean }) {
  const repo = d.repository
  const repoUrl = repo.slug ? safeGitHubRepoURL({ slug: repo.slug, url: repo.url }) : undefined
  return (
    <div className="max-w-3xl">
      <dl className="divide-y border-y">
        <Fact label="Name">
          <span className="font-mono">{d.project}</span>
        </Fact>
        <Fact label="Type">{repo.stack || repo.projectType ? repo.stack || repo.projectType : none("Not detected")}</Fact>
        <Fact label="Repository">
          {repo.slug ? (
            <span className="inline-flex flex-wrap items-center gap-x-3 gap-y-1">
              {repoUrl ? (
                <a href={repoUrl} target="_blank" rel="noopener noreferrer" className="font-mono underline underline-offset-2">
                  {repo.slug}
                </a>
              ) : (
                <span className="font-mono">{repo.slug}</span>
              )}
              {repo.healthy ? (
                <span className="text-success inline-flex items-center gap-1 text-xs">
                  <CheckCircle className="size-3.5" weight="fill" aria-hidden /> Healthy
                </span>
              ) : (
                <span className="text-danger inline-flex items-center gap-1 text-xs">
                  <WarningCircle className="size-3.5" weight="fill" aria-hidden /> Needs attention
                </span>
              )}
            </span>
          ) : (
            none("Not on GitHub yet")
          )}
          {!repo.healthy && repo.diagnostic && <p className="text-danger mt-1 text-xs">{repo.diagnostic}</p>}
        </Fact>
        <Fact label="Changes land on">{repo.stagingBranch ? <span className="font-mono">{repo.stagingBranch}</span> : none("No test branch")}</Fact>
        <Fact label="Releases go to">{repo.defaultBranch ? <span className="font-mono">{repo.defaultBranch}</span> : none("No live branch")}</Fact>
        <Fact label="Team">
          {d.team ? (
            <Link to={`/t/${encodeURIComponent(d.team.slug)}`} className="underline underline-offset-2">
              {d.team.name}
            </Link>
          ) : (
            none("No team")
          )}
        </Fact>
        <Fact label="Your access">
          <span className="capitalize">{d.level}</span>
        </Fact>
        {d.started > 0 && <Fact label="First conversation">{formatTime(d.started)}</Fact>}
        {d.archived && <Fact label="Status">Archived{d.archivedAt ? ` ${d.archivedAt}` : ""}</Fact>}
      </dl>
      {!detailed && (
        <p className="text-muted-foreground mt-3 flex flex-wrap items-center gap-x-3 text-sm">
          Name, type and branches come from the project's own configuration.
          <Link to={`${projectPath(d.project, "settings")}?view=detailed&tab=preferences`} className="text-foreground underline underline-offset-2">
            Show it under Detailed
          </Link>
        </p>
      )}
    </div>
  )
}
