import { ArrowSquareOut, GithubLogo } from "@phosphor-icons/react"
import { TitleTip } from "@/components/title-tip"
import { useEffect, useRef, type ReactNode } from "react"
import { Link } from "react-router"

import { Badge } from "@/components/optics/badge"
import { Skeleton } from "@/components/optics/skeleton"
import { StatusDot, nowTone, toneClasses } from "@/components/status"
import { TopBarActions } from "@/components/app-shell"
import { ViewSwitch, useDetailed } from "@/components/view-switch"
import { resolveSources, safeGitHubIssueURL } from "@/lib/github-issue"
import { safeGitHubRepoURL } from "@/lib/github-repo"
import { requestPath, requestTabs, type TabSlug } from "@/lib/request-tabs"
import { useApp, type RequestHead } from "@/lib/store"
import type { Page } from "@/lib/use-page"
import { cn } from "@/lib/utils"

export function RequestFrame({
  id,
  tab,
  page,
  tester = false,
  fill = false,
  children,
}: {
  id: string
  tab: TabSlug
  page: Page<RequestHead>
  tester?: boolean
  fill?: boolean
  children: ReactNode
}) {
  const detailed = useDetailed()
  const cached = useApp((s) => s.heads[id])
  const known = useApp((s) => s.home?.requests.find((r) => r.id === id))
  const setHead = useApp((s) => s.setHead)
  const activeRef = useRef<HTMLAnchorElement>(null)

  useEffect(() => {
    activeRef.current?.scrollIntoView({ block: "nearest", inline: "center" })
  }, [tab, id])

  const base = page.data
  const fresh = base?.title ? base : null
  useEffect(() => {
    if (fresh) {
      setHead(id, {
        title: fresh.title,
        fullTitle: fresh.fullTitle,
        now: fresh.now,
        state: fresh.state,
        product: fresh.product,
        repository: fresh.repository,
        source: fresh.source,
        sources: fresh.sources,
        maxIssues: fresh.maxIssues,
      })
    }
  }, [id, fresh, setHead])

  const tabs = requestTabs
  const head = fresh ?? cached ?? known
  const title = head?.title || (tester ? "Bug bash" : page.loading ? "" : id)
  const fullTitle = head?.fullTitle || title
  const now = head?.now || ""
  const product = head?.product || ""
  const repository = head?.repository
  const repoHref = safeGitHubRepoURL(repository)
  const sources = resolveSources(head?.sources, head?.source)

  return (
    <div className={cn("flex flex-col", fill ? "h-full min-h-[34rem]" : "min-h-full")}>
      <TopBarActions>{!tester && <ViewSwitch />}</TopBarActions>
      <header className="px-4 pt-5 md:px-6 xl:px-8">
        {title ? (
          <h1 className={cn("font-serif leading-[1.1] tracking-tight text-balance", title.length > 70 ? "text-2xl md:text-3xl" : "text-3xl md:text-4xl")}>
            <TitleTip shown={title} full={fullTitle}>
              {title}
            </TitleTip>
          </h1>
        ) : (
          <Skeleton className="h-9 w-2/3 md:h-10" aria-label="Loading the title" />
        )}
        <div className="text-muted-foreground mt-2 flex flex-wrap items-center gap-x-4 gap-y-1.5 text-sm">
          {now && (
            <span className={cn("inline-flex items-center gap-2", toneClasses[nowTone(now)].text === "" ? "" : "text-foreground")}>
              <StatusDot now={now} />
              {now}
            </span>
          )}
          {product && (
            <Badge variant="outline" className="font-mono">
              {product}
            </Badge>
          )}
          {repoHref ? (
            <a
              href={repoHref}
              target="_blank"
              rel="noopener noreferrer"
              className="hover:text-foreground focus-visible:ring-ring/50 inline-flex max-w-full items-center gap-1 rounded font-mono text-xs underline underline-offset-4 outline-none focus-visible:ring-2"
            >
              <GithubLogo className="size-3.5 shrink-0" aria-hidden />
              <span className="truncate">{repository?.slug || repoHref}</span>
              <ArrowSquareOut className="size-3 shrink-0" aria-hidden />
            </a>
          ) : (
            repository?.slug && (
              <Badge variant="outline" className="gap-1 font-mono">
                <GithubLogo className="size-3" aria-hidden />
                {repository.slug}
              </Badge>
            )
          )}
          {sources.map((src) => {
            const href = safeGitHubIssueURL(src)
            if (!href) return null
            return (
              <a
                key={src.ref}
                href={href}
                target="_blank"
                rel="noopener noreferrer"
                title={src.title || href}
                className="hover:text-foreground focus-visible:ring-ring/50 inline-flex max-w-full items-center gap-1.5 rounded font-mono text-xs underline underline-offset-4 outline-none focus-visible:ring-2"
              >
                <GithubLogo className="size-3.5 shrink-0" aria-hidden />
                <span className="truncate">{src.ref || href}</span>
                {src.state === "closed" && <span>(closed)</span>}
                <ArrowSquareOut className="size-3 shrink-0" aria-hidden />
              </a>
            )
          })}
          <span className="font-mono text-xs">{id}</span>
        </div>
      </header>
      {!tester && (
        <div className="bg-background/90 supports-[backdrop-filter]:bg-background/75 sticky top-0 z-20 mt-4 border-b px-2 backdrop-blur md:px-4 xl:px-6">
          <nav aria-label="Conversation sections" className="-mb-px flex min-w-0 gap-0.5 overflow-x-auto [scrollbar-width:none]">
            {tabs.map((t) => {
              const active = t.slug === tab
              return (
                <Link
                  key={t.slug}
                  ref={active ? activeRef : undefined}
                  to={requestPath(id, t.slug, detailed)}
                  aria-current={active ? "page" : undefined}
                  className={cn(
                    "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 flex shrink-0 items-center gap-1.5 border-b-2 border-transparent px-3 py-3 text-sm font-medium whitespace-nowrap outline-none transition-colors focus-visible:ring-2",
                    active && "border-foreground text-foreground",
                  )}
                >
                  <t.icon className="size-4" weight={active ? "fill" : "regular"} aria-hidden />
                  {t.label}
                </Link>
              )
            })}
          </nav>
        </div>
      )}
      <div className={cn("flex-1 px-4 md:px-6 xl:px-8", fill ? "flex min-h-0 flex-col pt-3" : "py-5")}>{children}</div>
    </div>
  )
}
