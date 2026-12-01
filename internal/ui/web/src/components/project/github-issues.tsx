import { ArrowClockwise, GithubLogo, GitPullRequest, ListChecks } from "@phosphor-icons/react"
import { useCallback, useEffect, useState } from "react"

import { api } from "@/api/client"
import type { GitHubIssuesResponse, GitHubIssueSummary } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { readCache, writeCache } from "@/lib/cache"
import { cn } from "@/lib/utils"

/** Open issues of the project's repository, each with the way to start a conversation for it. */
export function GitHubIssues({
  repoSlug,
  repoUrl,
  canStart,
  onWorkOnIssue,
}: {
  repoSlug: string
  repoUrl?: string
  canStart: boolean
  onWorkOnIssue: (issue: GitHubIssueSummary) => void
}) {
  const cacheKey = `/api/github/issues?${new URLSearchParams({ repo: repoSlug, state: "open" }).toString()}`
  const [cached, setCached] = useState<GitHubIssuesResponse | null>(() => readCache<GitHubIssuesResponse>(cacheKey))
  const [loading, setLoading] = useState(false)

  const refreshIssues = useCallback(async () => {
    setLoading(true)
    try {
      const res = await api.get<GitHubIssuesResponse>(cacheKey)
      if (res && typeof res.authenticated === "boolean") {
        writeCache(cacheKey, res)
        setCached(res)
      }
    } catch {
      return
    } finally {
      setLoading(false)
    }
  }, [cacheKey])

  useEffect(() => {
    const ctl = new AbortController()
    api
      .get<GitHubIssuesResponse>(cacheKey, ctl.signal)
      .then((res) => {
        if (ctl.signal.aborted) return
        if (res && typeof res.authenticated === "boolean") {
          writeCache(cacheKey, res)
          setCached(res)
        }
      })
      .catch(() => undefined)
    return () => ctl.abort()
  }, [cacheKey])

  const openIssues = cached?.authenticated ? (cached.issues ?? []) : []

  return (
    <section aria-labelledby="github-issues" className="space-y-3">
      <div className="flex flex-wrap items-end justify-between gap-2">
        <h2 id="github-issues" className="flex items-center gap-2 text-lg font-semibold">
          <GithubLogo className="size-5" aria-hidden /> Open GitHub issues
        </h2>
        <div className="flex flex-wrap items-center gap-2">
          {repoUrl && (
            <>
              <Button render={<a href={`${repoUrl}/issues`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="outline" size="xs">
                <ListChecks aria-hidden /> Issues on GitHub
              </Button>
              <Button render={<a href={`${repoUrl}/pulls`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="outline" size="xs">
                <GitPullRequest aria-hidden /> Pull requests
              </Button>
            </>
          )}
          <Button type="button" variant="outline" size="xs" disabled={loading} aria-busy={loading} onClick={() => void refreshIssues()}>
            <ArrowClockwise className={cn(loading && "animate-spin motion-reduce:animate-none")} aria-hidden /> Refresh
          </Button>
        </div>
      </div>
      {openIssues.length === 0 ? (
        <p className="text-muted-foreground text-sm text-pretty">
          {cached && !cached.authenticated
            ? cached.error || "Sign in to GitHub in Connections to browse live open issues."
            : "No open issues are saved yet. Press Refresh to load them from GitHub."}
        </p>
      ) : (
        <ul className="divide-y">
          {openIssues.slice(0, 8).map((iss) => (
            <li key={iss.ref} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-sm">
              <div className="flex min-w-0 items-center gap-2">
                <span className="text-muted-foreground shrink-0 font-mono text-xs">#{iss.number}</span>
                <a href={iss.url} target="_blank" rel="noopener noreferrer" className="truncate font-medium hover:underline">
                  {iss.title}
                </a>
                {iss.labels?.slice(0, 2).map((lb) => (
                  <Badge key={lb} variant="outline" className="text-[0.625rem]">
                    {lb}
                  </Badge>
                ))}
              </div>
              {canStart && (
                <Button type="button" variant="secondary" size="xs" onClick={() => onWorkOnIssue(iss)}>
                  Start a conversation for this issue
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
