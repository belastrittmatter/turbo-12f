import { ArrowsClockwise, ArrowSquareOut, GitPullRequest, GithubLogo, ListChecks, Plus, X } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"

import type { GitHubProjectView } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Textarea } from "@/components/optics/textarea"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import type { RunAction } from "@/lib/use-actions"

const kindLabel: Record<string, string> = {
  plan: "Plan",
  feature: "Feature",
  custom: "Issue",
}

export function GitHubProjectCard({
  id,
  project,
  canManage,
  disabled,
  run,
}: {
  id: string
  project?: GitHubProjectView
  canManage: boolean
  disabled: boolean
  run: RunAction
}) {
  const [creating, setCreating] = useState(false)
  const [title, setTitle] = useState("")
  const [body, setBody] = useState("")

  const repoSlug = project?.repo ?? ""
  const repoURL = project?.url || (repoSlug ? safeGitHubRepoURL({ slug: repoSlug }) : "") || ""
  const issues = project?.issues ?? []

  const syncNow = () => {
    void run(`/api/c/${id}/github/sync`, {}, "Plan and issues synced to GitHub.")
  }

  const submitIssue = async (e: FormEvent) => {
    e.preventDefault()
    const clean = title.trim()
    if (!clean) return
    const ok = await run(`/api/c/${id}/github/issues`, { title: clean, body: body.trim() }, "GitHub issue created.")
    if (ok) {
      setTitle("")
      setBody("")
      setCreating(false)
    }
  }

  return (
    <Card className="gap-4 p-5" aria-label="GitHub project management">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2.5">
          <GithubLogo className="size-5 shrink-0" aria-hidden />
          <div className="min-w-0">
            <h3 className="text-sm font-semibold">GitHub Repository &amp; Issues</h3>
            {repoSlug ? (
              repoURL ? (
                <a
                  href={repoURL}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-primary inline-flex items-center gap-1 font-mono text-xs underline-offset-2 hover:underline"
                >
                  <span>{repoSlug}</span>
                  <ArrowSquareOut className="size-3" aria-hidden />
                </a>
              ) : (
                <span className="text-muted-foreground font-mono text-xs">{repoSlug}</span>
              )
            ) : (
              <p className="text-muted-foreground text-xs">Sync this accepted plan to create its GitHub repo and track issues.</p>
            )}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {repoURL && (
            <>
              <Button render={<a href={`${repoURL}/issues`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="outline" size="xs">
                <ListChecks aria-hidden /> Issues
              </Button>
              <Button render={<a href={`${repoURL}/pulls`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="outline" size="xs">
                <GitPullRequest aria-hidden /> PRs
              </Button>
            </>
          )}
          {canManage && (
            <Button type="button" variant="outline" size="xs" disabled={disabled} onClick={syncNow}>
              <ArrowsClockwise aria-hidden />
              {issues.length > 0 ? "Re-sync plan" : "Sync plan to GitHub"}
            </Button>
          )}
          {canManage && repoSlug && (
            <Button type="button" variant="secondary" size="xs" disabled={disabled} onClick={() => setCreating((v) => !v)}>
              {creating ? <X aria-hidden /> : <Plus aria-hidden />}
              {creating ? "Cancel" : "New issue"}
            </Button>
          )}
        </div>
      </div>

      {creating && (
        <form onSubmit={(e) => void submitIssue(e)} className="bg-muted/30 grid gap-3 rounded-lg border p-3.5">
          <div className="grid gap-1">
            <Label htmlFor={`gh-issue-title-${id}`}>Issue title</Label>
            <Input
              id={`gh-issue-title-${id}`}
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="Add passwordless sign-in follow-up"
              disabled={disabled}
              required
            />
          </div>
          <div className="grid gap-1">
            <Label htmlFor={`gh-issue-body-${id}`}>Details (optional)</Label>
            <Textarea
              id={`gh-issue-body-${id}`}
              rows={2}
              value={body}
              onChange={(e) => setBody(e.target.value)}
              placeholder="Acceptance criteria or notes…"
              disabled={disabled}
            />
          </div>
          <div className="flex justify-end">
            <Button type="submit" size="sm" disabled={disabled || !title.trim()}>
              <Plus aria-hidden /> Create GitHub issue
            </Button>
          </div>
        </form>
      )}

      {issues.length > 0 ? (
        <ul className="divide-y rounded-lg border">
          {issues.map((iss) => (
            <li key={`${iss.number}-${iss.title}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs">
              <div className="flex min-w-0 items-center gap-2">
                {iss.kind && (
                  <Badge variant="outline" className="shrink-0 text-[0.625rem]">
                    {kindLabel[iss.kind] || iss.kind}
                  </Badge>
                )}
                <span className="text-muted-foreground shrink-0 font-mono">#{iss.number}</span>
                {iss.url ? (
                  <a
                    href={iss.url}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="truncate font-medium hover:underline"
                  >
                    {iss.title}
                  </a>
                ) : (
                  <span className="truncate font-medium">{iss.title}</span>
                )}
              </div>
              <Badge variant="secondary" className="shrink-0 capitalize text-[0.625rem]">
                {iss.state || "open"}
              </Badge>
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-muted-foreground text-xs">
          No synced issues recorded yet. Accepting the plan automatically creates the tracked plan and feature issues on GitHub when a GitHub token is configured.
        </p>
      )}
    </Card>
  )
}
