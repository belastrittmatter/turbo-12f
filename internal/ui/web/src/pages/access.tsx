import { ArrowsLeftRight, Folder, Key, LinkSimple, ShieldCheck, ShieldSlash, UserCheck, UserMinus, UserPlus, UsersThree, WarningCircle, X } from "@phosphor-icons/react"
import { useMemo, useState } from "react"
import { Link } from "react-router"

import type { AccessPage, KnownContact, Level } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { EmailCombobox, TailscaleCombobox } from "@/components/contact-combobox"
import { Loaded, PageBody, PageHeader, PageSkeleton, Section } from "@/components/page"
import { ScrollRegion } from "@/components/scroll-region"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/optics/table"
import { Chips, SearchInput } from "@/components/ui-kit"
import { formatAgo, formatTime, matches } from "@/lib/format"
import { refreshProducts } from "@/lib/products"
import { useApp } from "@/lib/store"
import { useActions, type RunAction } from "@/lib/use-actions"
import { usePage } from "@/lib/use-page"

const levels: { value: Level; label: string }[] = [
  { value: "viewer", label: "Viewer: reads" },
  { value: "editor", label: "Editor: also opens conversations and answers" },
]

function Invite({
  products,
  contacts,
  users,
  pending,
  run,
  email,
  onEmailChange,
  defaultProduct,
}: {
  products: string[]
  contacts: KnownContact[]
  users: AccessPage["users"]
  pending: boolean
  run: RunAction
  email: string
  onEmailChange: (email: string) => void
  defaultProduct?: string
}) {
  const [product, setProduct] = useState(defaultProduct ?? "")
  const [level, setLevel] = useState<Level>("viewer")
  const [password, setPassword] = useState("")
  const [tailscale, setTailscale] = useState("")
  const [productError, setProductError] = useState("")

  const hasProducts = products.length > 0
  const selectedProduct = products.includes(product) ? product : ""
  const productItems = products.map((p) => ({ value: p, label: p }))
  const describedBy = !hasProducts ? "invite-product-help" : productError ? "invite-product-error" : undefined

  const matchedUser = useMemo(() => {
    const clean = email.trim().toLowerCase()
    if (!clean) return undefined
    return users.find((u) => u.email.toLowerCase() === clean)
  }, [email, users])

  return (
    <Card className="p-5">
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (!hasProducts || !selectedProduct) {
            setProductError("Select a product.")
            return
          }
          setProductError("")
          const form: Record<string, string> = { email: email.trim(), product: selectedProduct, level }
          if (password) form.password = password
          if (tailscale.trim()) form.tailscale = tailscale.trim()
          void run("/api/access/invite", form, "Invited.").then((ok) => {
            if (ok) {
              onEmailChange("")
              setPassword("")
              setTailscale("")
              setProductError("")
            }
          })
        }}
      >
        <div className="grid gap-3 md:grid-cols-[minmax(0,1.4fr)_minmax(0,1.1fr)_minmax(0,1.5fr)]">
          <div className="grid min-w-0 gap-1.5">
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor="invite-email">Email</Label>
              {matchedUser && (
                <Badge variant="outline" className="h-4 px-1.5 text-[0.625rem]">
                  {matchedUser.operator ? "Operator" : "Existing account"}
                </Badge>
              )}
            </div>
            <EmailCombobox
              id="invite-email"
              value={email}
              onChange={onEmailChange}
              contacts={contacts}
              onSelectContact={(c) => {
                if (c.tailscale && !tailscale.trim()) {
                  setTailscale(c.tailscale)
                }
              }}
              disabled={pending}
              required
            />
          </div>
          <div className="grid min-w-0 gap-1.5">
            <Label htmlFor="invite-product" id="invite-product-label">Product</Label>
            <Select
              value={selectedProduct}
              onValueChange={(v) => {
                setProduct(v ?? "")
                setProductError("")
              }}
              items={productItems}
              disabled={pending || !hasProducts}
            >
              <SelectTrigger
                id="invite-product"
                aria-labelledby="invite-product-label"
                aria-invalid={productError ? true : undefined}
                aria-describedby={describedBy}
                title={selectedProduct || undefined}
                className="h-9 w-full min-w-0 font-mono text-sm"
              >
                <SelectValue placeholder={hasProducts ? "Select a product" : "No products yet"} className="block min-w-0 truncate" />
              </SelectTrigger>
              <SelectContent className="max-h-[min(18rem,var(--available-height))]">
                {productItems.map((p) => (
                  <SelectItem key={p.value} value={p.value} className="font-mono" title={p.label}>
                    <span className="truncate">{p.label}</span>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid min-w-0 gap-1.5">
            <Label id="invite-level-label">Level</Label>
            <Select<Level> value={level} onValueChange={(v) => v && setLevel(v)} items={levels}>
              <SelectTrigger
                aria-labelledby="invite-level-label"
                title={levels.find((l) => l.value === level)?.label}
                className="h-9 w-full min-w-0 text-sm"
              >
                <SelectValue className="block min-w-0 truncate" />
              </SelectTrigger>
              <SelectContent>
                {levels.map((l) => (
                  <SelectItem key={l.value} value={l.value} title={l.label}>
                    <span className="truncate">{l.label}</span>
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>

        <div className="grid gap-3 md:grid-cols-[minmax(0,1.2fr)_minmax(0,1fr)_auto] md:items-end">
          <div className="grid min-w-0 gap-1.5">
            <Label htmlFor="invite-tailscale">Tailscale login (optional)</Label>
            <TailscaleCombobox
              id="invite-tailscale"
              value={tailscale}
              onChange={setTailscale}
              contacts={contacts}
              disabled={pending}
            />
          </div>
          <div className="grid min-w-0 gap-1.5">
            <Label htmlFor="invite-password">Password (optional)</Label>
            <Input
              id="invite-password"
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              minLength={password.length === 0 ? undefined : 8}
              placeholder="8+ chars"
              autoComplete="new-password"
              className="h-9 text-sm"
            />
          </div>
          <Button type="submit" size="lg" className="h-9 md:justify-self-end" disabled={pending || !hasProducts}>
            <UserPlus aria-hidden /> Invite
          </Button>
        </div>

        {!hasProducts && (
          <p id="invite-product-help" className="text-muted-foreground text-xs">
            Create a product from New Conversation first before inviting someone.
          </p>
        )}
        {hasProducts && productError && (
          <p id="invite-product-error" role="alert" className="text-danger text-xs">
            {productError}
          </p>
        )}
      </form>
    </Card>
  )
}

function Asking({ people, pending, run, onApproved }: { people: AccessPage["pending"]; pending: boolean; run: RunAction; onApproved: (email: string) => void }) {
  const approve = (p: AccessPage["pending"][number]) =>
    run("/api/access/approve", { email: p.email, code: p.code }, `${p.email} can come in now.`).then((ok) => {
      if (ok) onApproved(p.email)
      return ok
    })
  return (
    <Card className="gap-0 overflow-hidden py-0">
      <ScrollRegion label="People waiting for access">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Email</TableHead>
              <TableHead>Check code</TableHead>
              <TableHead>Asked</TableHead>
              <TableHead className="text-right">
                <span className="sr-only">Actions</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {people.map((p) => (
              <TableRow key={p.email}>
                <TableCell>
                  <div>{p.email}</div>
                  {p.tailscale && <div className="text-muted-foreground font-mono text-xs">Tailscale: {p.tailscale} (auto-links on approval)</div>}
                  {p.existing && (
                    <p className="text-danger mt-1 flex items-center gap-1 text-xs">
                      <WarningCircle weight="fill" aria-hidden />
                      Already has an account. Approving signs them in as this person, {p.operator ? "an Operator" : "a Member"}.
                    </p>
                  )}
                </TableCell>
                <TableCell>
                  <span className="font-mono text-base font-semibold tracking-[0.2em]">{p.code}</span>
                </TableCell>
                <TableCell className="text-muted-foreground" title={formatTime(p.created)}>
                  {formatAgo(p.created)}
                </TableCell>
                <TableCell>
                  <div className="flex justify-end gap-2">
                    {p.operator ? (
                      <Confirm
                        trigger={
                          <Button size="sm" disabled={pending}>
                            <UserCheck aria-hidden /> Approve
                          </Button>
                        }
                        title={`Sign this session in as ${p.email}, an Operator?`}
                        description="This address already belongs to an Operator. Whoever has this session gets full control of the factory. Approve only if you checked the code with that person directly."
                        confirmLabel="Approve as Operator"
                        destructive
                        onConfirm={() => approve(p)}
                      />
                    ) : (
                      <Button size="sm" disabled={pending} onClick={() => void approve(p)}>
                        <UserCheck aria-hidden /> Approve
                      </Button>
                    )}
                    <Confirm
                      trigger={
                        <Button variant="outline" size="sm" className="text-danger" disabled={pending}>
                          <X aria-hidden /> Deny
                        </Button>
                      }
                      title={`Deny ${p.email}?`}
                      description="Their request is removed. They can ask again from the sign-in page."
                      confirmLabel="Deny"
                      destructive
                      onConfirm={() => run("/api/access/deny", { email: p.email }, `${p.email} is not let in.`)}
                    />
                  </div>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </ScrollRegion>
    </Card>
  )
}

function Team({ team, pending, run }: { team: AccessPage["teams"][number]; pending: boolean; run: RunAction }) {
  return (
    <Card className="gap-0 overflow-hidden py-0">
      <div className="flex items-center justify-between border-b px-5 py-3">
        <Link to={`/p/${encodeURIComponent(team.product)}/settings?tab=access`} className="flex items-center gap-2 font-mono text-sm font-semibold hover:underline">
          <Folder className="text-muted-foreground size-4" aria-hidden />
          {team.product}
        </Link>
        <span className="text-muted-foreground text-xs">
          {team.members.length} {team.members.length === 1 ? "member" : "members"}
        </span>
      </div>
      <ScrollRegion label="Team members">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Email</TableHead>
              <TableHead>Level</TableHead>
              <TableHead className="text-right">
                <span className="sr-only">Actions</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {team.members.map((m) => {
              const other: Level = m.level === "viewer" ? "editor" : "viewer"
              return (
                <TableRow key={m.email}>
                  <TableCell>{m.email}</TableCell>
                  <TableCell>
                    <Badge variant={m.level === "editor" ? "default" : "secondary"} className="capitalize">
                      {m.level}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <div className="flex justify-end gap-2">
                      <Button
                        variant="outline"
                        size="sm"
                        disabled={pending}
                        onClick={() => void run("/api/access/level", { email: m.email, product: team.product, level: other }, `${m.email} is now ${other === "editor" ? "an Editor" : "a Viewer"}.`)}
                      >
                        Make {other === "editor" ? "Editor" : "Viewer"}
                      </Button>
                      <Confirm
                        trigger={
                          <Button variant="outline" size="sm" className="text-danger" disabled={pending}>
                            <UserMinus aria-hidden /> Remove
                          </Button>
                        }
                        title={`Remove ${m.email}?`}
                        description={`They lose all access to ${team.product}.`}
                        confirmLabel="Remove member"
                        destructive
                        onConfirm={() => run("/api/access/level", { email: m.email, product: team.product, level: "" }, `${m.email} is removed from ${team.product}.`)}
                      />
                    </div>
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      </ScrollRegion>
    </Card>
  )
}

function TailscaleDialog({
  email,
  current,
  contacts,
  pending,
  run,
}: {
  email: string
  current?: string
  contacts: KnownContact[]
  pending: boolean
  run: RunAction
}) {
  const [open, setOpen] = useState(false)
  const [login, setLogin] = useState(current ?? "")
  const submit = async () => {
    const clean = login.trim()
    const notice = clean ? `Tailscale login linked for ${email}.` : `Tailscale login cleared for ${email}.`
    const ok = await run("/api/access/tailscale", { email, login: clean }, notice)
    if (ok) setOpen(false)
  }
  return (
    <>
      <Button
        variant="outline"
        size="sm"
        disabled={pending}
        onClick={() => {
          setLogin(current ?? "")
          setOpen(true)
        }}
      >
        <LinkSimple aria-hidden />
        {current ? "Edit Tailscale" : "Link Tailscale"}
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogPopup containerClassName="gap-5 pb-0">
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void submit()
            }}
            className="grid gap-4"
          >
            <DialogHeader>
              <DialogTitle>{current ? "Edit Tailscale login" : "Link Tailscale login"} for {email}</DialogTitle>
              <DialogDescription>
                They will sign in automatically over Tailscale Serve when their Tailscale-User-Login matches. Leave empty to unlink.
              </DialogDescription>
            </DialogHeader>
            <div className="grid gap-1.5">
              <Label htmlFor={`ts-${email}`}>Tailscale login</Label>
              <TailscaleCombobox id={`ts-${email}`} value={login} onChange={setLogin} contacts={contacts} disabled={pending} />
            </div>
            <DialogFooter>
              <DialogClose render={<Button type="button" variant="outline" />}>Cancel</DialogClose>
              <Button type="submit" disabled={pending}>Save</Button>
            </DialogFooter>
          </form>
        </DialogPopup>
      </Dialog>
    </>
  )
}

function ResetPasswordDialog({ email, hasPassword, pending, run }: { email: string; hasPassword: boolean; pending: boolean; run: RunAction }) {
  const [open, setOpen] = useState(false)
  const [password, setPassword] = useState("")
  const handleOpenChange = (next: boolean) => {
    setOpen(next)
    if (!next) setPassword("")
  }
  const submit = async () => {
    const ok = await run("/api/access/password", { email, password }, `Password updated for ${email}.`)
    if (ok) handleOpenChange(false)
  }
  return (
    <>
      <Button variant="outline" size="sm" disabled={pending} onClick={() => setOpen(true)}>
        <Key aria-hidden />
        {hasPassword ? "Reset password" : "Set password"}
      </Button>
      <Dialog open={open} onOpenChange={handleOpenChange}>
        <DialogPopup containerClassName="gap-5 pb-0">
          <form
            onSubmit={(e) => {
              e.preventDefault()
              void submit()
            }}
            className="grid gap-4"
          >
            <DialogHeader>
              <DialogTitle>{hasPassword ? "Reset" : "Set"} password for {email}</DialogTitle>
              <DialogDescription>They can sign in right away with this email and password.</DialogDescription>
            </DialogHeader>
            <div className="grid gap-1.5">
              <Label htmlFor={`pw-${email}`}>New password (8+ characters)</Label>
              <Input
                id={`pw-${email}`}
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                required
                minLength={8}
                placeholder="At least 8 characters"
                autoComplete="new-password"
              />
            </div>
            <DialogFooter>
              <DialogClose render={<Button type="button" variant="outline" />}>Cancel</DialogClose>
              <Button type="submit" disabled={pending}>Save password</Button>
            </DialogFooter>
          </form>
        </DialogPopup>
      </Dialog>
    </>
  )
}

type DirectoryView = "people" | "projects"

export function AccessPageView() {
  const page = usePage<AccessPage>("/api/access")
  const { pending, run } = useActions(page.refetch)
  const self = useApp((s) => (s.session?.signedIn ? s.session.email : ""))
  const [inviteEmail, setInviteEmail] = useState("")
  const [view, setView] = useState<DirectoryView>("people")
  const [query, setQuery] = useState("")

  return (
    <PageBody>
      <PageHeader title="People and teams" description="Who can see and change each project, and who runs the factory." />
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const contacts: KnownContact[] = d.knownContacts && d.knownContacts.length > 0
            ? d.knownContacts
            : d.users.map((u) => ({ email: u.email, tailscale: u.tailscale, operator: u.operator, source: "account" }))

          const membershipsByEmail = new Map<string, { product: string; level: Level }[]>()
          for (const team of d.teams) {
            for (const m of team.members) {
              const key = m.email.toLowerCase()
              const list = membershipsByEmail.get(key) ?? []
              list.push({ product: team.product, level: m.level })
              membershipsByEmail.set(key, list)
            }
          }

          const operatorsCount = d.users.filter((u) => u.operator).length
          const filteredUsers = d.users.filter((u) => {
            const memberships = membershipsByEmail.get(u.email.toLowerCase()) ?? []
            return matches(query, u.email, u.tailscale ?? "", u.operator ? "operator" : "member", ...memberships.map((m) => m.product))
          })
          const filteredTeams = d.teams.filter((t) =>
            matches(query, t.product, ...t.members.map((m) => m.email)),
          )

          return (
            <div className="space-y-8">
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                <div className="bg-card rounded-xl border p-3.5 shadow-xs">
                  <p className="text-muted-foreground text-xs">People</p>
                  <p className="mt-1 text-2xl font-semibold tabular-nums">{d.users.length}</p>
                </div>
                <div className="bg-card rounded-xl border p-3.5 shadow-xs">
                  <p className="text-muted-foreground text-xs">Waiting approval</p>
                  <p className="mt-1 text-2xl font-semibold tabular-nums">{d.pending.length}</p>
                </div>
                <div className="bg-card rounded-xl border p-3.5 shadow-xs">
                  <p className="text-muted-foreground text-xs">Project teams</p>
                  <p className="mt-1 text-2xl font-semibold tabular-nums">{d.teams.length}</p>
                </div>
                <div className="bg-card rounded-xl border p-3.5 shadow-xs">
                  <p className="text-muted-foreground text-xs">Operators</p>
                  <p className="mt-1 text-2xl font-semibold tabular-nums">{operatorsCount}</p>
                </div>
              </div>

              {d.pending.length > 0 && (
                <Section
                  title="Waiting for access"
                  info="People who asked for access on the sign-in page. Approving a new person signs them in as a Member; give them a product below. Approving someone who already has an account signs them in as that account."
                  description="Ask each person for the code on their screen. Approve only when it matches the code here."
                  action={
                    <Confirm
                      trigger={
                        <Button variant="outline" size="sm" className="text-danger" disabled={pending}>
                          <X aria-hidden /> Deny all
                        </Button>
                      }
                      title={`Deny all ${d.pending.length} waiting?`}
                      description="Every waiting request is removed. People can ask again from the sign-in page."
                      confirmLabel="Deny all"
                      destructive
                      onConfirm={() => run("/api/access/deny-all", undefined, "Nobody who was waiting is let in.")}
                    />
                  }
                >
                  <Asking people={d.pending} pending={pending} run={run} onApproved={setInviteEmail} />
                </Section>
              )}

              <Section
                title="Invite someone to a product"
                info="Pick an existing collaborator or enter a new email and optional Tailscale login. Viewers can read; Editors can also open conversations and answer."
              >
                <Invite
                  products={d.products}
                  contacts={contacts}
                  users={d.users}
                  email={inviteEmail}
                  onEmailChange={setInviteEmail}
                  pending={pending}
                  run={run}
                />
              </Section>

              <Section
                title="Directory"
                info="Switch between People and By project to manage global roles, Tailscale logins, passwords, and project access."
                action={
                  <div className="flex flex-wrap items-center gap-2">
                    <Chips<DirectoryView>
                      label="Directory view"
                      value={view}
                      onChange={setView}
                      options={[
                        { value: "people", label: "People", count: d.users.length },
                        { value: "projects", label: "By project", count: d.teams.length },
                      ]}
                    />
                  </div>
                }
              >
                <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
                  <SearchInput
                    value={query}
                    onChange={setQuery}
                    placeholder={view === "people" ? "Search people, Tailscale handle, or project..." : "Search projects or members..."}
                    label="Filter directory"
                    className="w-full max-w-sm"
                  />
                </div>

                {view === "people" ? (
                  <Card className="gap-0 overflow-hidden py-0">
                    <ScrollRegion label="People">
                      <Table>
                        <TableHeader>
                          <TableRow>
                            <TableHead>Person</TableHead>
                            <TableHead>Role & sign-in</TableHead>
                            <TableHead>Project access</TableHead>
                            <TableHead className="text-right">
                              <span className="sr-only">Actions</span>
                            </TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {filteredUsers.map((u) => {
                            const memberships = membershipsByEmail.get(u.email.toLowerCase()) ?? []
                            return (
                              <TableRow key={u.email}>
                                <TableCell>
                                  <div className="font-medium">{u.email}</div>
                                  {u.tailscale && <div className="text-muted-foreground font-mono text-xs">Tailscale: {u.tailscale}</div>}
                                </TableCell>
                                <TableCell>
                                  <div className="flex flex-wrap items-center gap-1.5">
                                    <Badge variant={u.operator ? "default" : "secondary"}>{u.operator ? "Operator" : "Member"}</Badge>
                                    <Badge variant={u.hasPassword ? "outline" : "secondary"}>{u.hasPassword ? "Password set" : "No password"}</Badge>
                                  </div>
                                </TableCell>
                                <TableCell>
                                  {u.operator ? (
                                    <span className="text-muted-foreground text-xs">All projects (Operator)</span>
                                  ) : memberships.length > 0 ? (
                                    <div className="flex flex-wrap items-center gap-1.5">
                                      {memberships.map((m) => (
                                        <span key={m.product} className="bg-muted/50 inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-xs">
                                          <Link to={`/p/${encodeURIComponent(m.product)}/settings?tab=access`} className="font-mono hover:underline">
                                            {m.product}
                                          </Link>
                                          <span className="text-muted-foreground capitalize">· {m.level}</span>
                                        </span>
                                      ))}
                                    </div>
                                  ) : (
                                    <div className="flex items-center gap-2">
                                      <span className="text-muted-foreground text-xs">No projects yet</span>
                                      {d.products.length > 0 && (
                                        <Button
                                          type="button"
                                          variant="ghost"
                                          size="xs"
                                          onClick={() => setInviteEmail(u.email)}
                                        >
                                          + Assign
                                        </Button>
                                      )}
                                    </div>
                                  )}
                                </TableCell>
                                <TableCell>
                                  <div className="flex flex-wrap justify-end gap-2">
                                    <TailscaleDialog email={u.email} current={u.tailscale} contacts={contacts} pending={pending} run={run} />
                                    <ResetPasswordDialog email={u.email} hasPassword={u.hasPassword} pending={pending} run={run} />
                                    {u.email !== self && (
                                      <>
                                        <Button
                                          variant="outline"
                                          size="sm"
                                          disabled={pending}
                                          onClick={() => void run("/api/access/operator", { email: u.email, operator: u.operator ? "0" : "1" }, u.operator ? `${u.email} is now a Member.` : `${u.email} is now an Operator.`)}
                                        >
                                          {u.operator ? <ShieldSlash aria-hidden /> : <ShieldCheck aria-hidden />}
                                          {u.operator ? "Make Member" : "Make Operator"}
                                        </Button>
                                        <Confirm
                                          trigger={
                                            <Button variant="outline" size="sm" disabled={pending}>
                                              <ArrowsLeftRight aria-hidden /> Hand over my Operator role
                                            </Button>
                                          }
                                          title={`Hand over your Operator role to ${u.email}?`}
                                          description="They become the Operator. You keep your account but lose the Operator rights."
                                          confirmLabel="Hand over"
                                          destructive
                                          onConfirm={() =>
                                            run("/api/access/transfer", { email: u.email }, "The Operator role is handed over.").then((ok) => {
                                              if (ok) void refreshProducts()
                                              return ok
                                            })
                                          }
                                        />
                                      </>
                                    )}
                                  </div>
                                </TableCell>
                              </TableRow>
                            )
                          })}
                          {filteredUsers.length === 0 && (
                            <TableRow>
                              <TableCell colSpan={4} className="text-muted-foreground py-8 text-center text-sm">
                                No matching people.
                              </TableCell>
                            </TableRow>
                          )}
                        </TableBody>
                      </Table>
                    </ScrollRegion>
                  </Card>
                ) : filteredTeams.length > 0 ? (
                  <div className="grid gap-5 xl:grid-cols-2">
                    {filteredTeams.map((t) => (
                      <Team key={t.product} team={t} pending={pending} run={run} />
                    ))}
                  </div>
                ) : (
                  <Empty className="border">
                    <EmptyHeader>
                      <EmptyMedia variant="icon">
                        <UsersThree />
                      </EmptyMedia>
                      <EmptyTitle>{d.teams.length === 0 ? "No teams yet" : "No matching project teams"}</EmptyTitle>
                      <EmptyDescription>
                        {d.teams.length === 0 ? "Inviting someone to a product makes its team." : "Clear the search filter to see all teams."}
                      </EmptyDescription>
                    </EmptyHeader>
                  </Empty>
                )}
              </Section>
            </div>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
