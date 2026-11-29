import { ArrowSquareOut, CheckCircle, Images, Package, Pause, Rocket, XCircle } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { ProjectPage, DeploymentsPage, ProjectPromotion } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ScrollRegion } from "@/components/scroll-region"
import { Tile } from "@/components/ui-kit"
import { formatAgo, formatNumber, formatTime } from "@/lib/format"
import { fetchHome } from "@/lib/home"
import { refreshProjects } from "@/lib/projects"
import { usePage } from "@/lib/use-page"
import { ProjectPageFrame, projectApi, projectPath, shortId, useProjectName } from "@/pages/project/shared"

const tips = {
  live: "The build that was last promoted to production and has not been rolled back since.",
  preview: "The project's preview server: one project is served on this machine at a time.",
  release: "Project-level release gate, session sign-offs and the production release for this project.",
  promotions: "Every attempt to promote a tested build to production, newest first, with how it ended.",
  builds: "Deployable builds kept from a passing deploy dry-run, one per source tree.",
  releases: "Conversations released to production, newest first.",
}

const outcomeTone: Record<string, "secondary" | "destructive" | "outline"> = {
  promoted: "secondary",
  failed: "destructive",
  "rolled-back": "destructive",
  refused: "outline",
}

function OutcomeBadge({ outcome }: { outcome: string }) {
  return <Badge variant={outcomeTone[outcome] ?? "outline"}>{outcome}</Badge>
}

function LiveTile({ live, target }: { live: ProjectPromotion | null; target: string }) {
  return (
    <Tile id="deploy-live" info={tips.live} title="Production" icon={<Rocket aria-hidden />}>
      {live ? (
        <div className="space-y-1">
          <p className="text-lg font-semibold">Live</p>
          <p className="text-muted-foreground font-mono text-xs">
            tree {shortId(live.tree)} · commit {shortId(live.commit)}
          </p>
          <p className="text-muted-foreground text-xs">
            Promoted via {live.deployer} {formatAgo(live.at)}
          </p>
        </div>
      ) : (
        <div className="space-y-1">
          <p className="text-lg font-semibold">Nothing promoted</p>
          <p className="text-muted-foreground text-xs">{target}</p>
        </div>
      )}
    </Tile>
  )
}

function PreviewTile({ d }: { d: DeploymentsPage }) {
  const pv = d.preview
  return (
    <Tile id="deploy-preview" info={tips.preview} title="Preview" icon={<ArrowSquareOut aria-hidden />}>
      {pv.running ? (
        <div className="space-y-1">
          <p className="text-lg font-semibold">Running</p>
          <a href={pv.url} target="_blank" rel="noopener noreferrer" className="text-primary font-mono text-xs underline underline-offset-2">
            {pv.url}
          </a>
        </div>
      ) : pv.other ? (
        <div className="space-y-1">
          <p className="text-lg font-semibold">Busy</p>
          <p className="text-muted-foreground text-xs">This machine is serving the preview of {pv.other}.</p>
        </div>
      ) : pv.failed ? (
        <div className="space-y-1">
          <p className="text-danger text-lg font-semibold">Failed</p>
          <p className="text-muted-foreground line-clamp-3 text-xs">{pv.failed}</p>
        </div>
      ) : (
        <div className="space-y-1">
          <p className="text-lg font-semibold">Idle</p>
          <p className="text-muted-foreground text-xs">Start a preview from the Overview tab of any built conversation.</p>
        </div>
      )}
    </Tile>
  )
}

function ReleaseGate({ project, d, onRefetch }: { project: string; d: ProjectPage; onRefetch: () => void }) {
  const [busy, setBusy] = useState(false)
  const rel = d.release

  const run = async (verb: "signoff" | "hold" | "merge", request: string, why?: string): Promise<boolean> => {
    setBusy(true)
    try {
      const body: Record<string, string> = { verb }
      if (request) body.request = request
      if (why) body.why = why
      await api.post(`${projectApi(project)}/release`, body)
      toast.success(verb === "merge" ? `Released ${project}.` : verb === "signoff" ? "Signed off." : "Held back.")
      await Promise.all([fetchHome().catch(() => undefined), refreshProjects()])
      onRefetch()
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Project release action failed.")
      return false
    } finally {
      setBusy(false)
    }
  }

  return (
    <Tile
      id="project-release"
      info={tips.release}
      title="Release gate"
      icon={<Rocket aria-hidden />}
      action={
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant={rel.state === "green" ? "secondary" : rel.state === "red" || rel.state === "unavailable" ? "destructive" : "outline"}>
            {rel.state === "green" ? "Gate green" : rel.state === "red" ? "Gate red" : rel.state === "unavailable" ? "Unavailable" : "No staged release"}
          </Badge>
          {rel.tree && <span className="text-muted-foreground font-mono text-xs">{shortId(rel.tree)}</span>}
          {rel.canRelease && (
            <Confirm
              trigger={
                <Button size="sm" disabled={busy}>
                  <Rocket aria-hidden /> Release to everyone
                </Button>
              }
              title={`Release ${project} to everyone?`}
              description="This merges the staged project branch to production and marks all carried conversations as delivered."
              confirmLabel="Release to everyone"
              disabled={busy}
              onConfirm={() => run("merge", rel.primaryRequest ?? "")}
            />
          )}
        </div>
      }
    >
      {rel.requests.length === 0 ? (
        <p className="text-muted-foreground text-sm">{rel.reasons[0] || "No staged changes are waiting for release."}</p>
      ) : (
        <div className="space-y-3">
          <ul className="divide-y rounded-lg border">
            {rel.requests.map((req) => {
              const isPrimary = req.request === rel.primaryRequest
              const signedOff = req.standing.startsWith("signed off")
              const heldBack = req.standing === "held back"
              return (
                <li key={req.request} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5 text-sm">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <Link to={`/c/${req.request}/signoff`} className="font-mono text-xs font-medium hover:underline">
                        {req.request}
                      </Link>
                      <Badge variant={signedOff ? "secondary" : heldBack ? "destructive" : "outline"} className="text-xs">
                        {req.standing}
                      </Badge>
                    </div>
                    <Link to={`/c/${req.request}/signoff`} className="text-muted-foreground mt-0.5 inline-flex items-center gap-1 text-xs hover:underline">
                      <Images className="size-3" aria-hidden /> View session snapshots & review
                    </Link>
                  </div>
                  {isPrimary && (rel.canSignOff || rel.canHold) && (
                    <div className="flex items-center gap-1.5">
                      {rel.canSignOff && (
                        <Button size="xs" disabled={busy} onClick={() => void run("signoff", req.request)}>
                          Sign off
                        </Button>
                      )}
                      {rel.canHold && (
                        <Confirm
                          trigger={
                            <Button variant="outline" size="xs" disabled={busy}>
                              <Pause aria-hidden /> Hold
                            </Button>
                          }
                          title="Hold back this release?"
                          description="Explain why staging should wait before releasing."
                          confirmLabel="Hold back"
                          field={{ label: "Why hold?" }}
                          disabled={busy}
                          onConfirm={(why) => run("hold", req.request, why)}
                        />
                      )}
                    </div>
                  )}
                </li>
              )
            })}
          </ul>
          {rel.reasons.length > 0 && (
            <ul className="text-muted-foreground list-disc space-y-0.5 pl-4 text-xs">
              {rel.reasons.map((r) => (
                <li key={r}>{r}</li>
              ))}
            </ul>
          )}
          {rel.checks.length > 0 && (
            <ul className="grid gap-1.5 sm:grid-cols-2">
              {rel.checks.map((c) => (
                <li key={c.name} className="flex items-center justify-between gap-2 rounded-md border px-2.5 py-1.5 text-xs">
                  <span className="font-medium">{c.name}</span>
                  <span className="inline-flex items-center gap-1">
                    {c.verdict.toLowerCase() === "pass" ? (
                      <CheckCircle className="size-3.5 text-emerald-600" weight="fill" aria-hidden />
                    ) : (
                      <XCircle className="text-danger size-3.5" weight="fill" aria-hidden />
                    )}
                    {c.verdict}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </Tile>
  )
}

export function ProjectDeploymentsPage() {
  const project = useProjectName()
  const page = usePage<DeploymentsPage>(projectApi(project, "deployments"))
  const rollup = usePage<ProjectPage>(projectApi(project))

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <ProjectPageFrame
            project={project}
            title="Deployments"
            description="Previews, promotions to production and releases for this project."
          >
            <div className="space-y-4">
              <div className="grid gap-4 md:grid-cols-2">
                <LiveTile live={d.live} target={d.target} />
                <PreviewTile d={d} />
              </div>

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

              <Tile id="deploy-promotions" info={tips.promotions} title="Promotion history" icon={<Rocket aria-hidden />}>
                {d.promotions.length === 0 ? (
                  <p className="text-muted-foreground text-sm">No build has been promoted yet. {d.target}.</p>
                ) : (
                  <ScrollRegion label="Promotion history" className="rounded-lg border">
                    <table className="w-full text-sm">
                      <thead>
                        <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                          <th scope="col" className="px-3 py-2 font-medium">Outcome</th>
                          <th scope="col" className="px-3 py-2 font-medium">Tree</th>
                          <th scope="col" className="px-3 py-2 font-medium">Commit</th>
                          <th scope="col" className="px-3 py-2 font-medium">Deployer</th>
                          <th scope="col" className="px-3 py-2 font-medium">Detail</th>
                          <th scope="col" className="px-3 py-2 text-right font-medium">When</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y">
                        {d.promotions.map((p) => (
                          <tr key={`${p.tree}-${p.at}-${p.outcome}`} className="align-top">
                            <td className="px-3 py-2">
                              <OutcomeBadge outcome={p.outcome} />
                              {p.class && <p className="text-muted-foreground mt-0.5 text-[0.6875rem]">{p.class}</p>}
                            </td>
                            <td className="px-3 py-2 font-mono text-xs">{shortId(p.tree)}</td>
                            <td className="px-3 py-2 font-mono text-xs">{shortId(p.commit)}</td>
                            <td className="px-3 py-2 text-xs">{p.deployer}</td>
                            <td className="text-muted-foreground max-w-md px-3 py-2 text-xs">{p.detail || (p.previous ? `Rolled back from ${shortId(p.previous)}` : "")}</td>
                            <td className="px-3 py-2 text-right text-xs whitespace-nowrap">{formatTime(p.at)}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </ScrollRegion>
                )}
              </Tile>

              <div className="grid gap-4 lg:grid-cols-2">
                <Tile id="deploy-builds" info={tips.builds} title="Kept builds" icon={<Package aria-hidden />}>
                  {d.builds.length === 0 ? (
                    <p className="text-muted-foreground text-sm">No deployable build has been kept yet. A passing deploy dry-run keeps one.</p>
                  ) : (
                    <ul className="divide-y rounded-lg border">
                      {d.builds.map((b) => (
                        <li key={b.tree} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs">
                          <div className="min-w-0">
                            <p className="font-mono">
                              tree {shortId(b.tree)} · commit {shortId(b.commit)}
                            </p>
                            {b.request && (
                              <Link to={`/c/${b.request}`} className="text-muted-foreground font-mono hover:underline">
                                {b.request}
                              </Link>
                            )}
                          </div>
                          <span className="text-muted-foreground whitespace-nowrap">{formatTime(b.at)}</span>
                        </li>
                      ))}
                    </ul>
                  )}
                </Tile>

                <Tile id="deploy-releases" info={tips.releases} title="Releases" icon={<Rocket aria-hidden />}>
                  {d.releases.length === 0 ? (
                    <p className="text-muted-foreground text-sm">No conversation has been released to production from this project yet.</p>
                  ) : (
                    <ul className="divide-y rounded-lg border">
                      {d.releases.map((row) => (
                        <li key={`${row.request}-${row.at}`} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs">
                          <div className="min-w-0">
                            <Link to={`/c/${row.request}/signoff`} className="block truncate font-medium hover:underline">
                              {row.title}
                            </Link>
                            <span className="text-muted-foreground">
                              <span className="font-mono">{row.request}</span>
                              {row.by ? ` · by ${row.by}` : ""}
                              {row.at > 0 ? ` · ${formatTime(row.at)}` : ""}
                            </span>
                          </div>
                          {row.promotion && <Badge variant="secondary">{row.promotion}</Badge>}
                        </li>
                      ))}
                    </ul>
                  )}
                  <p className="text-muted-foreground text-xs tabular-nums">
                    {formatNumber(d.releases.length)} release{d.releases.length === 1 ? "" : "s"} ·{" "}
                    <Link to={projectPath(project, "ci")} className="underline underline-offset-2">
                      Gate checks in CI
                    </Link>
                  </p>
                </Tile>
              </div>
            </div>
          </ProjectPageFrame>
        )}
      </Loaded>
    </PageBody>
  )
}
