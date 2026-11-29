import { ArrowRight, Buildings, Check, EnvelopeSimple, UserPlus, WarningCircle } from "@phosphor-icons/react"
import { useState, type FormEvent } from "react"

import { api } from "@/api/client"
import type { TeamRole } from "@/api/types"
import { EmailCombobox } from "@/components/contact-combobox"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { CopyButton } from "@/components/ui-kit"
import { fetchHome } from "@/lib/home"
import { useApp } from "@/lib/store"

export const teamRoleOptions: { value: TeamRole; label: string; hint: string }[] = [
  { value: "owner", label: "Owner", hint: "Manages the team and its people" },
  { value: "member", label: "Member", hint: "Builds and answers in every team project" },
  { value: "viewer", label: "Viewer", hint: "Reads every team project" },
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
      <Card className="max-w-xl gap-5 p-6">
        <div className="flex items-start gap-3">
          <span className="bg-primary/10 text-primary border-primary/20 grid size-10 shrink-0 place-items-center rounded-lg border">
            <Buildings className="size-5" aria-hidden />
          </span>
          <div className="space-y-1">
            <h2 className="text-lg font-semibold tracking-tight">Name your team</h2>
            <p className="text-muted-foreground text-sm text-pretty">
              A team holds your projects and the people who work on them. Name it now and invite people next. You can change everything later.
            </p>
          </div>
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
            <Input
              id="team-setup-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Acme Studio"
              disabled={creating}
              autoFocus
              required
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="team-setup-description">What does the team build? (optional)</Label>
            <Input
              id="team-setup-description"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="Storefront and internal tools"
              disabled={creating}
            />
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
            <Button type="button" variant="ghost" onClick={() => onDone(null)} disabled={creating}>
              Skip for now
            </Button>
            <Button type="submit" disabled={creating}>
              {creating ? "Creating…" : "Create team"} <ArrowRight aria-hidden />
            </Button>
          </div>
        </form>
      </Card>
    )
  }

  return (
    <Card className="max-w-xl gap-5 p-6">
      <div className="flex items-start gap-3">
        <span className="grid size-10 shrink-0 place-items-center rounded-lg border border-emerald-500/30 bg-emerald-500/10 text-emerald-600">
          <Check className="size-5" aria-hidden />
        </span>
        <div className="space-y-1">
          <h2 className="text-lg font-semibold tracking-tight">{team.name} is ready</h2>
          <p className="text-muted-foreground text-sm text-pretty">Invite the people you build with. They can be added later from the team's People tab.</p>
        </div>
      </div>

      <form onSubmit={(e) => void invite(e)} className="grid gap-3">
        {inviteError && (
          <Alert variant="destructive">
            <WarningCircle aria-hidden />
            <AlertDescription>{inviteError}</AlertDescription>
          </Alert>
        )}
        <div className="grid gap-1.5">
          <Label htmlFor="team-setup-invite">Email or @handle</Label>
          <div className="grid gap-2 sm:grid-cols-[minmax(0,1fr)_auto]">
            <EmailCombobox
              id="team-setup-invite"
              value={inviteEmail}
              onChange={setInviteEmail}
              contacts={[]}
              placeholder="teammate@example.com or @handle"
              disabled={inviting}
              allowHandle
            />
            <Select<TeamRole> value={inviteRole} onValueChange={(v) => v && setInviteRole(v)} items={teamRoleOptions} disabled={inviting}>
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
          </div>
        </div>
        <div>
          <Button type="submit" variant="outline" size="sm" disabled={inviting || !inviteEmail.trim()}>
            <UserPlus aria-hidden /> {inviting ? "Inviting…" : "Send invite"}
          </Button>
        </div>
      </form>

      {invited.length > 0 && (
        <ul className="divide-y rounded-lg border" aria-label="People invited">
          {invited.map((i) => (
            <li key={`${i.email}-${i.role}`} className="grid gap-1.5 px-3.5 py-2.5 text-sm">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="flex min-w-0 items-center gap-2 font-medium">
                  <EnvelopeSimple className="text-muted-foreground size-4 shrink-0" aria-hidden />
                  <span className="truncate">{i.email}</span>
                </span>
                <Badge variant="secondary" className="capitalize">
                  {i.role}
                </Badge>
              </div>
              <p className="text-muted-foreground text-xs">{i.notice}</p>
              {i.inviteLink && (
                <div className="bg-muted/40 flex items-center gap-2 rounded border p-2 text-xs">
                  <span className="min-w-0 flex-1 font-mono break-all">{i.inviteLink}</span>
                  <CopyButton text={i.inviteLink} label="invite link" />
                </div>
              )}
            </li>
          ))}
        </ul>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-4">
        <Button type="button" variant="ghost" onClick={() => onDone(team.slug)}>
          {invited.length > 0 ? "Done" : "Skip inviting"}
        </Button>
        <Button type="button" onClick={() => onDone(team.slug)}>
          Open {team.name} <ArrowRight aria-hidden />
        </Button>
      </div>
    </Card>
  )
}
