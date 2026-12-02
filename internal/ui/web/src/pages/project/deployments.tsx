import { ArrowSquareOut, GitBranch, GitCommit, GithubLogo, Globe, Rocket } from "@phosphor-icons/react"
import { type ReactNode, useState } from "react"
import { Link } from "react-router"

import type { DeploymentsPage, ProjectPage, ProjectPromotion, TrySite } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Tip } from "@/components/optics/tooltip"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ReleaseGate } from "@/components/project/release-gate"
import { DotWord, EmptyLine } from "@/components/project/standing"
import { siteHost, TrySiteLine } from "@/components/project/try-online"
import { ScrollRegion } from "@/components/scroll-region"
import type { Tone } from "@/components/status"
import { Chips, Tile } from "@/components/ui-kit"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatAgo, formatTime } from "@/lib/format"
import { useLanding } from "@/lib/landing"
import { plainTitle } from "@/lib/text"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { projectApi, ProjectPageFrame, shortId, useProjectName } from "@/pages/project/shared"

const outcomes: Record<string, { tone: Tone; label: string }> = {
  promoted: { tone: "success", label: "Promoted" },
  failed: { tone: "danger", label: "Failed" },
  "rolled-back": { tone: "danger", label: "Rolled back" },
  refused: { tone: "warn", label: "Refused" },
}

const outcomeOf = (outcome: string) => outcomes[outcome] ?? { tone: "neutral" as const, label: outcome }

/** Release attempts newer than the last one that went live and did not end well: the failures worth a look first. */
function unresolved(promotions: ProjectPromotion[]): ProjectPromotion[] {
  const firstGood = promotions.findIndex((p) => p.outcome === "promoted")
  return (firstGood < 0 ? promotions : promotions.slice(0, firstGood)).filter((p) => p.outcome !== "promoted")
}

function detailOf(p: ProjectPromotion): string {
  return p.detail || (p.previous ? `Rolled back from ${shortId(p.previous)}` : "")
}

const isDryRun = (deployer: string) => deployer.toLowerCase().startsWith("dry-run")

/** The commit's page on GitHub, when the project's repository is there. */
function commitUrl(repo: string | undefined, sha: string): string | undefined {
  return repo?.startsWith("https://github.com/") && sha ? `${repo.replace(/\/$/, "")}/commit/${sha}` : undefined
}

/**
 * A site drawn small: the page itself in a frame four times the box and scaled down, so it lays out at desktop width.
 * It is a picture, not a second app: inert, out of the tab order, its scripts sandboxed away from this page.
 */
function SitePreview({ url, label, className }: { url?: string; label: string; className?: string }) {
  return (
    <div className={cn("bg-muted relative aspect-[16/10] overflow-hidden rounded-lg border", className)}>
      {url ? (
        <>
          <iframe
            src={url}
            title={label}
            loading="lazy"
            tabIndex={-1}
            inert
            sandbox="allow-scripts allow-same-origin"
            referrerPolicy="no-referrer"
            className="pointer-events-none absolute top-0 left-0 h-[400%] w-[400%] origin-top-left scale-25 border-0 bg-white"
          />
          <a href={url} target="_blank" rel="noopener noreferrer" aria-label={`Open ${siteHost(url)}`} className="focus-visible:ring-ring/50 absolute inset-0 rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-inset" />
        </>
      ) : (
        <div className="text-muted-foreground grid size-full place-content-center justify-items-center gap-2 text-xs">
          <Globe className="size-6" aria-hidden />
          Nothing live yet
        </div>
      )}
    </div>
  )
}

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid min-w-0 content-start gap-1">
      <dt className="text-muted-foreground text-xs">{label}</dt>
      <dd className="min-w-0 text-sm">{children}</dd>
    </div>
  )
}

function SiteLink({ url }: { url: string }) {
  return (
    <a href={url} target="_blank" rel="noopener noreferrer" className="focus-visible:ring-ring/50 inline-flex max-w-full items-center gap-1 rounded font-medium underline-offset-4 outline-none hover:underline focus-visible:ring-2">
      <span className="truncate">{siteHost(url)}</span>
      <ArrowSquareOut className="size-3 shrink-0" aria-hidden />
    </a>
  )
}

function Source({ sha, branch, repo }: { sha: string; branch?: string; repo?: string }) {
  const href = commitUrl(repo, sha)
  return (
    <span className="text-muted-foreground inline-flex min-w-0 items-center gap-3 font-mono text-xs">
      <span className="inline-flex items-center gap-1">
        <GitCommit className="size-3.5 shrink-0" aria-hidden />
        {href ? (
          <a href={href} target="_blank" rel="noopener noreferrer" className="hover:text-foreground underline-offset-4 hover:underline">
            {shortId(sha)}
          </a>
        ) : (
          shortId(sha)
        )}
      </span>
      {branch && (
        <span className="inline-flex min-w-0 items-center gap-1">
          <GitBranch className="size-3.5 shrink-0" aria-hidden />
          <span className="truncate">{branch}</span>
        </span>
      )}
    </span>
  )
}

/**
 * What is live, the Vercel way: the site drawn small beside its address, status, version and source. With no account
 * connected every merge is a dry run: one word with its reason on hover and the way to connect one. A failed attempt
 * since the last good one is the page's ask, so it carries the kerb.
 */
function Production({ d, repo }: { d: DeploymentsPage; repo?: ProjectPage["repository"] }) {
  const live = d.live
  const url = live?.url
  const failed = unresolved(d.promotions)
  const last = failed[0]
  const why = `${d.target.replace(/^./, (c) => c.toUpperCase())}.`
  const ghUrl = repo?.url?.startsWith("https://github.com/") ? repo.url : undefined
  return (
    <Tile
      id="live-now"
      title="Production"
      className="relative overflow-hidden"
      action={
        <>
          {ghUrl && (
            <Tip label="Open the repository">
              <Button render={<a href={ghUrl} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="outline" size="icon-sm" aria-label="Open the repository">
                <GithubLogo aria-hidden />
              </Button>
            </Tip>
          )}
          {!d.connected && (
            <Button render={<Link to="/connections" />} nativeButton={false} variant="outline" size="sm">
              Connect account
            </Button>
          )}
          {url && (
            <Button render={<a href={url} target="_blank" rel="noopener noreferrer" />} nativeButton={false} size="sm">
              Visit
            </Button>
          )}
        </>
      }
    >
      {last && outcomeOf(last.outcome).tone === "danger" && <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />}
      <div className="grid gap-5 @3xl/main:grid-cols-[minmax(0,22rem)_minmax(0,1fr)]">
        <SitePreview url={url} label="The live site" className={url ? undefined : "@max-3xl/main:hidden"} />
        <dl className="grid content-start gap-x-6 gap-y-4 @xl/main:grid-cols-2">
          <Field label="Domain">
            {url ? (
              <SiteLink url={url} />
            ) : d.connected ? (
              <span className="text-muted-foreground">None yet</span>
            ) : (
              <Link to="/connections" className="text-muted-foreground hover:text-foreground underline underline-offset-4">
                Connect your own account to deploy
              </Link>
            )}
          </Field>
          <Field label="Status">
            {live && url ? (
              <span className="flex flex-wrap items-center gap-x-2">
                <DotWord tone="success" tip={`Promoted by ${live.deployer}`}>
                  Live
                </DotWord>
                <span className="text-muted-foreground text-xs tabular-nums">{formatAgo(live.at)}</span>
              </span>
            ) : (
              <DotWord tone="neutral" tip={why}>
                {d.connected ? "Not deployed yet" : "Dry run only"}
              </DotWord>
            )}
          </Field>
          {live && (
            <Field label="Version">
              <span className="font-mono text-xs">{shortId(live.tree)}</span>
            </Field>
          )}
          {live && (
            <Field label="Source">
              <Source sha={live.commit} branch={repo?.defaultBranch} repo={ghUrl} />
            </Field>
          )}
          {last && (
            <div className="grid min-w-0 gap-1 @xl/main:col-span-2">
              <dt className="text-muted-foreground text-xs">Last attempt{failed.length > 1 ? ` · ${failed.length} since the last good one` : ""}</dt>
              <dd className="grid gap-0.5 text-sm">
                <span className="flex flex-wrap items-center gap-x-2">
                  <DotWord tone={outcomeOf(last.outcome).tone}>{outcomeOf(last.outcome).label}</DotWord>
                  <span className="text-muted-foreground text-xs tabular-nums">{formatAgo(last.at)}</span>
                </span>
                {detailOf(last) && <span className="text-muted-foreground line-clamp-2 text-xs text-pretty">{detailOf(last)}</span>}
              </dd>
            </div>
          )}
        </dl>
      </div>
    </Tile>
  )
}

function TestSite({ d }: { d: DeploymentsPage }) {
  const pv = d.preview
  const site = d.trySite
  const online = site?.state === "live" && site.url ? site.url : undefined
  return (
    <Tile
      id="test-site"
      title="Test site"
      action={
        pv.running && (
          <Tip label="Open the local test site">
            <Button render={<a href={pv.url} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="ghost" size="icon-sm" aria-label="Open the local test site">
              <ArrowSquareOut aria-hidden />
            </Button>
          </Tip>
        )
      }
    >
      <div className="grid gap-4 @xl/main:grid-cols-[minmax(0,12rem)_minmax(0,1fr)] @3xl/main:grid-cols-1 @5xl/main:grid-cols-[minmax(0,12rem)_minmax(0,1fr)]">
        {online && <SitePreview url={online} label="The test site online" />}
        <div className="grid content-start gap-2">
          {site && site.state !== "none" && <TrySiteLine site={site} />}
          {pv.running ? (
            <DotWord tone="success">Running</DotWord>
          ) : pv.other ? (
            <DotWord tone="neutral" tip={`Showing ${pv.other}. Only one project is shown at a time.`}>
              Busy
            </DotWord>
          ) : pv.failed ? (
            <DotWord tone="danger" tip={pv.failed}>
              Did not start
            </DotWord>
          ) : (
            !online && (
              <DotWord tone="neutral" tip="Start it from a built conversation.">
                Not running
              </DotWord>
            )
          )}
        </div>
      </div>
    </Tile>
  )
}

type Env = "production" | "dry-run" | "test-site" | "build"

const envLabel: Record<Env, string> = { production: "Production", "dry-run": "Dry run", "test-site": "Test site", build: "Build" }

type Row = {
  key: string
  title: string
  to?: string
  env: Env
  tone: Tone
  word: string
  tip?: string
  detail?: string
  tree?: string
  commit?: string
  url?: string
  at: number
}

type Filter = "all" | "production" | "test-site" | "build" | "problems"

function trySiteRow(site: TrySite | undefined): Row | null {
  if (!site || site.state === "none") return null
  const at = site.at ? Date.parse(site.at) / 1000 : 0
  const look: Record<Exclude<TrySite["state"], "none">, { tone: Tone; word: string }> = {
    building: { tone: "warn", word: "Publishing" },
    live: { tone: "success", word: "Live" },
    expired: { tone: "neutral", word: "Expired" },
    refused: { tone: "warn", word: "Refused" },
    failed: { tone: "warn", word: "Failed" },
  }
  const { tone, word } = site.busy ? look.building : look[site.state]
  const live = site.state === "live" && !site.busy
  return { key: "try-site", title: site.url ? siteHost(site.url) : "Test site online", env: "test-site", tone, word, detail: site.reason, url: live ? site.url : undefined, at }
}

/**
 * Every release attempt, every kept build and the test site online, newest first: the Vercel deployments list. A row is
 * named after the conversation that built it; a build that never went out is "Ready", as Vercel calls one.
 */
function deploymentRows(d: DeploymentsPage, titleOf: (id: string) => string, landing: (id: string) => string): Row[] {
  const requestOf = new Map(d.builds.filter((b) => b.request).map((b) => [b.tree, b.request!]))
  const releaseNear = (at: number) => d.releases.find((r) => Math.abs(r.at - at) <= 300)
  const promoted = new Set(d.promotions.map((p) => p.tree))
  const rows: Row[] = d.promotions.map((p) => {
    const request = requestOf.get(p.tree) ?? releaseNear(p.at)?.request
    const look = outcomeOf(p.outcome)
    const real = p === d.live || (p.tree === d.live?.tree && p.at === d.live?.at)
    return {
      key: `p-${p.tree}-${p.at}-${p.outcome}`,
      title: request ? titleOf(request) : `Version ${shortId(p.tree)}`,
      to: request ? landing(request) : undefined,
      env: isDryRun(p.deployer) ? "dry-run" : "production",
      tone: look.tone,
      word: real && p.url ? "Live" : look.label,
      tip: [p.deployer && `By ${p.deployer}`, p.class].filter(Boolean).join(" · ") || undefined,
      detail: detailOf(p) || undefined,
      tree: p.tree,
      commit: p.commit,
      url: p.url,
      at: p.at,
    }
  })
  for (const b of d.builds) {
    if (promoted.has(b.tree)) continue
    rows.push({
      key: `b-${b.tree}`,
      title: b.request ? titleOf(b.request) : `Version ${shortId(b.tree)}`,
      to: b.request ? landing(b.request) : undefined,
      env: "build",
      tone: "success",
      word: "Ready",
      tip: "A passing deploy dry run kept this build.",
      tree: b.tree,
      commit: b.commit,
      at: b.at,
    })
  }
  const site = trySiteRow(d.trySite)
  if (site) rows.push(site)
  return rows.sort((a, b) => b.at - a.at)
}

const matches = (f: Filter, r: Row) =>
  f === "all" || (f === "production" ? r.env === "production" || r.env === "dry-run" : f === "problems" ? r.tone === "danger" || r.tone === "warn" : r.env === f)

/* Below @2xl the table stacks: each row a block, its cells "Label value" pairs, the labels from data-label. */
const stackRow = "@max-2xl/main:grid @max-2xl/main:grid-cols-[minmax(0,1fr)_auto] @max-2xl/main:gap-x-3 @max-2xl/main:gap-y-1.5 @max-2xl/main:px-4 @max-2xl/main:py-3"
const stackCell = "@max-2xl/main:block @max-2xl/main:p-0"

function Deployments({ d, titleOf, repo, detailed }: { d: DeploymentsPage; titleOf: (id: string) => string; repo?: ProjectPage["repository"]; detailed: boolean }) {
  const landing = useLanding()
  const [filter, setFilter] = useState<Filter>("all")
  const rows = deploymentRows(d, titleOf, landing)
  const shown = rows.filter((r) => matches(filter, r))
  const options = (
    [
      { value: "all", label: "All" },
      { value: "production", label: "Production" },
      { value: "test-site", label: "Test site" },
      { value: "build", label: "Builds" },
      { value: "problems", label: "Problems" },
    ] as const
  )
    .map((o) => ({ ...o, count: rows.filter((r) => matches(o.value, r)).length }))
    .filter((o) => o.value === "all" || o.count > 0)
  const ghUrl = repo?.url?.startsWith("https://github.com/") ? repo.url : undefined

  return (
    <section aria-labelledby="deployments-title" className="grid gap-3">
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
        <h2 id="deployments-title" className="text-base font-semibold">
          Deployments
        </h2>
        {rows.length > 0 && <Chips label="Show" value={filter} onChange={setFilter} options={options} />}
      </div>
      {rows.length === 0 ? (
        <div className="bg-card rounded-xl border p-4">
          <EmptyLine icon={Rocket}>Nothing deployed or built yet</EmptyLine>
        </div>
      ) : (
        <ScrollRegion label="Deployment list" className="bg-card rounded-xl border">
          <table className="w-full text-sm @max-2xl/main:block">
            <thead className="@max-2xl/main:hidden">
              <tr className="text-muted-foreground border-b text-left text-xs">
                <th scope="col" className="px-4 py-2.5 font-medium">
                  Deployment
                </th>
                <th scope="col" className="px-3 py-2.5 font-medium">
                  Status
                </th>
                <th scope="col" className="px-3 py-2.5 font-medium">
                  Environment
                </th>
                <th scope="col" className="px-3 py-2.5 font-medium">
                  Source
                </th>
                <th scope="col" className="px-4 py-2.5 text-right font-medium">
                  When
                </th>
              </tr>
            </thead>
            <tbody className="divide-y @max-2xl/main:block">
              {shown.map((r) => (
                <tr key={r.key} className={cn("hover:bg-muted/40 relative align-middle transition-colors", stackRow)}>
                  <th scope="row" className={cn("w-2/5 max-w-0 px-4 py-3 text-left font-normal @max-2xl/main:w-auto @max-2xl/main:max-w-none", stackCell)}>
                    {r.to ? (
                      <Link to={r.to} className="focus-visible:ring-ring/50 block truncate rounded font-medium outline-none hover:underline focus-visible:ring-2">
                        {r.title}
                      </Link>
                    ) : r.url ? (
                      <a href={r.url} target="_blank" rel="noopener noreferrer" className="focus-visible:ring-ring/50 inline-flex max-w-full items-center gap-1 rounded font-medium outline-none hover:underline focus-visible:ring-2">
                        <span className="truncate">{r.title}</span>
                        <ArrowSquareOut className="size-3 shrink-0" aria-hidden />
                      </a>
                    ) : (
                      <span className="block truncate font-medium">{r.title}</span>
                    )}
                    {(r.detail || (detailed && r.tree)) && (
                      <span className="text-muted-foreground block truncate text-xs">
                        {detailed && r.tree && <span className="mr-2 font-mono">{shortId(r.tree)}</span>}
                        {r.detail}
                      </span>
                    )}
                  </th>
                  <td className={cn("px-3 py-3 whitespace-nowrap", stackCell, "@max-2xl/main:row-start-2")}>
                    <DotWord tone={r.tone} tip={r.tip} pulse={r.word === "Publishing"}>
                      {r.word}
                    </DotWord>
                  </td>
                  <td className={cn("px-3 py-3", stackCell, "@max-2xl/main:col-start-2 @max-2xl/main:row-start-1 @max-2xl/main:justify-self-end")}>
                    <Badge variant={r.env === "production" ? "default" : "outline"}>{envLabel[r.env]}</Badge>
                  </td>
                  <td className={cn("px-3 py-3", stackCell, "@max-2xl/main:row-start-3")}>
                    {r.commit ? (
                      <Source sha={r.commit} branch={r.env === "production" || r.env === "dry-run" ? repo?.defaultBranch : undefined} repo={ghUrl} />
                    ) : r.url && r.to ? (
                      <SiteLink url={r.url} />
                    ) : (
                      <span className="text-muted-foreground @max-2xl/main:hidden">–</span>
                    )}
                  </td>
                  <td className={cn("text-muted-foreground px-4 py-3 text-right text-xs whitespace-nowrap tabular-nums", stackCell, "@max-2xl/main:col-start-2 @max-2xl/main:row-start-2")}>
                    <Tip label={r.at > 0 ? formatTime(r.at) : ""}>
                      <span>{r.at > 0 ? formatAgo(r.at) : "–"}</span>
                    </Tip>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollRegion>
      )}
    </section>
  )
}

export function ProjectDeploymentsPage() {
  useTopBarViewSwitch()
  const project = useProjectName()
  const detailed = useDetailed()
  const page = usePage<DeploymentsPage>(projectApi(project, "deployments"))
  const rollup = usePage<ProjectPage>(projectApi(project))

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const titleOf = (id: string) => plainTitle(d.releases.find((r) => r.request === id)?.title ?? rollup.data?.requests.find((r) => r.id === id)?.title ?? id)
          const repo = rollup.data?.repository
          return (
            <ProjectPageFrame project={project} title="Deployments">
              <div className="space-y-6">
                <Production d={d} repo={repo} />
                <div className="grid gap-4 @3xl/main:grid-cols-2">
                  {rollup.data && (
                    <ReleaseGate
                      project={project}
                      d={rollup.data}
                      onRefetch={() => {
                        rollup.refetch()
                        page.refetch()
                      }}
                    />
                  )}
                  <TestSite d={d} />
                </div>
                <Deployments d={d} titleOf={titleOf} repo={repo} detailed={detailed} />
              </div>
            </ProjectPageFrame>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
