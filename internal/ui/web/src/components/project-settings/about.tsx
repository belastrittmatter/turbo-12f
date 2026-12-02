import type { ReactNode } from "react"
import { Link } from "react-router"

import type { ProjectPage } from "@/api/types"
import { toneClasses } from "@/components/status"
import { formatTime } from "@/lib/format"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { roleLabel } from "@/lib/roles"
import { cn } from "@/lib/utils"

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-0.5 py-3 @xl/main:grid-cols-[12rem_minmax(0,1fr)] @xl/main:gap-4">
      <dt className="text-muted-foreground text-sm">{label}</dt>
      <dd className="min-w-0 text-sm [overflow-wrap:anywhere]">{children}</dd>
    </div>
  )
}

const none = (text: string) => <span className="text-muted-foreground">{text}</span>

export function AboutProject({ d }: { d: ProjectPage }) {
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
              <span className="text-muted-foreground inline-flex items-center gap-1.5 text-xs">
                <span aria-hidden className={cn("size-2 rounded-full", repo.healthy ? toneClasses.success.dot : toneClasses.danger.dot)} />
                {repo.healthy ? "Healthy" : "Needs attention"}
              </span>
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
          {roleLabel(d.role)}
        </Fact>
        {d.started > 0 && <Fact label="First conversation">{formatTime(d.started)}</Fact>}
        {d.archived && <Fact label="Status">Archived{d.archivedAt ? ` ${d.archivedAt}` : ""}</Fact>}
      </dl>
    </div>
  )
}
