import { ArrowRight, ArrowSquareOut } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { DeploymentsPage, ProjectPage, ProjectPromotion } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { Outcome, type OutcomeTone } from "@/components/project/outcome"
import { ReleaseGate } from "@/components/project/release-gate"
import { ScrollRegion } from "@/components/scroll-region"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatAgo, formatTime } from "@/lib/format"
import { plainTitle } from "@/lib/text"
import { usePage } from "@/lib/use-page"
import { ProjectPageFrame, projectApi, projectPath, shortId, useProjectName } from "@/pages/project/shared"

const outcomes: Record<string, { tone: OutcomeTone; label: string; headline: string }> = {
  promoted: { tone: "success", label: "Promoted", headline: "The last release went live" },
  failed: { tone: "danger", label: "Failed", headline: "The last release attempt failed" },
  "rolled-back": { tone: "danger", label: "Rolled back", headline: "The last release was rolled back" },
  refused: { tone: "warning", label: "Refused", headline: "The last release was refused" },
}

const outcomeOf = (outcome: string) => outcomes[outcome] ?? { tone: "neutral" as const, label: outcome, headline: `The last release ended: ${outcome}` }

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
  return (
    <section aria-labelledby="release-failed" className="bg-card relative overflow-hidden rounded-xl border shadow-xs">
      <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 py-4 pr-5 pl-6">
        <div className="min-w-0 space-y-1">
          <h2 id="release-failed" className="text-lg font-semibold">
            {look.headline}
          </h2>
          <p className="text-muted-foreground text-sm text-pretty">
            {formatAgo(latest.at)}. {detailOf(latest) || "No reason was recorded."}
            {attempts.length > 1 ? ` ${attempts.length - 1} earlier ${attempts.length === 2 ? "attempt" : "attempts"} also did not go live.` : ""}
          </p>
        </div>
        {showChecks && (
          <Button variant="outline" render={<Link to={projectPath(project, "ci")} />} nativeButton={false}>
            Open checks
          </Button>
        )}
      </div>
    </section>
  )
}

function Releases({ d }: { d: DeploymentsPage }) {
  return (
    <section aria-labelledby="gone-live" className="space-y-1">
      <h2 id="gone-live" className="flex items-baseline gap-2 text-lg font-semibold">
        Gone live
        <span className="text-muted-foreground text-sm font-normal tabular-nums">{d.releases.length}</span>
      </h2>
      {d.releases.length === 0 ? (
        <p className="text-muted-foreground text-sm text-pretty">Nothing has gone live from this project yet. When a conversation is released, it is listed here.</p>
      ) : (
        <ul className="divide-y">
          {d.releases.map((row) => (
            <li key={`${row.request}-${row.at}`} className="hover:bg-muted/40 relative flex items-center justify-between gap-4 px-1 py-3 transition-colors">
              <div className="min-w-0">
                <Link to={`/c/${row.request}/signoff`} className="focus-visible:ring-ring/50 line-clamp-1 rounded font-medium outline-none after:absolute after:inset-0 focus-visible:ring-2">
                  {plainTitle(row.title)}
                </Link>
                <p className="text-muted-foreground text-sm">
                  {row.at > 0 ? formatAgo(row.at) : "Time not recorded"}
                  {row.by ? ` by ${row.by}` : ""}
                </p>
              </div>
              <span className="text-primary inline-flex shrink-0 items-center gap-1 text-sm font-medium">
                View report <ArrowRight className="size-4" aria-hidden />
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function LiveNow({ d }: { d: DeploymentsPage }) {
  const live = d.live
  return (
    <section aria-labelledby="live-now" className="space-y-3">
      <h2 id="live-now" className="text-lg font-semibold">
        Live now
      </h2>
      <div className="relative overflow-hidden rounded-lg border p-4">
        <span aria-hidden className="chequered pointer-events-none absolute inset-y-0 right-0 w-28 [mask-image:linear-gradient(to_left,black,transparent)]" />
        {live ? (
          <div className="relative space-y-1">
            <p className="text-2xl leading-tight font-semibold">Live</p>
            <p className="text-muted-foreground text-sm">Went live {formatAgo(live.at)} via {live.deployer}.</p>
            <p className="text-muted-foreground font-mono text-xs">
              version {shortId(live.tree)} · commit {shortId(live.commit)}
            </p>
          </div>
        ) : (
          <div className="relative space-y-1">
            <p className="text-2xl leading-tight font-semibold">Nothing promoted</p>
            <p className="text-muted-foreground text-sm text-pretty">{d.target}</p>
          </div>
        )}
      </div>
    </section>
  )
}

function TestSite({ d }: { d: DeploymentsPage }) {
  const pv = d.preview
  return (
    <section aria-labelledby="test-site" className="space-y-2">
      <h2 id="test-site" className="text-lg font-semibold">
        Test site
      </h2>
      {pv.running ? (
        <>
          <Outcome tone="success">Running</Outcome>
          <Button render={<a href={pv.url} target="_blank" rel="noopener noreferrer" />} nativeButton={false} variant="outline" size="sm">
            <ArrowSquareOut aria-hidden /> Open the test site
          </Button>
        </>
      ) : pv.other ? (
        <p className="text-muted-foreground text-sm text-pretty">The test site is showing {pv.other} right now. Only one project is shown at a time.</p>
      ) : pv.failed ? (
        <>
          <Outcome tone="danger">Did not start</Outcome>
          <p className="text-muted-foreground line-clamp-3 text-sm text-pretty">{pv.failed}</p>
        </>
      ) : (
        <p className="text-muted-foreground text-sm text-pretty">Not running. Start it from the overview of a built conversation.</p>
      )}
    </section>
  )
}

function PromotionHistory({ d }: { d: DeploymentsPage }) {
  return (
    <section aria-labelledby="promotion-history" className="space-y-3">
      <h2 id="promotion-history" className="text-lg font-semibold">
        Promotion history
      </h2>
      {d.promotions.length === 0 ? (
        <p className="text-muted-foreground text-sm text-pretty">No build has been promoted yet. {d.target}.</p>
      ) : (
        <ScrollRegion label="Promotion history">
          <table className="w-full text-sm">
            <thead>
              <tr className="text-muted-foreground border-b text-left text-xs">
                <th scope="col" className="px-1 py-2 font-medium">Outcome</th>
                <th scope="col" className="px-3 py-2 font-medium">Version</th>
                <th scope="col" className="px-3 py-2 font-medium">Commit</th>
                <th scope="col" className="px-3 py-2 font-medium">Promoted by</th>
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
                      <Outcome tone={look.tone}>{look.label}</Outcome>
                      {p.class && <p className="text-muted-foreground mt-0.5 pl-5.5 text-xs">{p.class}</p>}
                    </td>
                    <td className="px-3 py-2.5 font-mono text-xs">{shortId(p.tree)}</td>
                    <td className="px-3 py-2.5 font-mono text-xs">{shortId(p.commit)}</td>
                    <td className="px-3 py-2.5 text-xs">{p.deployer}</td>
                    <td className="text-muted-foreground max-w-md px-3 py-2.5 text-xs">{detailOf(p)}</td>
                    <td className="px-1 py-2.5 text-right text-xs whitespace-nowrap">{formatTime(p.at)}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </ScrollRegion>
      )}
    </section>
  )
}

function KeptBuilds({ d }: { d: DeploymentsPage }) {
  return (
    <section aria-labelledby="kept-builds" className="space-y-3">
      <h2 id="kept-builds" className="text-lg font-semibold">
        Kept builds
      </h2>
      {d.builds.length === 0 ? (
        <p className="text-muted-foreground text-sm text-pretty">No deployable build has been kept yet. A passing deploy dry-run keeps one.</p>
      ) : (
        <ul className="divide-y">
          {d.builds.map((b) => (
            <li key={b.tree} className="flex flex-wrap items-center justify-between gap-2 py-2.5 text-sm">
              <div className="min-w-0">
                <p className="font-mono text-xs">
                  version {shortId(b.tree)} · commit {shortId(b.commit)}
                </p>
                {b.request && (
                  <Link to={`/c/${b.request}`} className="text-muted-foreground font-mono text-xs hover:underline">
                    {b.request}
                  </Link>
                )}
              </div>
              <span className="text-muted-foreground text-xs whitespace-nowrap">{formatTime(b.at)}</span>
            </li>
          ))}
        </ul>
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
        {(d) => (
          <ProjectPageFrame project={project} title="Deployments" description="What is live, what is waiting to go live, and what has shipped.">
            <div className="space-y-8">
              <div className="grid gap-10 lg:grid-cols-[minmax(0,1fr)_19rem]">
                <div className="min-w-0 space-y-8">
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
                <aside aria-label="Live and test site" className="space-y-8 lg:border-l lg:pl-8">
                  <LiveNow d={d} />
                  <TestSite d={d} />
                </aside>
              </div>
              {detailed && (
                <div className="space-y-8 border-t pt-8">
                  <PromotionHistory d={d} />
                  <KeptBuilds d={d} />
                </div>
              )}
            </div>
          </ProjectPageFrame>
        )}
      </Loaded>
    </PageBody>
  )
}
