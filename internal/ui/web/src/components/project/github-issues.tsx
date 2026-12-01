import { ArrowClockwise, GithubLogo, GitPullRequest, ListChecks } from "@phosphor-icons/react"
import { useCallback, useEffect, useState } from "react"

import { api } from "@/api/client"
import type { GitHubIssuesResponse, GitHubIssueSummary } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Tip } from "@/components/optics/tooltip"
import { EmptyLine } from "@/components/project/standing"
import { Tile } from "@/components/ui-kit"
import { readCache, writeCache } from "@/lib/cache"
import { formatNumber } from "@/lib/format"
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

  const emptyReason = cached && !cached.authenticated ? cached.error || "Sign in to GitHub in Connections to see open issues." : "Press Refresh to load them from GitHub."

  return (
    <Tile
      id="github-issues"
      title="GitHub issues"
      meta={openIssues.length > 0 ? formatNumber(openIssues.length) : undefined}
      action={
        <>
          {repoUrl && (
            <>
              <Tip label="Issues on GitHub">
                <Button render={<a href={`${repoUrl}/issues`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="ghost" size="icon-sm" aria-label="Issues on GitHub">
                  <ListChecks aria-hidden />
                </Button>
              </Tip>
              <Tip label="Pull requests">
                <Button render={<a href={`${repoUrl}/pulls`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="ghost" size="icon-sm" aria-label="Pull requests">
                  <GitPullRequest aria-hidden />
                </Button>
              </Tip>
            </>
          )}
          <Tip label="Refresh">
            <Button type="button" variant="ghost" size="icon-sm" aria-label="Refresh issues" disabled={loading} aria-busy={loading} onClick={() => void refreshIssues()}>
              <ArrowClockwise className={cn(loading && "animate-spin motion-reduce:animate-none")} aria-hidden />
            </Button>
          </Tip>
        </>
      }
    >
      {openIssues.length === 0 ? (
        <EmptyLine icon={GithubLogo} tip={emptyReason}>
          No open issues loaded
        </EmptyLine>
      ) : (
        <ul className="divide-y">
          {openIssues.slice(0, 8).map((iss) => (
            <li key={iss.ref} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-sm first:pt-0 last:pb-0">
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
                <Button type="button" variant="outline" size="xs" onClick={() => onWorkOnIssue(iss)}>
                  Start conversation
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </Tile>
  )
}
