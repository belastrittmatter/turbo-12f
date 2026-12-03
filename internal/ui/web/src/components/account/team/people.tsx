import { EnvelopeSimple, UserPlus } from "@phosphor-icons/react"
import { useState, type FormEvent, type ReactNode } from "react"

import { api } from "@/api/client"
import type { KnownContact, TeamInvite, TeamMemberView, TeamPage, TeamRole } from "@/api/types"
import { MemberActions } from "@/components/account/team/member-actions"
import { agoInWords, PersonRow } from "@/components/account/team/person-row"
import { TeamRequests } from "@/components/account/team/requests"
import { PersonAvatar } from "@/components/avatar"
import { PersonLink } from "@/components/person/person-link"
import { Confirm } from "@/components/confirm"
import { EmailCombobox } from "@/components/contact-combobox"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { toast } from "@/components/optics/sonner"
import { StatusDot } from "@/components/status"
import { CopyButton, Tile } from "@/components/ui-kit"
import { formatTime } from "@/lib/format"
import { roleLabel, teamRoleOptions } from "@/lib/roles"
import { useApp } from "@/lib/store"
import { useActions, type RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

function RoleChip({ role, className }: { role: string; className?: string }) {
  return (
    <Badge variant={role === "admin" ? "default" : "secondary"} className={className}>
      {roleLabel(role)}
    </Badge>
  )
}

function RoleSelect({ value, label, labelledBy, disabled, onChange, className }: { value: string; label?: string; labelledBy?: string; disabled?: boolean; onChange: (role: TeamRole) => void; className?: string }) {
  return (
    <Select<TeamRole> value={value as TeamRole} onValueChange={(v) => v && v !== value && onChange(v)} items={teamRoleOptions} disabled={disabled}>
      <SelectTrigger aria-label={label} aria-labelledby={labelledBy} className={cn("w-32", className)}>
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
  )
}

function InviteForm({ d, busy, setBusy, onInvited, email, setEmail, mailHint }: { d: TeamPage; busy: boolean; setBusy: (b: boolean) => void; onInvited: () => void; email: string; setEmail: (v: string) => void; mailHint: ReactNode }) {
  const [role, setRole] = useState<TeamRole>("developer")
  const [link, setLink] = useState<{ invite: string; email: string; url: string } | null>(null)
  const contacts: KnownContact[] = d.knownContacts ?? []

  const invite = async (e: FormEvent) => {
    e.preventDefault()
    const invitee = email.trim()
    if (!invitee) return
    setBusy(true)
    try {
      const res = await api.post<{ email: string; invite: string; notice?: string; inviteLink?: string }>(`/api/t/${encodeURIComponent(d.slug)}/members/invite`, { email: invitee, role })
      toast.success(res.notice ?? "Invited.")
      setEmail("")
      setLink(res.inviteLink ? { invite: res.invite, email: res.email, url: res.inviteLink } : null)
      onInvited()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not invite that person.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <Tile id="team-invite" title="Invite">
      <form onSubmit={(e) => void invite(e)} aria-labelledby="team-invite-title" className="grid gap-3 @2xl/main:grid-cols-[minmax(0,1fr)_11rem_auto] @2xl/main:items-end">
        <div className="grid min-w-0 gap-1.5">
          <Label htmlFor="team-invite-email">Email or @handle</Label>
          <EmailCombobox id="team-invite-email" value={email} onChange={setEmail} contacts={contacts} placeholder="teammate@example.com or @handle" disabled={busy} allowHandle required />
        </div>
        <div className="grid gap-1.5">
          <Label id="team-invite-role">Role</Label>
          <RoleSelect value={role} labelledBy="team-invite-role" disabled={busy} onChange={setRole} className="w-full" />
        </div>
        <Button type="submit" disabled={busy || !email.trim()} aria-busy={busy || undefined}>
          <UserPlus aria-hidden /> Invite
        </Button>
      </form>
      {mailHint}
      {link && d.invites?.some((i) => i.invite === link.invite) && (
        <div className="bg-muted/40 flex items-center gap-2 rounded-lg border p-2 text-xs">
          <span className="text-muted-foreground shrink-0">Invite link for {link.email}</span>
          <span className="min-w-0 flex-1 font-mono break-all">{link.url}</span>
          <CopyButton text={link.url} label="invite link" />
        </div>
      )}
    </Tile>
  )
}

function MemberRow({ m, d, self, busy, run }: { m: TeamMemberView; d: TeamPage; self: boolean; busy: boolean; run: RunAction }) {
  const slug = encodeURIComponent(d.slug)
  const who = m.name || m.email
  return (
    <PersonRow
      avatar={<PersonAvatar email={m.email} label={who} />}
      trailing={
        d.canManage ? (
          <>
            <RoleSelect value={m.role} label={`Role for ${m.email}`} disabled={busy} onChange={(role) => void run(`/api/t/${slug}/members/role`, { email: m.email, role })} />
            <MemberActions m={m} teamName={d.name} teamSlug={d.slug} busy={busy} run={run} />
          </>
        ) : (
          <RoleChip role={m.role} />
        )
      }
    >
      <div className="flex min-w-0 items-center gap-2">
        <span className="truncate text-sm font-medium">
          <PersonLink email={m.email}>{who}</PersonLink>
        </span>
        {self && <Badge variant="outline">You</Badge>}
      </div>
      {(m.name || m.handle) && (
        <div className="text-muted-foreground flex min-w-0 gap-x-2 text-xs">
          {m.name && <span className="truncate">{m.email}</span>}
          {m.handle && <span className="shrink-0 font-mono">@{m.handle}</span>}
        </div>
      )}
    </PersonRow>
  )
}

function InvitedRow({ m, slug, busy, run }: { m: TeamInvite; slug: string; busy: boolean; run: RunAction }) {
  return (
    <PersonRow
      avatar={
        <span aria-hidden className="text-muted-foreground grid size-8 shrink-0 place-items-center rounded-full border border-dashed">
          <EnvelopeSimple className="size-4" />
        </span>
      }
      trailing={
        <>
          <RoleChip role={m.role} />
          {m.canCancel && (
            <Confirm
              trigger={
                <Button type="button" variant="ghost" size="sm" disabled={busy}>
                  Cancel invite
                </Button>
              }
              title={`Cancel the invitation for ${m.email}?`}
              description="They will no longer be able to accept this invitation."
              confirmLabel="Cancel invitation"
              onConfirm={() => run(`/api/t/${encodeURIComponent(slug)}/invites/revoke`, { email: m.email, invite: m.invite })}
            />
          )}
        </>
      }
    >
      <div className="truncate text-sm font-medium">{m.email}</div>
      <div className="text-muted-foreground flex min-w-0 items-center gap-x-2 text-xs">
        <span className="inline-flex shrink-0 items-center gap-1.5">
          <StatusDot tone="neutral" /> Pending
        </span>
        <Tip label={formatTime(m.created)}>
          <span className="truncate">by {m.by} · {agoInWords(m.created)}</span>
        </Tip>
      </div>
    </PersonRow>
  )
}

export function RoleLegend() {
  return (
    <Tile id="team-roles" title="Roles">
      <dl aria-label="What each role can do" className="-mx-4 -mb-4 divide-y border-t">
        {teamRoleOptions.map((r) => (
          <div key={r.value} className="grid gap-0.5 px-4 py-2.5">
            <dt className="text-sm font-medium">{r.label}</dt>
            <dd className="text-muted-foreground text-xs text-pretty">{r.hint}</dd>
          </div>
        ))}
      </dl>
    </Tile>
  )
}

export function TeamPeople({ d, syncAfterMutation }: { d: TeamPage; syncAfterMutation: () => Promise<void> }) {
  const self = useApp((s) => (s.session?.signedIn ? s.session.email : ""))
  const isOperator = useApp((s) => (s.session?.signedIn ? s.session.operator : false))
  const refetchAll = () => void syncAfterMutation()
  const { pending: acting, run } = useActions(refetchAll)
  const [inviteEmail, setInviteEmail] = useState("")
  const [inviting, setInviting] = useState(false)
  const busy = acting || inviting

  const invited = d.invites ?? []

  return (
    <div className="space-y-6">
      <TeamRequests d={d} busy={busy} run={run} />

      <div className="grid items-start gap-6 @4xl/main:grid-cols-[minmax(0,1fr)_18rem]">
        <div className="grid min-w-0 gap-6">
          {d.canManage && (
            <InviteForm
              d={d}
              busy={busy}
              setBusy={setInviting}
              onInvited={refetchAll}
              email={inviteEmail}
              setEmail={setInviteEmail}
              mailHint={<p className="text-muted-foreground text-xs text-pretty">{!d.mail && !isOperator ? "Invite someone who already has an account. They can respond in Notifications." : "People can accept or decline in Notifications."}</p>}
            />
          )}

          {invited.length > 0 && (
            <Tile id="team-invitations" title="Invitations" meta={invited.length}>
              <ul aria-label="Pending invitations" className="-mx-4 -mb-4 divide-y border-t">
                {invited.map((m) => <InvitedRow key={m.invite} m={m} slug={d.slug} busy={busy} run={run} />)}
              </ul>
            </Tile>
          )}

          <Tile id="team-members" title="Members" meta={d.members.length}>
            <ul aria-label="People" className="-mx-4 -mb-4 divide-y border-t">
              {d.members.map((m) => (
                <MemberRow key={m.email} m={m} d={d} self={m.email === self} busy={busy} run={run} />
              ))}
            </ul>
          </Tile>
        </div>

        <RoleLegend />
      </div>
    </div>
  )
}
