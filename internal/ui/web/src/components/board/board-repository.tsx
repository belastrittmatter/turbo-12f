import { ArrowSquareOut, GitPullRequest, GithubLogo, ListChecks } from "@phosphor-icons/react"

import { Button } from "@/components/optics/button"
import { safeGitHubURL } from "@/lib/board"

/** The project's GitHub repository on its board: the link, and a way to its issues and pull requests. The tickets themselves are the board's cards, which already sync with the repository's issues. */
export function BoardRepository({ repository, url }: { repository: string; url?: string }) {
  if (!repository) return null
  const href = safeGitHubURL(url)?.replace(/\/+$/, "")
  return (
    <div className="mb-3 flex flex-wrap items-center justify-between gap-x-4 gap-y-2" role="group" aria-label="GitHub repository">
      <p className="flex min-w-0 items-center gap-1.5 text-sm">
        <GithubLogo className="size-4 shrink-0" weight="fill" aria-hidden />
        {href ? (
          <a href={href} target="_blank" rel="noopener noreferrer" className="text-muted-foreground hover:text-foreground inline-flex min-w-0 items-center gap-1 font-mono text-[0.8125rem] underline-offset-2 hover:underline">
            <span className="truncate">{repository}</span>
            <ArrowSquareOut className="size-3 shrink-0" aria-hidden />
          </a>
        ) : (
          <span className="truncate font-mono text-[0.8125rem]">{repository}</span>
        )}
      </p>
      {href && (
        <div className="flex flex-wrap items-center gap-2">
          <Button render={<a href={`${href}/issues`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="ghost" size="xs">
            <ListChecks aria-hidden /> Issues on GitHub
          </Button>
          <Button render={<a href={`${href}/pulls`} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="ghost" size="xs">
            <GitPullRequest aria-hidden /> Pull requests
          </Button>
        </div>
      )}
    </div>
  )
}
