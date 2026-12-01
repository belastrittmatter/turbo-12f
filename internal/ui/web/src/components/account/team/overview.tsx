import { CheckCircle, FolderPlus, Hourglass, Trash, WarningCircle } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"
import { Link, useNavigate } from "react-router"

import { api } from "@/api/client"
import type { TeamPage, TeamProjectRow } from "@/api/types"
import { PersonRow } from "@/components/account/team/person-row"
import { PersonAvatar } from "@/components/avatar"
import { PersonLink } from "@/components/person/person-link"
import { Confirm } from "@/components/confirm"
import { ConnectProjectDialog } from "@/components/connect-project-dialog"
import { Row, Rows, Section } from "@/components/evidence/frame"
import { Button } from "@/components/optics/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { toast } from "@/components/optics/sonner"
import { ContributorsTile, TeamRolesTile } from "@/components/team-metrics"
import { plural } from "@/components/telemetry/section"
import { BentoGrid } from "@/components/ui-kit"
import { useDetailed } from "@/components/view-switch"
import { formatAgo, formatDuration, formatNumber, formatTime, formatUsd } from "@/lib/format"
import { fetchHome } from "@/lib/home"
import { refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

function projectCost(spend: TeamProjectRow["spend"]): number {
  return spend.usd > 0 ? spend.usd : (spend.estimatedUsd ?? 0)
}

/** The team's numbers on one quiet line. */
function KeyNumbers({ d, detailed }: { d: TeamPage; detailed: boolean }) {
  const items: { value: string; label: string }[] = [
    { value: formatNumber(d.projects.length), label: d.projects.length === 1 ? "project" : "projects" },
    { value: formatNumber(d.totalRequests), label: d.totalRequests === 1 ? "conversation" : "conversations" },
    { value: formatNumber(d.released), label: "released" },
    { value: formatUsd(projectCost(d.spend)), label: "spent" },
  ]
  if (detailed) {
    items.push({ value: formatDuration(d.spend.seconds), label: "work time" })
  }
  return (
    <dl className="flex flex-wrap items-baseline gap-x-6 gap-y-1 text-sm">
      {items.map((i) => (
        <div key={i.label} className="flex items-baseline gap-1.5">
          <dd className="font-mono font-semibold tabular-nums">{i.value}</dd>
          <dt className="text-muted-foreground">{i.label}</dt>
        </div>
      ))}
    </dl>
  )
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
        <p className="text-sm font-medium">{plural(n, "person", "people")} asking to join</p>
        <p className="text-muted-foreground text-xs">Check the code on their screen, then approve.</p>
      </PersonRow>
    </ul>
  )
}

function StatusIcon({ ok }: { ok: boolean }) {
  return ok ? <CheckCircle weight="fill" className="text-success size-5" aria-hidden /> : <WarningCircle weight="fill" className="text-danger size-5" aria-hidden />
}

function ProjectRows({ d, detailed, busy, onRemove }: { d: TeamPage; detailed: boolean; busy: boolean; onRemove: (project: string) => void }) {
  return (
    <Rows label="Team projects">
      {d.projects.map((p) => {
        const cost = projectCost(p.spend)
        return (
          <Row
            key={p.name}
            edge={p.healthy ? undefined : "failed"}
            icon={<StatusIcon ok={p.healthy} />}
            trailing={
              d.canManage && (
                <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => onRemove(p.name)}>
                  Remove
                </Button>
              )
            }
          >
            <div className="flex flex-wrap items-baseline gap-x-2">
              <Link to={`/p/${encodeURIComponent(p.name)}`} className="font-mono text-sm font-medium hover:underline">
                {p.name}
              </Link>
              <span className={cn("text-xs font-medium", p.healthy ? "text-success" : "text-danger")}>{p.healthy ? "Ready" : "Issue"}</span>
            </div>
            {p.repository && <p className="text-muted-foreground font-mono text-xs">{p.repository}</p>}
            {!p.healthy && p.diagnostic && <p className="text-danger mt-0.5 text-xs text-pretty">{p.diagnostic}</p>}
            {detailed && (
              <p className="text-muted-foreground mt-0.5 text-xs tabular-nums">
                {plural(p.requests, "conversation")}, {formatNumber(p.released)} released, {formatNumber(p.criteriaMet)} of {formatNumber(p.criteriaTotal)} criteria met
                {cost > 0 && `, ${formatUsd(cost)} spent`}
              </p>
            )}
          </Row>
        )
      })}
    </Rows>
  )
}

function Members({ d }: { d: TeamPage }) {
  const active = d.members.filter((m) => !m.pending)
  const invited = d.members.length - active.length
  const shown = active.slice(0, 6)
  return (
    <Section
      title="People"
      action={
        <Link to={`/t/${encodeURIComponent(d.slug)}/people`} className="text-primary text-sm font-medium underline-offset-4 hover:underline">
          {d.canManage ? "Invite and manage people" : "See everyone"}
        </Link>
      }
    >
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
        <p className="text-muted-foreground text-sm">
          {plural(active.length, "member")}
          {invited > 0 && `, ${plural(invited, "invite")} not accepted yet`}
        </p>
      </div>
    </Section>
  )
}

/** Who this team is and what it holds: projects with their health, then the people, then (only in the detailed view) the work behind the numbers. */
export function TeamOverview({ d, syncAfterMutation }: { d: TeamPage; syncAfterMutation: () => Promise<void> }) {
  const navigate = useNavigate()
  const detailed = useDetailed()
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const isOperator = useApp((s) => (s.session?.signedIn ? s.session.operator : false))
  const [connectOpen, setConnectOpen] = useState(false)
  const [selectedProject, setSelectedProject] = useState("")
  const [busy, setBusy] = useState(false)
  const team = d.slug
  const connected = d.projects.map((p) => p.name).concat(d.availableProjects)

  const assignProject = async (project: string, action: "add" | "remove") => {
    setBusy(true)
    try {
      const res = await api.post<{ notice?: string }>(`/api/t/${encodeURIComponent(team)}/projects`, { project, action })
      toast.success(res.notice ?? "Updated team projects.")
      if (action === "add") setSelectedProject("")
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
      <div className="flex flex-wrap items-center gap-2">
        {canAdd && (
          <>
            <Select value={selectedProject} onValueChange={(v) => setSelectedProject(String(v ?? ""))}>
              <SelectTrigger aria-label="Add existing project" className="h-8 w-52 text-xs">
                <SelectValue placeholder="Add an existing project…" />
              </SelectTrigger>
              <SelectContent>
                {d.availableProjects.map((p) => (
                  <SelectItem key={p} value={p}>
                    {p}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Button size="sm" disabled={!selectedProject || busy} onClick={() => void assignProject(selectedProject, "add")}>
              Add to team
            </Button>
          </>
        )}
        {isOperator && (
          <Button type="button" size="sm" variant="outline" onClick={() => setConnectOpen(true)}>
            <FolderPlus aria-hidden /> Connect project
          </Button>
        )}
      </div>
    ) : null

  return (
    <div className="max-w-4xl space-y-8">
      {d.canManage && <WaitingBand slug={d.slug} n={d.requests?.length ?? 0} />}

      {(d.projects.length > 0 || d.totalRequests > 0) && <KeyNumbers d={d} detailed={detailed} />}

      <Section title="Projects">
        {d.projects.length === 0 ? (
          <p className="text-muted-foreground text-sm">{d.canManage || isOperator ? "This team has no projects yet. Add one that already exists or connect a new one." : "This team has no projects yet."}</p>
        ) : (
          <ProjectRows d={d} detailed={detailed} busy={busy} onRemove={(name) => void assignProject(name, "remove")} />
        )}
        {adders}
      </Section>

      <Members d={d} />

      {detailed && (
        <>
          <dl className="text-muted-foreground grid gap-x-8 gap-y-1 text-xs sm:grid-cols-3">
            <div>
              <dt className="inline">Address </dt>
              <dd className="text-foreground inline font-mono">{d.slug}</dd>
            </div>
            <div>
              <dt className="inline">Created </dt>
              <Tip label={formatTime(d.created)}>
                <dd className="text-foreground inline">
                  {formatAgo(d.created)}
                  {d.createdBy ? ` by ${d.createdBy}` : ""}
                </dd>
              </Tip>
            </div>
            <div>
              <dt className="inline">Your role </dt>
              <dd className="text-foreground inline capitalize">{d.role}</dd>
            </div>
          </dl>
          <BentoGrid>
            <ContributorsTile contributors={d.contributors} className="md:col-span-6 xl:col-span-12" />
            <TeamRolesTile roles={d.teamRoles} className="md:col-span-6 xl:col-span-12" />
          </BentoGrid>
        </>
      )}

      {d.canManage && (
        <section aria-labelledby="team-delete" className="flex flex-wrap items-center justify-between gap-x-8 gap-y-3 border-t pt-6">
          <div className="max-w-xl">
            <h3 id="team-delete" className="text-sm font-semibold">
              Delete this team
            </h3>
            <p className="text-muted-foreground mt-0.5 text-sm text-pretty">Its member list is removed. Projects stay where they are, without a team. Their repositories and conversations are kept.</p>
          </div>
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
        </section>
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
