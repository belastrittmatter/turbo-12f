import { ArrowRight, EnvelopeSimple, UserPlus, WarningCircle } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"

import { api } from "@/api/client"
import type { TeamRole } from "@/api/types"
import { EmailCombobox } from "@/components/contact-combobox"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { CopyButton } from "@/components/ui-kit"
import { fetchHome } from "@/lib/home"
import { useApp } from "@/lib/store"

export const teamRoleOptions: { value: TeamRole; label: string; hint: string }[] = [
  { value: "owner", label: "Owner", hint: "Factory · manages the team and its people" },
  { value: "member", label: "Member", hint: "Factory · builds and answers in every team project" },
  { value: "viewer", label: "Viewer", hint: "Factory · reads every team project with its checks" },
  { value: "client", label: "Client", hint: "Asks for work, answers and signs off; sees the client view" },
]

type Invited = { email: string; role: TeamRole; notice: string; inviteLink?: string }

function suggestedTeamName(displayName: string | undefined, email: string): string {
  const base = displayName?.trim() || email.split("@")[0] || ""
  if (!base) return ""
  return `${base}'s team`
}

export function TeamSetupPanel({ onDone, onCreated }: { onDone: (slug: string | null) => void; onCreated?: (slug: string) => void }) {
  const session = useApp((s) => (s.session?.signedIn ? s.session : null))
  const [name, setName] = useState(() => suggestedTeamName(session?.displayName, session?.email ?? ""))
  const [description, setDescription] = useState("")
  const [creating, setCreating] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [team, setTeam] = useState<{ slug: string; name: string } | null>(null)

  const [inviteEmail, setInviteEmail] = useState("")
  const [inviteRole, setInviteRole] = useState<TeamRole>("member")
  const [inviting, setInviting] = useState(false)
  const [inviteError, setInviteError] = useState<string | null>(null)
  const [invited, setInvited] = useState<Invited[]>([])

  const createTeam = async (e: FormEvent) => {
    e.preventDefault()
    if (!name.trim()) {
      setError("Give your team a name.")
      return
    }
    setCreating(true)
    setError(null)
    try {
      const res = await api.post<{ team: { slug: string; name: string } }>("/api/teams", {
        name: name.trim(),
        slug: "",
        description: description.trim(),
      })
      setTeam({ slug: res.team.slug, name: res.team.name })
      onCreated?.(res.team.slug)
      await fetchHome().catch(() => undefined)
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not create the team.")
    } finally {
      setCreating(false)
    }
  }

  const invite = async (e: FormEvent) => {
    e.preventDefault()
    if (!team || !inviteEmail.trim()) return
    setInviting(true)
    setInviteError(null)
    try {
      const res = await api.post<{ notice: string; inviteLink?: string }>(`/api/t/${encodeURIComponent(team.slug)}/members/invite`, {
        email: inviteEmail.trim(),
        role: inviteRole,
      })
      setInvited((prev) => [...prev, { email: inviteEmail.trim(), role: inviteRole, notice: res.notice, inviteLink: res.inviteLink }])
      setInviteEmail("")
    } catch (err) {
      setInviteError(err instanceof Error ? err.message : "Could not send the invite.")
    } finally {
      setInviting(false)
    }
  }

  if (!team) {
    return (
      <div className="max-w-xl space-y-6">
        <div className="space-y-2">
          <h2 className="text-2xl font-semibold tracking-tight text-balance md:text-3xl">Name your team</h2>
          <p className="text-muted-foreground text-pretty">A team keeps your projects and the people who work on them together. You can change everything later.</p>
        </div>
        <form onSubmit={(e) => void createTeam(e)} className="grid gap-4">
          {error && (
            <Alert variant="destructive">
              <WarningCircle aria-hidden />
              <AlertDescription>{error}</AlertDescription>
            </Alert>
          )}
          <div className="grid gap-1.5">
            <Label htmlFor="team-setup-name">Team name</Label>
            <Input id="team-setup-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Acme Studio" disabled={creating} autoFocus required className="h-10" />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="team-setup-description">What does the team build? (optional)</Label>
            <Input
              id="team-setup-description"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Storefront and internal tools"
              disabled={creating}
              className="h-10"
            />
          </div>
          <div className="flex flex-wrap items-center gap-3 pt-1">
            <Button type="submit" size="lg" disabled={creating}>
              {creating ? "Creating…" : "Create team"} <ArrowRight aria-hidden />
            </Button>
            <Button type="button" variant="ghost" size="lg" onClick={() => onDone(null)} disabled={creating}>
              Skip for now
            </Button>
          </div>
        </form>
      </div>
    )
  }

  return (
    <div className="max-w-xl space-y-6">
      <div className="relative space-y-2 pb-4">
        <h2 className="text-2xl font-semibold tracking-tight text-balance md:text-3xl">{team.name} is ready</h2>
        <p className="text-muted-foreground text-pretty">Invite the people you build with. You can also do this later from the team's People page.</p>
        <span aria-hidden className="chequered absolute inset-x-0 bottom-0 h-2 [mask-image:linear-gradient(to_right,black,transparent_70%)]" />
      </div>

      <form onSubmit={(e) => void invite(e)} className="grid gap-2">
        {inviteError && (
          <Alert variant="destructive">
            <WarningCircle aria-hidden />
            <AlertDescription>{inviteError}</AlertDescription>
          </Alert>
        )}
        <Label htmlFor="team-setup-invite">Email or @handle</Label>
        <div className="flex flex-wrap items-center gap-2">
          <div className="min-w-56 flex-1">
            <EmailCombobox
              id="team-setup-invite"
              value={inviteEmail}
              onChange={setInviteEmail}
              contacts={[]}
              placeholder="teammate@example.com or @handle"
              disabled={inviting}
              allowHandle
            />
          </div>
          <Select<TeamRole> value={inviteRole} onValueChange={(v) => v && setInviteRole(v)} items={teamRoleOptions} disabled={inviting}>
            <SelectTrigger aria-label="Role for the invited person" className="h-9 w-32 text-xs">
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
          <Button type="submit" variant="outline" disabled={inviting || !inviteEmail.trim()}>
            <UserPlus aria-hidden /> {inviting ? "Inviting…" : "Send invite"}
          </Button>
        </div>
      </form>

      {invited.length > 0 && (
        <ul className="divide-y border-y" aria-label="People invited">
          {invited.map((i) => (
            <li key={`${i.email}-${i.role}`} className="grid gap-1.5 py-3 text-sm">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="flex min-w-0 items-center gap-2 font-medium">
                  <EnvelopeSimple className="text-muted-foreground size-4 shrink-0" aria-hidden />
                  <span className="truncate">{i.email}</span>
                </span>
                <span className="text-muted-foreground text-xs capitalize">{i.role}</span>
              </div>
              <p className="text-muted-foreground text-xs">{i.notice}</p>
              {i.inviteLink && (
                <div className="bg-muted/40 flex items-center gap-2 rounded-lg border p-2 text-xs">
                  <span className="min-w-0 flex-1 font-mono break-all">{i.inviteLink}</span>
                  <CopyButton text={i.inviteLink} label="invite link" />
                </div>
              )}
            </li>
          ))}
        </ul>
      )}

      <Button type="button" size="lg" onClick={() => onDone(team.slug)}>
        Open {team.name} <ArrowRight aria-hidden />
      </Button>
    </div>
  )
}
