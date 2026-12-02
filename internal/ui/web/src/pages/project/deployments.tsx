import { ArrowSquareOut, Clock, Package, Rocket } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { DeploymentsPage, ProjectPage, ProjectPromotion } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Tip } from "@/components/optics/tooltip"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ReleaseGate } from "@/components/project/release-gate"
import { DotWord, EmptyLine } from "@/components/project/standing"
import { siteHost, TrySiteLine } from "@/components/project/try-online"
import { ScrollRegion } from "@/components/scroll-region"
import type { Tone } from "@/components/status"
import { Tile } from "@/components/ui-kit"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatAgo, formatTime } from "@/lib/format"
import { useLanding } from "@/lib/landing"
import { plainTitle } from "@/lib/text"
import { usePage } from "@/lib/use-page"
import { projectApi, projectPath, ProjectPageFrame, shortId, useProjectName } from "@/pages/project/shared"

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

function FailedAttempt({ project, attempts, showChecks }: { project: string; attempts: ProjectPromotion[]; showChecks: boolean }) {
  const [latest] = attempts
  if (!latest) return null
  const look = outcomeOf(latest.outcome)
  const detail = detailOf(latest)
  return (
    <Tile
      id="release-failed"
      title="Last attempt"
      meta={attempts.length > 1 ? `${attempts.length} attempts` : undefined}
      to={showChecks ? projectPath(project, "ci") : undefined}
      className="relative overflow-hidden"
    >
      <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />
      <div className="flex items-center justify-between gap-3">
        <DotWord tone={look.tone}>{look.label}</DotWord>
        <span className="text-muted-foreground text-xs tabular-nums">{formatAgo(latest.at)}</span>
      </div>
      {detail && <p className="text-muted-foreground line-clamp-2 text-sm text-pretty">{detail}</p>}
    </Tile>
  )
}

function Releases({ d }: { d: DeploymentsPage }) {
  return (
    <Tile id="gone-live" title="Released" meta={d.releases.length > 0 ? d.releases.length : undefined} className="overflow-hidden">
      {d.releases.length === 0 ? (
        <EmptyLine icon={Rocket}>Nothing released yet</EmptyLine>
      ) : (
        <ul className="-mx-4 -mb-4 divide-y border-t">
          {d.releases.map((row) => (
            <li key={`${row.request}-${row.at}`} className="hover:bg-muted/40 relative flex items-center justify-between gap-4 px-4 py-3 transition-colors">
              <Link to={`/c/${row.request}/signoff`} className="focus-visible:ring-ring/50 line-clamp-1 min-w-0 rounded font-medium outline-none after:absolute after:inset-0 focus-visible:ring-2">
                {plainTitle(row.title)}
              </Link>
              <Tip label={row.by ? `Released by ${row.by}` : ""}>
                <span className="text-muted-foreground relative shrink-0 text-xs tabular-nums">{row.at > 0 ? formatAgo(row.at) : "–"}</span>
              </Tip>
            </li>
          ))}
        </ul>
      )}
    </Tile>
  )
}

/** What is live: the real address of the last deploy. With no account connected every merge is a dry run, and that is one word with its reason on hover and a link to connect one. */
function Production({ d }: { d: DeploymentsPage }) {
  const live = d.live
  const why = `${d.target.replace(/^./, (c) => c.toUpperCase())}.`
  return (
    <Tile id="live-now" title="Production" className="relative overflow-hidden">
      <span aria-hidden className="chequered pointer-events-none absolute inset-y-0 right-0 w-24 [mask-image:linear-gradient(to_left,black,transparent)]" />
      {live?.url ? (
        <div className="relative space-y-2">
          <div className="flex items-center justify-between gap-3">
            <DotWord tone="success" tip={`Promoted by ${live.deployer}`}>
              Live
            </DotWord>
            <span className="text-muted-foreground text-xs tabular-nums">{formatAgo(live.at)}</span>
          </div>
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-0.5 text-xs">
            <dt className="text-muted-foreground">Version</dt>
            <dd className="font-mono">{shortId(live.tree)}</dd>
            <dt className="text-muted-foreground">Commit</dt>
            <dd className="font-mono">{shortId(live.commit)}</dd>
            <dt className="text-muted-foreground">Address</dt>
            <dd className="min-w-0">
              <a href={live.url} target="_blank" rel="noopener noreferrer" className="inline-flex max-w-full items-center gap-1 underline underline-offset-4">
                <span className="truncate">{siteHost(live.url)}</span>
                <ArrowSquareOut className="size-3 shrink-0" aria-hidden />
              </a>
            </dd>
          </dl>
        </div>
      ) : (
        <div className="relative space-y-1.5">
          <DotWord tone="neutral" tip={why}>
            {d.connected ? "Not deployed yet" : "Dry run only"}
          </DotWord>
          {!d.connected && (
            <Link to="/connections" className="text-muted-foreground hover:text-foreground block text-xs underline underline-offset-4">
              Connect your own account to deploy
            </Link>
          )}
        </div>
      )}
    </Tile>
  )
}

function TestSite({ d }: { d: DeploymentsPage }) {
  const pv = d.preview
  return (
    <Tile
      id="test-site"
      title="Test site"
      action={
        pv.running && (
          <Tip label="Open the test site">
            <Button render={<a href={pv.url} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="ghost" size="icon-sm" aria-label="Open the test site">
              <ArrowSquareOut aria-hidden />
            </Button>
          </Tip>
        )
      }
    >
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
        <DotWord tone="neutral" tip="Start it from a built conversation.">
          Not running
        </DotWord>
      )}
      {d.trySite && d.trySite.state !== "none" && <TrySiteLine site={d.trySite} />}
    </Tile>
  )
}

function PromotionHistory({ d }: { d: DeploymentsPage }) {
  return (
    <Tile id="promotion-history" title="History" meta={d.promotions.length > 0 ? d.promotions.length : undefined}>
      {d.promotions.length === 0 ? (
        <EmptyLine icon={Clock}>No promotions yet</EmptyLine>
      ) : (
        <ScrollRegion label="Promotion history">
          <table className="w-full text-sm">
            <thead>
              <tr className="text-muted-foreground border-b text-left text-xs">
                <th scope="col" className="px-1 py-2 font-medium">Outcome</th>
                <th scope="col" className="px-3 py-2 font-medium">Version</th>
                <th scope="col" className="px-3 py-2 font-medium">Commit</th>
                <th scope="col" className="px-3 py-2 font-medium">Detail</th>
                <th scope="col" className="px-1 py-2 text-right font-medium">When</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {d.promotions.map((p) => {
                const look = outcomeOf(p.outcome)
                return (
                  <tr key={`${p.tree}-${p.at}-${p.outcome}`} className="align-top">
                    <td className="px-1 py-2.5">
                      <DotWord tone={look.tone} tip={[p.deployer && `By ${p.deployer}`, p.class].filter(Boolean).join(" · ") || undefined}>
                        {look.label}
                      </DotWord>
                    </td>
                    <td className="px-3 py-2.5 font-mono text-xs">{shortId(p.tree)}</td>
                    <td className="px-3 py-2.5 font-mono text-xs">{shortId(p.commit)}</td>
                    <td className="text-muted-foreground max-w-md px-3 py-2.5 text-xs">{detailOf(p)}</td>
                    <td className="text-muted-foreground px-1 py-2.5 text-right text-xs whitespace-nowrap tabular-nums">{formatTime(p.at)}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </ScrollRegion>
      )}
    </Tile>
  )
}

function KeptBuilds({ d, titleOf }: { d: DeploymentsPage; titleOf: (id: string) => string }) {
  const landing = useLanding()
  return (
    <Tile id="kept-builds" title="Builds" meta={d.builds.length > 0 ? d.builds.length : undefined}>
      {d.builds.length === 0 ? (
        <EmptyLine icon={Package} tip="A passing deploy dry run keeps one.">
          No builds kept yet
        </EmptyLine>
      ) : (
        <ul className="divide-y">
          {d.builds.map((b) => (
            <li key={b.tree} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1 py-2.5 text-sm first:pt-0 last:pb-0 sm:grid-cols-[10rem_minmax(0,1fr)_auto]">
              <Tip label="Version and commit">
                <span className="font-mono text-xs">
                  {shortId(b.tree)} <span className="text-muted-foreground">{shortId(b.commit)}</span>
                </span>
              </Tip>
              {b.request ? (
                <Link to={landing(b.request)} className="truncate hover:underline max-sm:order-last max-sm:col-span-2">
                  {titleOf(b.request)}
                </Link>
              ) : (
                <span className="text-muted-foreground">–</span>
              )}
              <span className="text-muted-foreground text-xs whitespace-nowrap tabular-nums">{formatTime(b.at)}</span>
            </li>
          ))}
        </ul>
      )}
    </Tile>
  )
}

export function ProjectDeploymentsPage() {
  useTopBarViewSwitch()
  const project = useProjectName()
  const detailed = useDetailed()
  const page = usePage<DeploymentsPage>(projectApi(project, "deployments"))
  const rollup = usePage<ProjectPage>(projectApi(project))
  const titleOf = (id: string) => plainTitle(rollup.data?.requests.find((r) => r.id === id)?.title ?? id)

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <ProjectPageFrame project={project} title="Deployments">
            <div className="space-y-4">
              <div className="grid gap-4 @4xl/main:grid-cols-[minmax(0,1fr)_19rem]">
                <div className="min-w-0 space-y-4">
                  <FailedAttempt project={project} attempts={unresolved(d.promotions)} showChecks={rollup.data?.role !== "client" && rollup.data?.level !== "client"} />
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
                  <Releases d={d} />
                </div>
                <aside aria-label="Live and test site" className="space-y-4">
                  <Production d={d} />
                  <TestSite d={d} />
                </aside>
              </div>
              {detailed && (
                <>
                  <PromotionHistory d={d} />
                  <KeptBuilds d={d} titleOf={titleOf} />
                </>
              )}
            </div>
          </ProjectPageFrame>
        )}
      </Loaded>
    </PageBody>
  )
}
