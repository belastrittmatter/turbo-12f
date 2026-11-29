import {
  ArrowsLeftRight,
  Buildings,
  FolderPlus,
  GearSix,
  GithubLogo,
  Hourglass,
  ShieldCheck,
  ShieldSlash,
  Trash,
  UserMinus,
  UserPlus,
  UsersThree,
  WarningCircle,
  X,
} from "@phosphor-icons/react"
import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react"
import { Link, Navigate, useLocation, useNavigate, useParams } from "react-router"

import { api } from "@/api/client"
import type { AccessPage, KnownContact, TeamMemberView, TeamPage, TeamRole } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { ConnectProductDialog } from "@/components/connect-product-dialog"
import { EmailCombobox } from "@/components/contact-combobox"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { toast } from "@/components/optics/sonner"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { ScrollRegion } from "@/components/scroll-region"
import { ResetPasswordDialog, TailscaleDialog, WaitingForAccess } from "@/components/team-operator-tools"
import { ContributorsTile, TeamRolesTile } from "@/components/team-metrics"
import { TeamSetupPanel, teamRoleOptions } from "@/components/team-setup-panel"
import { BentoGrid, CopyButton, Meter, StatTile, Tile } from "@/components/ui-kit"
import { formatAgo, formatDuration, formatNumber, formatTime, formatUsd } from "@/lib/format"
import { fetchHome } from "@/lib/home"
import { refreshProducts } from "@/lib/products"
import { useApp } from "@/lib/store"
import { useActions, type RunAction } from "@/lib/use-actions"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"

export function CreateTeamDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onCreated?: (slug: string) => void
}) {
  const [name, setName] = useState("")
  const [slug, setSlug] = useState("")
  const [description, setDescription] = useState("")
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim()) {
      setError("Enter a team name.")
      return
    }
    setBusy(true)
    setError(null)
    try {
      const res = await api.post<{ notice?: string; team?: { slug: string } }>("/api/teams", {
        name: name.trim(),
        slug: slug.trim(),
        description: description.trim(),
      })
      toast.success(res.notice ?? "Created team.")
      setName("")
      setSlug("")
      setDescription("")
      onOpenChange(false)
      await Promise.all([fetchHome().catch(() => undefined), refreshProducts()])
      if (res.team?.slug) onCreated?.(res.team.slug)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not create team.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup containerClassName="max-w-md gap-4 pb-0">
        <form onSubmit={(e) => void submit(e)} className="grid gap-4">
          <DialogHeader>
            <DialogTitle>Create team</DialogTitle>
            <DialogDescription>Group projects under a team to share members, permissions and delivery metrics. You become its owner.</DialogDescription>
          </DialogHeader>
          {error && (
            <Alert variant="destructive">
              <WarningCircle aria-hidden />
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          <div className="grid gap-1.5">
            <Label htmlFor="create-team-name">Team name</Label>
            <Input id="create-team-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Core Platform" disabled={busy} required />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="create-team-slug">Team slug (optional)</Label>
            <Input
              id="create-team-slug"
              value={slug}
              onChange={(e) => setSlug(e.target.value)}
              placeholder="core-platform"
              className="font-mono text-xs"
              disabled={busy}
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="create-team-desc">Description (optional)</Label>
            <Input
              id="create-team-desc"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Customer storefront & internal APIs"
              disabled={busy}
            />
          </div>
          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" disabled={busy} />}>Cancel</DialogClose>
            <Button type="submit" disabled={busy}>
              {busy ? "Creating…" : "Create team"}
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}

function CurrentTeamRedirect({ suffix }: { suffix: string }) {
  const home = useApp((s) => s.home)
  const activeTeam = useApp((s) => s.activeTeam)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    if (!home) fetchHome().catch(() => setFailed(true))
  }, [home])

  if (failed) return <Navigate to="/" replace />
  if (!home) return <PageSkeleton rows={2} />
  const teams = home.teams ?? []
  const slug = teams.find((t) => t.slug === activeTeam)?.slug ?? teams[0]?.slug
  return <Navigate replace to={slug ? `/t/${encodeURIComponent(slug)}${suffix}` : "/welcome/team"} />
}

export function TeamsRedirect() {
  return <CurrentTeamRedirect suffix="" />
}

export function AccessRedirect() {
  return <CurrentTeamRedirect suffix="/people" />
}

export function TeamSetupPageView() {
  const navigate = useNavigate()
  const home = useApp((s) => s.home)
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const [started, setStarted] = useState(false)

  useEffect(() => {
    if (!home) void fetchHome().catch(() => undefined)
  }, [home])

  if (!home) return <PageSkeleton rows={2} />
  if (!started && (home.teams?.length ?? 0) > 0) return <Navigate to="/" replace />

  return (
    <PageBody>
      <PageHeader title="Set up your team" description="Teams keep your projects and the people who work on them together." />
      <TeamSetupPanel
        onCreated={() => setStarted(true)}
        onDone={(slug) => {
          if (slug) setActiveTeam(slug)
          navigate(slug ? `/t/${encodeURIComponent(slug)}/people` : "/", { replace: true })
        }}
      />
    </PageBody>
  )
}

type TeamTab = "overview" | "people"

function TeamTabs({ slug, active, people }: { slug: string; active: TeamTab; people: number }) {
  const base = `/t/${encodeURIComponent(slug)}`
  const tabs: { id: TeamTab; label: string; to: string; icon: typeof Buildings; count?: number }[] = [
    { id: "overview", label: "Overview", to: base, icon: Buildings },
    { id: "people", label: "People", to: `${base}/people`, icon: UsersThree, count: people },
  ]
  return (
    <div role="tablist" aria-label="Team sections" className="mb-6 flex flex-wrap gap-2 border-b pb-3">
      {tabs.map((t) => {
        const Glyph = t.icon
        const on = active === t.id
        return (
          <Link
            key={t.id}
            to={t.to}
            replace
            role="tab"
            aria-selected={on}
            className={cn(
              "focus-visible:ring-ring/50 inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-sm font-medium transition-colors outline-none focus-visible:ring-2",
              on ? "bg-foreground text-background border-foreground" : "text-muted-foreground hover:bg-accent hover:text-foreground",
            )}
          >
            <Glyph className="size-4" aria-hidden />
            {t.label}
            {t.count !== undefined && <span className={cn("text-xs tabular-nums", on ? "opacity-80" : "text-muted-foreground")}>{t.count}</span>}
          </Link>
        )
      })}
    </div>
  )
}

function Initials({ label }: { label: string }) {
  const parts = label.replace(/@.*$/, "").split(/[\s._-]+/).filter(Boolean)
  const text = ((parts[0]?.[0] ?? "?") + (parts.length > 1 ? (parts[1]?.[0] ?? "") : "")).toUpperCase()
  return (
    <span aria-hidden className="bg-primary/10 text-primary border-primary/20 grid size-8 shrink-0 place-items-center rounded-full border text-xs font-semibold">
      {text}
    </span>
  )
}

function OverviewTab({ d, syncAfterMutation }: { d: TeamPage; syncAfterMutation: () => Promise<void> }) {
  const navigate = useNavigate()
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const isOperator = useApp((s) => (s.session?.signedIn ? s.session.operator : false))
  const [connectOpen, setConnectOpen] = useState(false)
  const [selectedProd, setSelectedProd] = useState("")
  const [editName, setEditName] = useState(d.name)
  const [editDesc, setEditDesc] = useState(d.description ?? "")
  const [busy, setBusy] = useState(false)
  const team = d.slug
  const allVisibleProjects = d.products.map((p) => p.name).concat(d.availableProducts)

  const assignProject = async (project: string, action: "add" | "remove") => {
    setBusy(true)
    try {
      const res = await api.post<{ notice?: string }>(`/api/t/${encodeURIComponent(team)}/products`, { product: project, action })
      toast.success(res.notice ?? "Updated team projects.")
      if (action === "add") setSelectedProd("")
      await syncAfterMutation()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not update team projects.")
    } finally {
      setBusy(false)
    }
  }

  const saveSettings = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      const res = await api.post<{ notice?: string }>(`/api/t/${encodeURIComponent(team)}`, {
        name: editName.trim(),
        description: editDesc.trim(),
      })
      toast.success(res.notice ?? "Saved team settings.")
      await syncAfterMutation()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not save team settings.")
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
      await Promise.all([fetchHome().catch(() => undefined), refreshProducts()])
      navigate("/teams", { replace: true })
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not delete team.")
      return false
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="space-y-5">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <StatTile compact label="Projects" info="Projects assigned to this team." value={d.products.length} />
        <StatTile compact label="Conversations" info="Total factory runs across the projects in this team." value={d.totalRequests} />
        <StatTile compact label="Released" info="Conversations shipped to production across this team." value={d.released} />
        <StatTile
          compact
          label="Spend"
          info="Combined token/API cost and active compute time across this team."
          text={formatUsd(d.spend.usd > 0 ? d.spend.usd : (d.spend.estimatedUsd ?? 0))}
          hint={`${formatDuration(d.spend.seconds)} work time`}
        />
      </div>

      <Tile
        id="team-info"
        title="Team info"
        icon={<GearSix aria-hidden />}
        info={d.canManage ? "Rename or describe this team. Only owners can change it." : "Details about this team. Only owners can change it."}
      >
        {d.canManage ? (
          <form onSubmit={(e) => void saveSettings(e)} className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label htmlFor="team-edit-name">Team name</Label>
              <Input id="team-edit-name" value={editName} onChange={(e) => setEditName(e.target.value)} disabled={busy} required />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="team-edit-desc">Description</Label>
              <Input id="team-edit-desc" value={editDesc} onChange={(e) => setEditDesc(e.target.value)} disabled={busy} />
            </div>
            <div className="flex justify-end sm:col-span-2">
              <Button type="submit" size="sm" disabled={busy || !editName.trim() || (editName.trim() === d.name && editDesc.trim() === (d.description ?? ""))}>
                Save team
              </Button>
            </div>
          </form>
        ) : (
          <p className="text-sm">{d.description || "No description yet."}</p>
        )}
        <dl className="text-muted-foreground grid gap-x-6 gap-y-1 border-t pt-3 text-xs sm:grid-cols-3">
          <div>
            <dt className="inline">Slug </dt>
            <dd className="text-foreground inline font-mono">{d.slug}</dd>
          </div>
          <div>
            <dt className="inline">Created </dt>
            <dd className="text-foreground inline" title={formatTime(d.created)}>
              {formatAgo(d.created)}
              {d.createdBy ? ` by ${d.createdBy}` : ""}
            </dd>
          </div>
          <div>
            <dt className="inline">Your role </dt>
            <dd className="text-foreground inline capitalize">{d.role}</dd>
          </div>
        </dl>
      </Tile>

      <Tile
        id="team-projects"
        title={`Projects (${d.products.length})`}
        info="Projects assigned to this team. Every conversation inside a project counts toward the team's metrics."
        action={
          <div className="flex flex-wrap items-center gap-2">
            {d.canManage && d.availableProducts.length > 0 && (
              <>
                <Select value={selectedProd} onValueChange={(v) => setSelectedProd(String(v ?? ""))}>
                  <SelectTrigger aria-label="Add existing project" className="h-8 w-44 text-xs">
                    <SelectValue placeholder="Add existing project…" />
                  </SelectTrigger>
                  <SelectContent>
                    {d.availableProducts.map((p) => (
                      <SelectItem key={p} value={p}>
                        {p}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Button size="xs" disabled={!selectedProd || busy} onClick={() => void assignProject(selectedProd, "add")}>
                  Add
                </Button>
              </>
            )}
            {isOperator && (
              <Button type="button" size="xs" variant="outline" onClick={() => setConnectOpen(true)}>
                <FolderPlus aria-hidden /> Connect project
              </Button>
            )}
          </div>
        }
      >
        {d.products.length === 0 ? (
          <p className="text-muted-foreground text-sm">No projects in this team yet.</p>
        ) : (
          <ScrollRegion label="Team projects" className="rounded-lg border">
            <table className="w-full text-sm tabular-nums">
              <thead>
                <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                  <th scope="col" className="px-3.5 py-2 font-medium">Project</th>
                  <th scope="col" className="px-3 py-2 font-medium">Status</th>
                  <th scope="col" className="px-3 py-2 text-right font-medium">Chats</th>
                  <th scope="col" className="px-3 py-2 text-right font-medium">Released</th>
                  <th scope="col" className="px-3 py-2 text-right font-medium">Criteria</th>
                  <th scope="col" className="px-3 py-2 text-right font-medium">Cost</th>
                  {d.canManage && <th scope="col" className="px-3.5 py-2 text-right font-medium">Action</th>}
                </tr>
              </thead>
              <tbody className="divide-y">
                {d.products.map((p) => {
                  const cost = p.spend.usd > 0 ? p.spend.usd : (p.spend.estimatedUsd ?? 0)
                  return (
                    <tr key={p.name} className="hover:bg-muted/40 transition-colors">
                      <td className="px-3.5 py-2.5 text-left">
                        <Link to={`/p/${encodeURIComponent(p.name)}`} className="font-mono font-medium hover:underline">
                          {p.name}
                        </Link>
                        {p.repository && (
                          <span className="text-muted-foreground mt-0.5 flex items-center gap-1 font-mono text-xs">
                            <GithubLogo className="size-3" aria-hidden /> {p.repository}
                          </span>
                        )}
                      </td>
                      <td className="px-3 py-2.5">
                        <Badge variant={p.healthy ? "secondary" : "destructive"}>{p.healthy ? "Ready" : "Issue"}</Badge>
                      </td>
                      <td className="px-3 py-2.5 text-right">{formatNumber(p.requests)}</td>
                      <td className="px-3 py-2.5 text-right">{formatNumber(p.released)}</td>
                      <td className="px-3 py-2.5 text-right">
                        <div className="inline-flex w-24 flex-col gap-1">
                          <span className="text-xs">{p.criteriaMet}/{p.criteriaTotal}</span>
                          <Meter value={p.criteriaMet} max={Math.max(1, p.criteriaTotal)} tone="bg-emerald-500" />
                        </div>
                      </td>
                      <td className="px-3 py-2.5 text-right">{cost > 0 ? formatUsd(cost) : "n/a"}</td>
                      {d.canManage && (
                        <td className="px-3.5 py-2.5 text-right">
                          <Button type="button" variant="ghost" size="xs" disabled={busy} onClick={() => void assignProject(p.name, "remove")}>
                            Remove
                          </Button>
                        </td>
                      )}
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </ScrollRegion>
        )}
      </Tile>

      <BentoGrid>
        <ContributorsTile contributors={d.contributors} className="md:col-span-6 xl:col-span-12" />
        <TeamRolesTile roles={d.teamRoles} className="md:col-span-6 xl:col-span-12" />
      </BentoGrid>

      {d.canManage && (
        <Tile id="team-danger" title="Delete team" info="Projects inside the team become unassigned. Their repositories and conversations are kept." icon={<Trash aria-hidden />}>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p className="text-muted-foreground max-w-xl text-sm">
              Removing the team removes its member list. Projects stay where they are, unassigned.
            </p>
            <Confirm
              trigger={
                <Button type="button" variant="destructive" size="sm" disabled={busy}>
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
          </div>
        </Tile>
      )}

      {isOperator && (
        <ConnectProductDialog
          open={connectOpen}
          onOpenChange={setConnectOpen}
          connectedProducts={allVisibleProjects}
          defaultTeam={d.slug}
          onCreated={() => {
            void syncAfterMutation()
          }}
        />
      )}
    </div>
  )
}

type OperatorAccess = { data: AccessPage | null; refetch: () => void }

function OperatorAccessLoader({ children }: { children: (access: OperatorAccess) => ReactNode }) {
  const access = usePage<AccessPage>("/api/access", 10000)
  return <>{children({ data: access.data, refetch: access.refetch })}</>
}

function MemberRow({
  m,
  d,
  self,
  busy,
  run,
  tools,
}: {
  m: TeamMemberView
  d: TeamPage
  self: string
  busy: boolean
  run: RunAction
  tools?: ReactNode
}) {
  const slug = encodeURIComponent(d.slug)
  return (
    <li className="grid gap-2 px-3.5 py-3 text-sm">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <Initials label={m.name || m.email} />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="truncate font-medium">{m.name || m.email}</span>
              {m.email === self && <Badge variant="outline">You</Badge>}
              {m.operator && (
                <Badge variant="secondary" className="gap-1">
                  <ShieldCheck className="size-3" aria-hidden /> Operator
                </Badge>
              )}
            </div>
            <div className="text-muted-foreground flex flex-wrap gap-x-2 text-xs">
              {m.name && <span className="truncate">{m.email}</span>}
              {m.handle && <span className="font-mono">@{m.handle}</span>}
            </div>
          </div>
        </div>
        {d.canManage ? (
          <div className="flex items-center gap-2">
            <Select
              value={m.role}
              onValueChange={(val) => val && val !== m.role && void run(`/api/t/${slug}/members/role`, { email: m.email, role: String(val) })}
              items={teamRoleOptions}
              disabled={busy}
            >
              <SelectTrigger aria-label={`Role for ${m.email}`} className="h-8 w-28 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {teamRoleOptions.map((r) => (
                  <SelectItem key={r.value} value={r.value}>
                    <span className="grid">
                      <span>{r.label}</span>
                      <span className="text-muted-foreground text-xs">{r.hint}</span>
                    </span>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <Confirm
              trigger={
                <Button type="button" variant="ghost" size="icon-xs" aria-label={`Remove ${m.email}`} disabled={busy}>
                  <UserMinus aria-hidden />
                </Button>
              }
              title={`Remove ${m.name || m.email} from ${d.name}?`}
              description="They lose the access this team gave them to its projects. Their account stays."
              confirmLabel="Remove member"
              destructive
              onConfirm={() => run(`/api/t/${slug}/members/remove`, { email: m.email })}
            />
          </div>
        ) : (
          <Badge variant="outline" className="capitalize">
            {m.role}
          </Badge>
        )}
      </div>
      {tools}
    </li>
  )
}

function PeopleTab({ d, access, syncAfterMutation }: { d: TeamPage; access: OperatorAccess | null; syncAfterMutation: () => Promise<void> }) {
  const self = useApp((s) => (s.session?.signedIn ? s.session.email : ""))
  const isOperator = useApp((s) => (s.session?.signedIn ? s.session.operator : false))
  const accessRefetch = access?.refetch
  const refetchAll = useCallback(() => {
    void syncAfterMutation()
    accessRefetch?.()
  }, [syncAfterMutation, accessRefetch])
  const { pending: acting, run } = useActions(refetchAll)

  const [inviteEmail, setInviteEmail] = useState("")
  const [inviteRole, setInviteRole] = useState<TeamRole>("member")
  const [inviting, setInviting] = useState(false)
  const [inviteLink, setInviteLink] = useState<string | null>(null)
  const busy = acting || inviting

  const invite = async (e: FormEvent) => {
    e.preventDefault()
    if (!inviteEmail.trim()) return
    setInviting(true)
    try {
      const res = await api.post<{ notice?: string; inviteLink?: string }>(`/api/t/${encodeURIComponent(d.slug)}/members/invite`, {
        email: inviteEmail.trim(),
        role: inviteRole,
      })
      toast.success(res.notice ?? "Invited.")
      setInviteEmail("")
      setInviteLink(res.inviteLink ?? null)
      refetchAll()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not invite that person.")
    } finally {
      setInviting(false)
    }
  }

  const active = d.members.filter((m) => !m.pending)
  const invited = d.members.filter((m) => m.pending)
  const ownerCount = active.filter((m) => m.role === "owner").length
  const contacts: KnownContact[] = d.knownContacts ?? []
  const accessUsers = new Map((access?.data?.users ?? []).map((u) => [u.email, u]))
  const waiting = access?.data?.pending ?? []
  const slug = encodeURIComponent(d.slug)

  return (
    <div className="space-y-5">
      {isOperator && waiting.length > 0 && (
        <Tile
          id="team-waiting"
          title={`Waiting for access (${waiting.length})`}
          icon={<Hourglass aria-hidden />}
          info="People who asked for access on the sign-in page. Ask each person for the code on their screen and approve only when it matches. Approved people can then be invited to this team."
          action={
            <Confirm
              trigger={
                <Button variant="outline" size="xs" className="text-danger" disabled={busy}>
                  <X aria-hidden /> Deny all
                </Button>
              }
              title={`Deny all ${waiting.length} waiting?`}
              description="Every waiting request is removed. People can ask again from the sign-in page."
              confirmLabel="Deny all"
              destructive
              onConfirm={() => run("/api/access/deny-all", undefined, "Nobody who was waiting is let in.")}
            />
          }
        >
          <WaitingForAccess people={waiting} pending={busy} run={run} onApproved={setInviteEmail} />
        </Tile>
      )}

      {d.canManage && (
        <Tile
          id="team-invite"
          title="Invite people"
          icon={<UserPlus aria-hidden />}
          info="Invite by email address or by the @handle someone chose in their settings. Owners and Members get Editor access to every project in this team; Viewers can read."
        >
          <form onSubmit={(e) => void invite(e)} className="grid gap-3">
            <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_auto_auto]">
              <div className="grid gap-1.5">
                <Label htmlFor="team-invite-email" className="sr-only">
                  Email or @handle
                </Label>
                <EmailCombobox
                  id="team-invite-email"
                  value={inviteEmail}
                  onChange={setInviteEmail}
                  contacts={contacts}
                  placeholder="teammate@example.com or @handle"
                  disabled={busy}
                  allowHandle
                  required
                />
              </div>
              <Select<TeamRole> value={inviteRole} onValueChange={(v) => v && setInviteRole(v)} items={teamRoleOptions} disabled={busy}>
                <SelectTrigger aria-label="Role for the invited person" className="h-9 w-full text-xs sm:w-32">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {teamRoleOptions.map((r) => (
                    <SelectItem key={r.value} value={r.value}>
                      <span className="grid">
                        <span>{r.label}</span>
                        <span className="text-muted-foreground text-xs">{r.hint}</span>
                      </span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Button type="submit" size="sm" disabled={busy || !inviteEmail.trim()}>
                <UserPlus aria-hidden /> Invite
              </Button>
            </div>
            {!d.mail && !isOperator && (
              <p className="text-muted-foreground text-xs">
                This factory does not send mail, so you can add people who already have an account. Ask an Operator to create accounts for new addresses.
              </p>
            )}
            {inviteLink && (
              <div className="bg-muted/40 flex items-center gap-2 rounded border p-2 text-xs">
                <span className="min-w-0 flex-1 font-mono break-all">{inviteLink}</span>
                <CopyButton text={inviteLink} label="invite link" />
              </div>
            )}
          </form>
        </Tile>
      )}

      {invited.length > 0 && (
        <Tile
          id="team-invites"
          title={`Pending invites (${invited.length})`}
          icon={<Hourglass aria-hidden />}
          info="People who were invited and have not signed in yet. Revoking an invite removes them from the team and cancels the link."
        >
          <ul className="divide-y rounded-lg border" aria-label="Pending invites">
            {invited.map((m) => (
              <li key={m.email} className="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 text-sm">
                <div className="min-w-0">
                  <div className="truncate font-medium">{m.email}</div>
                  <div className="text-muted-foreground text-xs" title={m.pending ? formatTime(m.pending.created) : undefined}>
                    Invited as {m.role}
                    {m.pending && ` by ${m.pending.by} ${formatAgo(m.pending.created)}`}
                  </div>
                </div>
                {d.canManage && (
                  <Confirm
                    trigger={
                      <Button type="button" variant="outline" size="xs" disabled={busy}>
                        Revoke invite
                      </Button>
                    }
                    title={`Revoke the invite for ${m.email}?`}
                    description="They are removed from this team and the sign-in link stops working."
                    confirmLabel="Revoke"
                    destructive
                    onConfirm={() => run(`/api/t/${slug}/invites/revoke`, { email: m.email })}
                  />
                )}
              </li>
            ))}
          </ul>
        </Tile>
      )}

      <Tile
        id="team-members"
        title={`Members (${active.length})`}
        icon={<UsersThree aria-hidden />}
        info="Owners manage the team and its people. Members build and answer in every team project. Viewers read. A team always keeps at least one owner."
      >
        <ul className="divide-y rounded-lg border" aria-label="Team members">
          {active.map((m) => {
            const au = accessUsers.get(m.email)
            const tools =
              isOperator && au ? (
                <div className="flex flex-wrap items-center gap-2 pl-11">
                  <TailscaleDialog email={m.email} current={au.tailscale} contacts={contacts} pending={busy} run={run} />
                  <ResetPasswordDialog email={m.email} hasPassword={au.hasPassword} pending={busy} run={run} />
                  {m.email !== self && (
                    <>
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={busy}
                        onClick={() =>
                          void run(
                            "/api/access/operator",
                            { email: m.email, operator: au.operator ? "0" : "1" },
                            au.operator ? `${m.email} is now a Member.` : `${m.email} is now an Operator.`,
                          )
                        }
                      >
                        {au.operator ? <ShieldSlash aria-hidden /> : <ShieldCheck aria-hidden />}
                        {au.operator ? "Make Member" : "Make Operator"}
                      </Button>
                      <Confirm
                        trigger={
                          <Button variant="outline" size="sm" disabled={busy}>
                            <ArrowsLeftRight aria-hidden /> Hand over my Operator role
                          </Button>
                        }
                        title={`Hand over your Operator role to ${m.email}?`}
                        description="They become the Operator. You keep your account but lose the Operator rights."
                        confirmLabel="Hand over"
                        destructive
                        onConfirm={() =>
                          run("/api/access/transfer", { email: m.email }, "The Operator role is handed over.").then((ok) => {
                            if (ok) void refreshProducts()
                            return ok
                          })
                        }
                      />
                    </>
                  )}
                </div>
              ) : undefined
            return <MemberRow key={m.email} m={m} d={d} self={self} busy={busy} run={run} tools={tools} />
          })}
        </ul>
        {d.canManage && ownerCount <= 1 && active.length > 1 && (
          <p className="text-muted-foreground text-xs">This team has one owner. Make someone else an owner before that person can leave or step down.</p>
        )}
      </Tile>
    </div>
  )
}

export function TeamDetailPageView() {
  const { team = "" } = useParams()
  const { pathname } = useLocation()
  const tab: TeamTab = pathname.replace(/\/+$/, "").endsWith("/people") ? "people" : "overview"
  const page = usePage<TeamPage>(`/api/t/${encodeURIComponent(team)}`, 8000)
  const isOperator = useApp((s) => (s.session?.signedIn ? s.session.operator : false))
  const refetch = page.refetch

  const syncAfterMutation = useCallback(async () => {
    await Promise.all([fetchHome().catch(() => undefined), refreshProducts()])
    refetch()
  }, [refetch])

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <div className="space-y-1">
            <PageHeader
              title={d.name}
              description={d.description || `Team ${d.slug} · ${formatNumber(d.products.length)} project(s) · ${formatNumber(d.members.length)} member(s)`}
              actions={
                <>
                  <Badge variant="outline" className="font-mono text-xs">
                    {d.slug}
                  </Badge>
                  <Badge variant="secondary" className="capitalize">
                    {d.role}
                  </Badge>
                </>
              }
            />
            <TeamTabs slug={d.slug} active={tab} people={d.members.length} />
            {tab === "overview" ? (
              <OverviewTab key={d.slug} d={d} syncAfterMutation={syncAfterMutation} />
            ) : isOperator ? (
              <OperatorAccessLoader>{(access) => <PeopleTab d={d} access={access} syncAfterMutation={syncAfterMutation} />}</OperatorAccessLoader>
            ) : (
              <PeopleTab d={d} access={null} syncAfterMutation={syncAfterMutation} />
            )}
          </div>
        )}
      </Loaded>
    </PageBody>
  )
}
