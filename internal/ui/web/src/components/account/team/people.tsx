import { EnvelopeSimple, ShieldCheck, UserPlus } from "@phosphor-icons/react"
import { useCallback, useState, type FormEvent, type ReactNode } from "react"

import { api } from "@/api/client"
import type { AccessPage, KnownContact, TeamMemberView, TeamPage, TeamRole } from "@/api/types"
import { MemberActions } from "@/components/account/team/member-actions"
import { agoInWords, PersonRow } from "@/components/account/team/person-row"
import { TeamRequests } from "@/components/account/team/requests"
import { PersonAvatar } from "@/components/avatar"
import { PersonLink } from "@/components/person/person-link"
import { Confirm } from "@/components/confirm"
import { EmailCombobox } from "@/components/contact-combobox"
import { Rows } from "@/components/evidence/frame"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { toast } from "@/components/optics/sonner"
import { teamRoleOptions } from "@/components/team-setup-panel"
import { CopyButton } from "@/components/ui-kit"
import { formatTime } from "@/lib/format"
import { useApp } from "@/lib/store"
import { useActions, type RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

export type OperatorAccess = { data: AccessPage | null; refetch: () => void }

function RoleSelect({ value, label, disabled, onChange, className }: { value: string; label: string; disabled?: boolean; onChange: (role: TeamRole) => void; className?: string }) {
  return (
    <Select<TeamRole> value={value as TeamRole} onValueChange={(v) => v && v !== value && onChange(v)} items={teamRoleOptions} disabled={disabled}>
      <SelectTrigger aria-label={label} className={cn("h-8 text-xs", className)}>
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
  const [role, setRole] = useState<TeamRole>("member")
  const [link, setLink] = useState<{ email: string; url: string } | null>(null)
  const contacts: KnownContact[] = d.knownContacts ?? []

  const invite = async (e: FormEvent) => {
    e.preventDefault()
    const invitee = email.trim()
    if (!invitee) return
    setBusy(true)
    try {
      const res = await api.post<{ notice?: string; inviteLink?: string }>(`/api/t/${encodeURIComponent(d.slug)}/members/invite`, { email: invitee, role })
      toast.success(res.notice ?? "Invited.")
      setEmail("")
      setLink(res.inviteLink ? { email: invitee, url: res.inviteLink } : null)
      onInvited()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not invite that person.")
    } finally {
      setBusy(false)
    }
  }

  return (
    <form onSubmit={(e) => void invite(e)} className="space-y-2">
      <div className="flex flex-wrap items-center gap-2">
        <Label htmlFor="team-invite-email" className="sr-only">
          Email or @handle
        </Label>
        <div className="min-w-60 flex-1">
          <EmailCombobox id="team-invite-email" value={email} onChange={setEmail} contacts={contacts} placeholder="teammate@example.com or @handle" disabled={busy} allowHandle required />
        </div>
        <RoleSelect value={role} label="Role for the invited person" disabled={busy} onChange={setRole} className="h-9 w-32" />
        <Button type="submit" disabled={busy || !email.trim()}>
          <UserPlus aria-hidden /> Invite
        </Button>
      </div>
      {mailHint}
      {link && (
        <div className="bg-muted/40 flex items-center gap-2 rounded-lg border p-2 text-xs">
          <span className="text-muted-foreground shrink-0">Invite link for {link.email}</span>
          <span className="min-w-0 flex-1 font-mono break-all">{link.url}</span>
          <CopyButton text={link.url} label="invite link" />
        </div>
      )}
    </form>
  )
}

function MemberRow({
  m,
  d,
  self,
  account,
  contacts,
  busy,
  run,
  isOperator,
}: {
  m: TeamMemberView
  d: TeamPage
  self: boolean
  account?: AccessPage["users"][number]
  contacts: KnownContact[]
  busy: boolean
  run: RunAction
  isOperator: boolean
}) {
  const slug = encodeURIComponent(d.slug)
  const who = m.name || m.email
  return (
    <PersonRow
      avatar={<PersonAvatar email={m.email} label={who} />}
      trailing={
        <>
          {d.canManage ? (
            <RoleSelect value={m.role} label={`Role for ${m.email}`} disabled={busy} onChange={(role) => void run(`/api/t/${slug}/members/role`, { email: m.email, role })} className="w-28" />
          ) : (
            <span className="text-muted-foreground text-sm capitalize">{m.role}</span>
          )}
          <MemberActions m={m} teamName={d.name} teamSlug={d.slug} self={self} canManage={d.canManage} account={isOperator ? account : undefined} contacts={contacts} busy={busy} run={run} />
        </>
      }
    >
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <PersonLink email={m.email} className="truncate text-sm font-medium">
          {who}
        </PersonLink>
        {self && <Badge variant="outline">You</Badge>}
        {m.operator && (
          <Badge variant="secondary" className="gap-1">
            <ShieldCheck className="size-3" aria-hidden /> Operator
          </Badge>
        )}
      </div>
      {(m.name || m.handle) && (
        <div className="text-muted-foreground flex flex-wrap gap-x-2 text-xs">
          {m.name && <span className="truncate">{m.email}</span>}
          {m.handle && <span className="font-mono">@{m.handle}</span>}
        </div>
      )}
    </PersonRow>
  )
}

function InvitedRow({ m, d, busy, run }: { m: TeamMemberView; d: TeamPage; busy: boolean; run: RunAction }) {
  return (
    <PersonRow
      avatar={
        <span aria-hidden className="text-muted-foreground grid size-8 shrink-0 place-items-center rounded-full border border-dashed">
          <EnvelopeSimple className="size-4" />
        </span>
      }
      trailing={
        d.canManage && (
          <Confirm
            trigger={
              <Button type="button" variant="outline" size="sm" disabled={busy}>
                Revoke invite
              </Button>
            }
            title={`Revoke the invite for ${m.email}?`}
            description="They are removed from this team and the sign-in link stops working."
            confirmLabel="Revoke"
            destructive
            onConfirm={() => run(`/api/t/${encodeURIComponent(d.slug)}/invites/revoke`, { email: m.email })}
          />
        )
      }
    >
      <div className="truncate text-sm font-medium">{m.email}</div>
      <Tip label={m.pending ? formatTime(m.pending.created) : undefined}>
        <div className="text-muted-foreground text-xs">
          Invited as {m.role}
          {m.pending && ` by ${m.pending.by} ${agoInWords(m.pending.created)}`}
        </div>
      </Tip>
    </PersonRow>
  )
}

/** Who is on the team: people waiting for access first, the invite form, then one list of members and invites. */
export function TeamPeople({ d, access, syncAfterMutation }: { d: TeamPage; access: OperatorAccess | null; syncAfterMutation: () => Promise<void> }) {
  const self = useApp((s) => (s.session?.signedIn ? s.session.email : ""))
  const isOperator = useApp((s) => (s.session?.signedIn ? s.session.operator : false))
  const accessRefetch = access?.refetch
  const refetchAll = useCallback(() => {
    void syncAfterMutation()
    accessRefetch?.()
  }, [syncAfterMutation, accessRefetch])
  const { pending: acting, run } = useActions(refetchAll)
  const [inviteEmail, setInviteEmail] = useState("")
  const [inviting, setInviting] = useState(false)
  const busy = acting || inviting

  const active = d.members.filter((m) => !m.pending)
  const invited = d.members.filter((m) => m.pending)
  const ownerCount = active.filter((m) => m.role === "owner").length
  const contacts: KnownContact[] = d.knownContacts ?? []
  const accounts = new Map((access?.data?.users ?? []).map((u) => [u.email, u]))

  return (
    <div className="space-y-6">
      <TeamRequests d={d} busy={busy} run={run} />

      {d.canManage && (
        <InviteForm
          d={d}
          busy={busy}
          setBusy={setInviting}
          onInvited={refetchAll}
          email={inviteEmail}
          setEmail={setInviteEmail}
          mailHint={
            !d.mail && !isOperator ? (
              <p className="text-muted-foreground text-xs text-pretty">This factory does not send mail, so you can add people who already have an account. Ask an Operator to create accounts for new addresses.</p>
            ) : (
              <p className="text-muted-foreground text-xs text-pretty">Owners and members build in every project of this team. Viewers read it. Clients ask for work and sign off; they see the client view.</p>
            )
          }
        />
      )}

      <div className="space-y-2">
        <Rows label="People">
          {active.map((m) => (
            <MemberRow key={m.email} m={m} d={d} self={m.email === self} account={accounts.get(m.email)} contacts={contacts} busy={busy} run={run} isOperator={isOperator} />
          ))}
          {invited.map((m) => (
            <InvitedRow key={m.email} m={m} d={d} busy={busy} run={run} />
          ))}
        </Rows>
        {d.canManage && ownerCount <= 1 && active.length > 1 && (
          <p className="text-muted-foreground text-xs text-pretty">This team has one owner. Make someone else an owner before that person can leave or step down.</p>
        )}
      </div>
    </div>
  )
}
