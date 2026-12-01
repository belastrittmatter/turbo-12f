import { FolderPlus, Hourglass, Trash } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"
import { Link, useNavigate } from "react-router"

import { api } from "@/api/client"
import type { TeamPage, TeamProjectRow } from "@/api/types"
import { PersonRow } from "@/components/account/team/person-row"
import { PersonAvatar } from "@/components/avatar"
import { PersonLink } from "@/components/person/person-link"
import { Confirm } from "@/components/confirm"
import { ConnectProjectDialog } from "@/components/connect-project-dialog"
import { Button } from "@/components/optics/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { toast } from "@/components/optics/sonner"
import { NeedsCount } from "@/components/shell/marks"
import { StatusDot } from "@/components/status"
import { ContributorsTile, TeamRolesTile } from "@/components/team-metrics"
import { BentoGrid, MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { useDetailed } from "@/components/view-switch"
import { formatAgo, formatDuration, formatNumber, formatTime, formatUsd } from "@/lib/format"
import { fetchHome } from "@/lib/home"
import { refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { Tip } from "@/components/optics/tooltip"

function projectCost(spend: TeamProjectRow["spend"]): number {
  return spend.usd > 0 ? spend.usd : (spend.estimatedUsd ?? 0)
}

/** People asking to join need an admin now: the band sits first and leads to the check codes. */
function WaitingBand({ slug, n }: { slug: string; n: number }) {
  if (n === 0) return null
  return (
    <ul aria-label="Needs you" className="bg-card overflow-hidden rounded-xl border">
      <PersonRow
        edge
        avatar={
          <span aria-hidden className="text-muted-foreground grid size-8 shrink-0 place-items-center rounded-full border border-dashed">
            <Hourglass className="size-4" />
          </span>
        }
        trailing={
          <Button size="sm" render={<Link to={`/t/${encodeURIComponent(slug)}/people`} />}>
            Review requests
          </Button>
        }
      >
        <p className="flex items-center gap-2 text-sm font-medium">
          Asking to join <NeedsCount count={n} label={n === 1 ? "person" : "people"} />
        </p>
      </PersonRow>
    </ul>
  )
}

/** One column per measure, the same widths in the header and every row so the numbers line up. */
function ProjectRows({ d, detailed, busy, onRemove }: { d: TeamPage; detailed: boolean; busy: boolean; onRemove: (project: string) => void }) {
  const columns = ["minmax(0,1fr)", "5rem", ...(detailed ? ["6.5rem", "5rem", "5rem", "4.5rem"] : []), ...(d.canManage ? ["5rem"] : [])].join(" ")
  const grid = { gridTemplateColumns: columns }
  const head = "text-muted-foreground text-right text-xs"
  const num = "text-right text-sm tabular-nums"
  return (
    <div className="-mx-4 overflow-x-auto">
      <div className="min-w-fit">
        {detailed && (
          <div aria-hidden className="grid items-center gap-x-4 border-b px-4 pb-2" style={grid}>
            <span className="text-muted-foreground text-xs">Project</span>
            <span className="text-muted-foreground text-xs">Status</span>
            <span className={head}>Conversations</span>
            <span className={head}>Released</span>
            <span className={head}>Criteria</span>
            <span className={head}>Spent</span>
            {d.canManage && <span />}
          </div>
        )}
        <ul aria-label="Team projects" className="divide-y">
          {d.projects.map((p) => {
            const cost = projectCost(p.spend)
            return (
              <li key={p.name} className="relative grid items-center gap-x-4 px-4 py-2.5" style={grid}>
                {!p.healthy && <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />}
                <div className="min-w-0">
                  <Link to={`/p/${encodeURIComponent(p.name)}`} className="block truncate font-mono text-sm font-medium hover:underline">
                    {p.name}
                  </Link>
                  {p.repository && <p className="text-muted-foreground truncate font-mono text-xs">{p.repository}</p>}
                  {!p.healthy && p.diagnostic && <p className="text-danger mt-0.5 text-xs text-pretty">{p.diagnostic}</p>}
                </div>
                <span className="flex items-center gap-1.5 text-sm">
                  <StatusDot tone={p.healthy ? "success" : "danger"} />
                  {p.healthy ? "Ready" : "Issue"}
                </span>
                {detailed && (
                  <>
                    <span className={num}>{formatNumber(p.requests)}</span>
                    <span className={num}>{formatNumber(p.released)}</span>
                    <span className={num}>{p.criteriaTotal > 0 ? `${formatNumber(p.criteriaMet)}/${formatNumber(p.criteriaTotal)}` : "–"}</span>
                    <span className={num}>{cost > 0 ? formatUsd(cost) : "–"}</span>
                  </>
                )}
                {d.canManage && (
                  <Button type="button" variant="ghost" size="sm" className="justify-self-end" disabled={busy} onClick={() => onRemove(p.name)}>
                    Remove
                  </Button>
                )}
              </li>
            )
          })}
        </ul>
      </div>
    </div>
  )
}

function Members({ d }: { d: TeamPage }) {
  const active = d.members.filter((m) => !m.pending)
  const invited = d.members.length - active.length
  const shown = active.slice(0, 6)
  return (
    <Tile id="team-people" title="People" meta={active.length} to={`/t/${encodeURIComponent(d.slug)}/people`}>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <ul aria-label="Members" className="flex -space-x-2">
          {shown.map((m) => (
            <Tip key={m.email} label={m.name || m.email}>
              <li>
                <PersonLink email={m.email} aria-label={m.name || m.email}>
                  <PersonAvatar email={m.email} label={m.name || m.email} className="ring-background ring-2" />
                </PersonLink>
              </li>
            </Tip>
          ))}
        </ul>
        {invited > 0 && <span className="text-muted-foreground text-xs tabular-nums">{invited} invited</span>}
      </div>
    </Tile>
  )
}

/** Who this team is and what it holds: projects with their health, then the people, then (only in the detailed view) the work behind the numbers. */
export function TeamOverview({ d, syncAfterMutation }: { d: TeamPage; syncAfterMutation: () => Promise<void> }) {
  const navigate = useNavigate()
  const detailed = useDetailed()
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const isOperator = useApp((s) => (s.session?.signedIn ? s.session.operator : false))
  const [connectOpen, setConnectOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const team = d.slug
  const connected = d.projects.map((p) => p.name).concat(d.availableProjects)

  const assignProject = async (project: string, action: "add" | "remove") => {
    setBusy(true)
    try {
      const res = await api.post<{ notice?: string }>(`/api/t/${encodeURIComponent(team)}/projects`, { project, action })
      toast.success(res.notice ?? "Updated team projects.")
      await syncAfterMutation()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not update team projects.")
    } finally {
      setBusy(false)
    }
  }

  const deleteTeam = async (): Promise<boolean> => {
    setBusy(true)
    try {
      const res = await api.post<{ notice?: string }>(`/api/t/${encodeURIComponent(team)}/delete`, {})
      toast.success(res.notice ?? "Deleted team.")
      setActiveTeam(null)
      await Promise.all([fetchHome().catch(() => undefined), refreshProjects()])
      navigate("/teams", { replace: true })
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not delete team.")
      return false
    } finally {
      setBusy(false)
    }
  }

  const canAdd = d.canManage && d.availableProjects.length > 0
  const adders: ReactNode =
    canAdd || isOperator ? (
      <>
        {canAdd && (
          <Select value="" onValueChange={(v) => v && void assignProject(String(v), "add")} disabled={busy}>
            <SelectTrigger aria-label="Add existing project" className="h-8 w-40 text-xs">
              <SelectValue placeholder="Add project" />
            </SelectTrigger>
            <SelectContent>
              {d.availableProjects.map((p) => (
                <SelectItem key={p} value={p}>
                  {p}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
        {isOperator && (
          <Button type="button" size="sm" variant="outline" onClick={() => setConnectOpen(true)}>
            <FolderPlus aria-hidden /> Connect project
          </Button>
        )}
      </>
    ) : null

  return (
    <div className="grid gap-4">
      {d.canManage && <WaitingBand slug={d.slug} n={d.requests?.length ?? 0} />}

      <Tile id="team-projects" title="Projects" meta={d.projects.length} action={adders}>
        {(d.projects.length > 0 || d.totalRequests > 0) && (
          <MetricRow label="Team totals" className={detailed ? "[&>*]:border-b-0 @4xl/main:grid-cols-4" : "[&>*]:border-b-0 sm:grid-cols-3"}>
            <MetricCell label="Conversations" value={formatNumber(d.totalRequests)} />
            <MetricCell label="Released" value={formatNumber(d.released)} />
            <MetricCell label="Spent" value={formatUsd(projectCost(d.spend))} />
            {detailed && <MetricCell label="Work time" value={formatDuration(d.spend.seconds)} />}
          </MetricRow>
        )}
        {d.projects.length === 0 ? <p className="text-muted-foreground text-sm">None</p> : <ProjectRows d={d} detailed={detailed} busy={busy} onRemove={(name) => void assignProject(name, "remove")} />}
      </Tile>

      <Members d={d} />

      {detailed && (
        <BentoGrid>
          <ContributorsTile contributors={d.contributors} className="@3xl/main:col-span-6 @5xl/main:col-span-12" />
          <TeamRolesTile roles={d.teamRoles} className="@3xl/main:col-span-6 @5xl/main:col-span-12" />
        </BentoGrid>
      )}

      {(d.canManage || detailed) && (
        <div className="flex flex-wrap items-center justify-between gap-3 pt-2">
          {detailed ? (
            <Tip label={formatTime(d.created)}>
              <span className="text-muted-foreground text-xs">
                Created {formatAgo(d.created)}
                {d.createdBy ? ` by ${d.createdBy}` : ""}
              </span>
            </Tip>
          ) : (
            <span />
          )}
          {d.canManage && (
            <Confirm
              trigger={
                <Button type="button" variant="outline" className="text-danger" disabled={busy}>
                  <Trash aria-hidden /> Delete team
                </Button>
              }
              title={`Delete team ${d.name}?`}
              description="Projects inside this team become unassigned, but their repositories and conversations are not deleted."
              confirmLabel="Delete team"
              disabled={busy}
              destructive
              onConfirm={deleteTeam}
            />
          )}
        </div>
      )}

      {isOperator && (
        <ConnectProjectDialog
          open={connectOpen}
          onOpenChange={setConnectOpen}
          connectedProjects={connected}
          defaultTeam={d.slug}
          onCreated={() => {
            void syncAfterMutation()
          }}
        />
      )}
    </div>
  )
}
