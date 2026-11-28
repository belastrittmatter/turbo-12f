import {
  ArrowRight,
  Buildings,
  FolderPlus,
  GearSix,
  GithubLogo,
  LinkSimple,
  Plus,
  Trash,
  UserMinus,
  UserPlus,
  UsersThree,
  WarningCircle,
} from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"
import { Link, useNavigate, useParams } from "react-router"

import { api } from "@/api/client"
import type { TeamPage, TeamRole, TeamsPage } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { ConnectProductDialog } from "@/components/connect-product-dialog"
import { EmailCombobox } from "@/components/contact-combobox"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { toast } from "@/components/optics/sonner"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { ScrollRegion } from "@/components/scroll-region"
import { ContributorsTile, TeamRolesTile } from "@/components/team-metrics"
import { BentoGrid, Meter, StatTile, Tile } from "@/components/ui-kit"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import { fetchHome } from "@/lib/home"
import { refreshProducts } from "@/lib/products"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"

const teamRoleOptions: { value: TeamRole; label: string }[] = [
  { value: "owner", label: "Owner: manages team, people & all products" },
  { value: "member", label: "Member: builds, edits & runs conversations across team products" },
  { value: "viewer", label: "Viewer: reads all team products and conversations" },
]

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
            <DialogDescription>
              Group products (repositories) under a Vercel-style team to manage shared members, permissions, and delivery metrics.
            </DialogDescription>
          </DialogHeader>
          {error && (
            <Alert variant="destructive">
              <WarningCircle aria-hidden />
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          <div className="grid gap-1.5">
            <Label htmlFor="create-team-name">Team name</Label>
            <Input
              id="create-team-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Core Platform"
              disabled={busy}
              required
            />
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

export function TeamsPageView() {
  const navigate = useNavigate()
  const page = usePage<TeamsPage>("/api/teams", 10000)
  const [createOpen, setCreateOpen] = useState(false)

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <div className="space-y-6">
            <PageHeader
              title="Teams"
              description="Organize your products (GitHub repositories) and people into Vercel-style teams with inherited permissions and rolled-up metrics."
              actions={
                d.canCreate && (
                  <Button type="button" size="sm" onClick={() => setCreateOpen(true)}>
                    <Plus aria-hidden /> Create team
                  </Button>
                )
              }
            />

            <CreateTeamDialog
              open={createOpen}
              onOpenChange={setCreateOpen}
              onCreated={(slug) => {
                page.refetch()
                navigate(`/t/${encodeURIComponent(slug)}`)
              }}
            />

            {d.teams.length === 0 ? (
              <Empty className="border">
                <EmptyHeader>
                  <EmptyMedia variant="icon">
                    <Buildings />
                  </EmptyMedia>
                  <EmptyTitle>No teams yet</EmptyTitle>
                  <EmptyDescription>
                    Create a team to group related product repositories and grant shared access to contributors.
                  </EmptyDescription>
                </EmptyHeader>
                {d.canCreate && (
                  <EmptyContent>
                    <Button type="button" onClick={() => setCreateOpen(true)}>
                      <Plus aria-hidden /> Create first team
                    </Button>
                  </EmptyContent>
                )}
              </Empty>
            ) : (
              <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
                {d.teams.map((t) => (
                  <Card key={t.slug} className="hover:border-foreground/30 flex flex-col justify-between gap-4 p-4 transition-colors">
                    <div className="space-y-2">
                      <div className="flex items-start justify-between gap-2">
                        <div className="flex min-w-0 items-center gap-2.5">
                          <span className="bg-primary/10 text-primary border-primary/20 grid size-9 shrink-0 place-items-center rounded-lg border font-mono text-sm font-semibold uppercase">
                            {t.name.slice(0, 1)}
                          </span>
                          <div className="min-w-0">
                            <Link to={`/t/${encodeURIComponent(t.slug)}`} className="block truncate font-semibold hover:underline">
                              {t.name}
                            </Link>
                            <span className="text-muted-foreground block truncate font-mono text-xs">{t.slug}</span>
                          </div>
                        </div>
                        <Badge variant="secondary" className="capitalize">{t.role}</Badge>
                      </div>
                      {t.description && <p className="text-muted-foreground line-clamp-2 text-xs">{t.description}</p>}
                    </div>
                    <div className="space-y-2 border-t pt-3">
                      <div className="text-muted-foreground flex items-center justify-between text-xs tabular-nums">
                        <span>{formatNumber(t.productCount)} product{t.productCount === 1 ? "" : "s"}</span>
                        <span>{formatNumber(t.memberCount)} member{t.memberCount === 1 ? "" : "s"}</span>
                      </div>
                      {t.products.length > 0 && (
                        <div className="flex flex-wrap gap-1">
                          {t.products.slice(0, 4).map((p) => (
                            <Badge key={p} variant="outline" className="font-mono text-[0.625rem]">
                              {p}
                            </Badge>
                          ))}
                          {t.products.length > 4 && (
                            <Badge variant="outline" className="text-[0.625rem]">
                              +{t.products.length - 4}
                            </Badge>
                          )}
                        </div>
                      )}
                      <Button render={<Link to={`/t/${encodeURIComponent(t.slug)}`} />} nativeButton={false} variant="outline" size="xs" className="w-full">
                        Open team <ArrowRight aria-hidden />
                      </Button>
                    </div>
                  </Card>
                ))}
              </div>
            )}

            {d.unassignedProducts.length > 0 && (
              <Tile id="unassigned-products" title="Unassigned products" info="Products not yet grouped into a team. Open any team to add them.">
                <div className="flex flex-wrap gap-2">
                  {d.unassignedProducts.map((p) => (
                    <Badge key={p} variant="outline" render={<Link to={`/p/${encodeURIComponent(p)}`} />} className="font-mono hover:bg-muted">
                      {p}
                    </Badge>
                  ))}
                </div>
              </Tile>
            )}
          </div>
        )}
      </Loaded>
    </PageBody>
  )
}

export function TeamDetailPageView() {
  const { team = "" } = useParams()
  const navigate = useNavigate()
  const page = usePage<TeamPage>(`/api/t/${encodeURIComponent(team)}`, 8000)
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const session = useApp((s) => s.session)
  const isOperator = session?.signedIn ? session.operator : false

  const [connectOpen, setConnectOpen] = useState(false)
  const [selectedProd, setSelectedProd] = useState("")
  const [inviteEmail, setInviteEmail] = useState("")
  const [inviteRole, setInviteRole] = useState<TeamRole>("member")
  const [inviteLink, setInviteLink] = useState<string | null>(null)
  const [editName, setEditName] = useState("")
  const [editDesc, setEditDesc] = useState("")
  const [settingsLoadedFor, setSettingsLoadedFor] = useState("")
  const [busy, setBusy] = useState(false)

  if (page.data && settingsLoadedFor !== page.data.slug) {
    setSettingsLoadedFor(page.data.slug)
    setEditName(page.data.name)
    setEditDesc(page.data.description ?? "")
  }

  const syncAfterMutation = async () => {
    await Promise.all([fetchHome().catch(() => undefined), refreshProducts()])
    page.refetch()
  }

  const assignProduct = async (product: string, action: "add" | "remove") => {
    setBusy(true)
    try {
      const res = await api.post<{ notice?: string }>(`/api/t/${encodeURIComponent(team)}/products`, { product, action })
      toast.success(res.notice ?? "Updated team products.")
      if (action === "add") setSelectedProd("")
      await syncAfterMutation()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not update team product.")
    } finally {
      setBusy(false)
    }
  }

  const inviteMember = async (e: FormEvent) => {
    e.preventDefault()
    if (!inviteEmail.trim()) return
    setBusy(true)
    try {
      const res = await api.post<{ notice?: string; inviteLink?: string }>(`/api/t/${encodeURIComponent(team)}/members/invite`, {
        email: inviteEmail.trim(),
        role: inviteRole,
      })
      toast.success(res.notice ?? "Added team member.")
      setInviteEmail("")
      setInviteLink(res.inviteLink ?? null)
      await syncAfterMutation()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not invite team member.")
    } finally {
      setBusy(false)
    }
  }

  const changeRole = async (email: string, role: string) => {
    setBusy(true)
    try {
      const res = await api.post<{ notice?: string }>(`/api/t/${encodeURIComponent(team)}/members/role`, { email, role })
      toast.success(res.notice ?? "Updated member role.")
      await syncAfterMutation()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not update member role.")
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
      navigate("/teams")
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not delete team.")
      return false
    } finally {
      setBusy(false)
    }
  }

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const allVisibleProducts = d.products.map((p) => p.name).concat(d.availableProducts)
          return (
            <div className="space-y-5">
              <PageHeader
                title={d.name}
                description={d.description || `Team ${d.slug} · ${formatNumber(d.products.length)} product(s) · ${formatNumber(d.members.length)} member(s)`}
                actions={
                  <div className="flex flex-wrap items-center gap-2">
                    <Badge variant="outline" className="font-mono text-xs">{d.slug}</Badge>
                    <Badge variant="secondary" className="capitalize">{d.role}</Badge>
                    <Button type="button" variant="outline" size="sm" onClick={() => setActiveTeam(d.slug)}>
                      Scope sidebar
                    </Button>
                    {isOperator && (
                      <Button type="button" size="sm" onClick={() => setConnectOpen(true)}>
                        <FolderPlus aria-hidden /> Connect product
                      </Button>
                    )}
                  </div>
                }
              />

              <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
                <StatTile compact label="Products" info="Connected repositories assigned to this team." value={d.products.length} />
                <StatTile compact label="Conversations" info="Total factory runs across products in this team." value={d.totalRequests} />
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
                id="team-products"
                title={`Products (${d.products.length})`}
                info="Repositories assigned to this team. Every conversation inside a product counts toward the team's metrics."
                action={
                  d.canManage && d.availableProducts.length > 0 && (
                    <div className="flex items-center gap-2">
                      <Select value={selectedProd} onValueChange={(v) => setSelectedProd(String(v ?? ""))}>
                        <SelectTrigger aria-label="Add existing product" className="h-8 w-44 text-xs">
                          <SelectValue placeholder="Add existing product…" />
                        </SelectTrigger>
                        <SelectContent>
                          {d.availableProducts.map((p) => (
                            <SelectItem key={p} value={p}>
                              {p}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <Button size="xs" disabled={!selectedProd || busy} onClick={() => void assignProduct(selectedProd, "add")}>
                        Add
                      </Button>
                    </div>
                  )
                }
              >
                {d.products.length === 0 ? (
                  <p className="text-muted-foreground text-sm">No products assigned to this team yet.</p>
                ) : (
                  <ScrollRegion label="Team products" className="rounded-lg border">
                    <table className="w-full text-sm tabular-nums">
                      <thead>
                        <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                          <th scope="col" className="px-3.5 py-2 font-medium">Product</th>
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
                                  <Button type="button" variant="ghost" size="xs" disabled={busy} onClick={() => void assignProduct(p.name, "remove")}>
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

              <Tile
                id="team-people"
                title={`People (${d.members.length})`}
                icon={<UsersThree aria-hidden />}
                info="Team Owners and Members inherit Editor access to every product in this team. Team Viewers inherit read access."
              >
                {d.canManage && (
                  <form onSubmit={(e) => void inviteMember(e)} className="grid gap-3 rounded-lg border p-3.5">
                    <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_auto_auto]">
                      <EmailCombobox
                        id="team-invite-email"
                        value={inviteEmail}
                        onChange={setInviteEmail}
                        contacts={d.knownContacts ?? []}
                        disabled={busy}
                        required
                      />
                      <Select<TeamRole> value={inviteRole} onValueChange={(v) => v && setInviteRole(v)} items={teamRoleOptions} disabled={busy}>
                        <SelectTrigger aria-label="Team role" className="h-9 w-full text-xs sm:w-56">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {teamRoleOptions.map((r) => (
                            <SelectItem key={r.value} value={r.value}>
                              {r.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <Button type="submit" size="sm" disabled={busy}>
                        <UserPlus aria-hidden /> Add member
                      </Button>
                    </div>
                    {inviteLink && (
                      <div className="bg-muted/40 flex flex-wrap items-center gap-2 rounded border p-2 text-xs">
                        <LinkSimple className="size-3.5 shrink-0" aria-hidden />
                        <span className="font-mono break-all">{inviteLink}</span>
                      </div>
                    )}
                  </form>
                )}

                <ul className="divide-y rounded-lg border">
                  {d.members.map((m) => (
                    <li key={m.email} className="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 text-sm">
                      <div className="flex min-w-0 items-center gap-2">
                        <span className="truncate font-medium">{m.email}</span>
                        {m.operator && <Badge variant="secondary">Operator</Badge>}
                      </div>
                      {d.canManage ? (
                        <div className="flex items-center gap-2">
                          <Select value={m.role} onValueChange={(val) => val && void changeRole(m.email, String(val))} disabled={busy}>
                            <SelectTrigger aria-label={`Role for ${m.email}`} className="h-8 w-28 text-xs capitalize">
                              <SelectValue />
                            </SelectTrigger>
                            <SelectContent>
                              <SelectItem value="owner">Owner</SelectItem>
                              <SelectItem value="member">Member</SelectItem>
                              <SelectItem value="viewer">Viewer</SelectItem>
                            </SelectContent>
                          </Select>
                          <Button type="button" variant="ghost" size="icon-xs" aria-label={`Remove ${m.email}`} disabled={busy} onClick={() => void changeRole(m.email, "")}>
                            <UserMinus aria-hidden />
                          </Button>
                        </div>
                      ) : (
                        <Badge variant="outline" className="capitalize">{m.role}</Badge>
                      )}
                    </li>
                  ))}
                </ul>
              </Tile>

              <BentoGrid>
                <ContributorsTile contributors={d.contributors} className="md:col-span-6 xl:col-span-12" />
                <TeamRolesTile roles={d.teamRoles} className="md:col-span-6 xl:col-span-12" />
              </BentoGrid>

              {d.canManage && (
                <Tile id="team-settings" title="Team settings" info="Rename, describe, or delete this team workspace." icon={<GearSix aria-hidden />}>
                  <form onSubmit={(e) => void saveSettings(e)} className="grid gap-3 sm:grid-cols-2">
                    <div className="grid gap-1.5">
                      <Label htmlFor="team-edit-name">Team name</Label>
                      <Input id="team-edit-name" value={editName} onChange={(e) => setEditName(e.target.value)} disabled={busy} required />
                    </div>
                    <div className="grid gap-1.5">
                      <Label htmlFor="team-edit-desc">Description</Label>
                      <Input id="team-edit-desc" value={editDesc} onChange={(e) => setEditDesc(e.target.value)} disabled={busy} />
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-2 sm:col-span-2">
                      <Confirm
                        trigger={
                          <Button type="button" variant="destructive" size="sm" disabled={busy}>
                            <Trash aria-hidden /> Delete team
                          </Button>
                        }
                        title={`Delete team ${d.name}?`}
                        description="Products inside this team will become unassigned, but their repositories and conversations will not be deleted."
                        confirmLabel="Delete team"
                        disabled={busy}
                        onConfirm={deleteTeam}
                      />
                      <Button type="submit" size="sm" disabled={busy}>
                        Save team
                      </Button>
                    </div>
                  </form>
                </Tile>
              )}

              {isOperator && (
                <ConnectProductDialog
                  open={connectOpen}
                  onOpenChange={setConnectOpen}
                  connectedProducts={allVisibleProducts}
                  defaultTeam={d.slug}
                  onCreated={() => {
                    void syncAfterMutation()
                  }}
                />
              )}
            </div>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
