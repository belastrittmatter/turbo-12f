import { Check, Copy, LinkSimple, ShieldCheck, SpinnerGap, UserMinus, UserPlus, UsersThree, WarningCircle, X } from "@phosphor-icons/react"
import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from "react"
import { Link, useNavigate } from "react-router"

import { api } from "@/api/client"
import type { KnownContact, Level, ProjectAccessPage, ProjectShareInviteResponse } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { EmailCombobox, TailscaleCombobox } from "@/components/contact-combobox"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Dialog, DialogDescription, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Sheet, SheetDescription, SheetHeader, SheetPopup, SheetTitle } from "@/components/optics/sheet"
import { toast } from "@/components/optics/sonner"
import { useIsMobile } from "@/hooks/use-mobile"
import { refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"

const levels: { value: Level; label: string }[] = [
  { value: "viewer", label: "Viewer: reads project and conversations" },
  { value: "editor", label: "Editor: builds, answers, and shares" },
]

export function ProjectAccessPanel({
  project,
  onClose,
  onChanged,
}: {
  project: string
  onClose?: () => void
  onChanged?: () => void
}) {
  const session = useApp((s) => s.session)
  const isOperator = session?.signedIn ? session.operator : false
  const myEmail = session?.signedIn ? session.email.toLowerCase() : ""
  const navigate = useNavigate()
  const endpoint = `/api/p/${encodeURIComponent(project)}/access`

  const [data, setData] = useState<ProjectAccessPage | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [email, setEmail] = useState("")
  const [tailscale, setTailscale] = useState("")
  const [level, setLevel] = useState<Level>("viewer")
  const [busy, setBusy] = useState(false)
  const [actionError, setActionError] = useState<string | null>(null)
  const [inviteLink, setInviteLink] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)

  const emailId = useId()
  const tailscaleId = useId()
  const levelLabelId = useId()
  const linkId = useId()
  const abortRef = useRef<AbortController | null>(null)
  const reqSeq = useRef(0)

  const applyAccess = useCallback((next: ProjectAccessPage, seq: number) => {
    if (seq !== reqSeq.current) return
    setData(next)
    setLoadError(null)
    setLoading(false)
  }, [])

  const applyAccessError = useCallback((err: unknown, seq: number) => {
    if (err instanceof DOMException && err.name === "AbortError") return
    if (seq !== reqSeq.current) return
    setLoadError(err instanceof Error ? err.message : "Could not load project access.")
    setLoading(false)
  }, [])

  const reload = useCallback(async () => {
    abortRef.current?.abort()
    const ctl = new AbortController()
    abortRef.current = ctl
    const seq = ++reqSeq.current
    try {
      const next = await api.get<ProjectAccessPage>(endpoint, ctl.signal)
      applyAccess(next, seq)
    } catch (err) {
      applyAccessError(err, seq)
    }
  }, [applyAccess, applyAccessError, endpoint])

  useEffect(() => {
    const ctl = new AbortController()
    abortRef.current = ctl
    const seq = ++reqSeq.current
    api.get<ProjectAccessPage>(endpoint, ctl.signal).then(
      (next) => {
        if (!ctl.signal.aborted) applyAccess(next, seq)
      },
      (err: unknown) => {
        if (!ctl.signal.aborted) applyAccessError(err, seq)
      },
    )
    return () => {
      ctl.abort()
      abortRef.current?.abort()
    }
  }, [applyAccess, applyAccessError, endpoint])

  const contacts = useMemo<KnownContact[]>(() => {
    if (!data) return []
    if (data.knownContacts && data.knownContacts.length > 0) return data.knownContacts
    return (data.knownUsers ?? []).map((u) => ({ email: u }))
  }, [data])

  const runMutation = async (fn: () => Promise<string>, selfRemoved = false): Promise<boolean> => {
    setBusy(true)
    setActionError(null)
    try {
      const notice = await fn()
      toast.success(notice)
      await refreshProjects()
      if (selfRemoved) {
        onClose?.()
        navigate("/")
        return true
      }
      await reload()
      onChanged?.()
      return true
    } catch (err) {
      setActionError(err instanceof Error ? err.message : "Could not update project access.")
      return false
    } finally {
      setBusy(false)
    }
  }

  const invite = async (e: FormEvent) => {
    e.preventDefault()
    if (busy) return
    const cleanEmail = email.trim()
    if (!cleanEmail) {
      setActionError("Enter an email address to invite.")
      return
    }
    setCopied(false)
    await runMutation(async () => {
      const body: Record<string, string> = { email: cleanEmail, level }
      if (isOperator && tailscale.trim()) body.tailscale = tailscale.trim()
      const res = await api.post<ProjectShareInviteResponse>(`${endpoint}/invite`, body)
      setEmail("")
      setTailscale("")
      setInviteLink(res.inviteLink ?? null)
      return res.notice
    })
  }

  const updateLevel = (memberEmail: string, nextLevel: string): Promise<boolean> => {
    const selfRemoved = nextLevel === "" && !isOperator && Boolean(myEmail) && memberEmail.toLowerCase() === myEmail
    return runMutation(async () => {
      const res = await api.post<{ notice: string }>(`${endpoint}/level`, {
        email: memberEmail,
        level: nextLevel,
      })
      return res.notice
    }, selfRemoved)
  }

  const copyLink = async () => {
    if (!inviteLink) return
    if (!navigator.clipboard?.writeText) {
      setActionError("Clipboard access is unavailable on this page. Copy the link from the box manually.")
      return
    }
    try {
      await navigator.clipboard.writeText(inviteLink)
      setCopied(true)
    } catch {
      setActionError("Could not copy the invite link to the clipboard.")
    }
  }

  if (loading) {
    return (
      <div className="text-muted-foreground flex items-center gap-2 rounded-lg border px-3 py-4 text-sm">
        <SpinnerGap className="size-4 animate-spin" aria-hidden />
        <span>Loading project access…</span>
      </div>
    )
  }

  if (loadError) {
    return (
      <Alert variant="destructive">
        <WarningCircle aria-hidden />
        <AlertDescription>{loadError}</AlertDescription>
      </Alert>
    )
  }

  if (!data) return null

  return (
    <div className="grid gap-5">
      {data.canManage && (
        <form onSubmit={(e) => void invite(e)} className="grid gap-3 rounded-lg border p-3.5">
          <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_auto]">
            <div className="grid gap-1.5">
              <Label htmlFor={emailId}>Email</Label>
              <EmailCombobox
                id={emailId}
                value={email}
                onChange={(next) => {
                  setEmail(next)
                  setActionError(null)
                }}
                onSelectContact={(c) => {
                  if (isOperator && c.tailscale && !tailscale.trim()) {
                    setTailscale(c.tailscale)
                  }
                }}
                contacts={contacts}
                disabled={busy}
                required
              />
            </div>
            <div className="grid gap-1.5">
              <Label id={levelLabelId}>Access level</Label>
              <Select<Level> value={level} onValueChange={(v) => v && setLevel(v)} items={levels} disabled={busy}>
                <SelectTrigger aria-labelledby={levelLabelId} className="h-9 w-full text-xs sm:w-56">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {levels.map((l) => (
                    <SelectItem key={l.value} value={l.value}>
                      {l.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>

          {isOperator && (
            <div className="grid gap-1.5">
              <Label htmlFor={tailscaleId}>Tailscale login (optional)</Label>
              <TailscaleCombobox
                id={tailscaleId}
                value={tailscale}
                onChange={setTailscale}
                contacts={contacts}
                disabled={busy}
              />
            </div>
          )}

          <div className="flex items-center justify-between gap-2">
            <span className="text-muted-foreground text-xs">
              {data.mail ? "Invite emails are sent automatically." : "No SMTP configured. New accounts receive a one-time sign-in link below."}
            </span>
            <Button type="submit" size="sm" disabled={busy}>
              <UserPlus aria-hidden /> {busy ? "Saving…" : "Invite"}
            </Button>
          </div>
        </form>
      )}

      {actionError && (
        <Alert variant="destructive">
          <WarningCircle aria-hidden />
          <AlertDescription>{actionError}</AlertDescription>
        </Alert>
      )}

      {inviteLink && (
        <div className="bg-muted/40 grid gap-2 rounded-lg border p-3">
          <div className="flex items-center justify-between gap-2">
            <Label htmlFor={linkId} className="flex items-center gap-1.5 text-xs font-medium">
              <LinkSimple className="size-3.5" aria-hidden />
              One-time sign-in link (expires in 15 minutes)
            </Label>
            <button
              type="button"
              aria-label="Dismiss invite link"
              onClick={() => setInviteLink(null)}
              className="text-muted-foreground hover:text-foreground rounded p-0.5"
            >
              <X className="size-3.5" aria-hidden />
            </button>
          </div>
          <div className="flex items-center gap-2">
            <Input id={linkId} readOnly value={inviteLink} aria-label="One-time invite link" className="h-8 font-mono text-xs" />
            <Button type="button" variant="outline" size="sm" onClick={() => void copyLink()}>
              {copied ? (
                <>
                  <Check aria-hidden /> Copied
                </>
              ) : (
                <>
                  <Copy aria-hidden /> Copy link
                </>
              )}
            </Button>
          </div>
        </div>
      )}

      {data.team && (
        <div className="grid gap-2">
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-muted-foreground text-xs font-medium tracking-wider uppercase">
              Inherited from team{" "}
              <Link to={`/t/${encodeURIComponent(data.team.slug)}`} onClick={onClose} className="text-foreground font-mono underline underline-offset-2">
                {data.team.name}
              </Link>
            </h3>
            <span className="text-muted-foreground text-xs tabular-nums">
              {(data.teamMembers ?? []).length} {(data.teamMembers ?? []).length === 1 ? "member" : "members"}
            </span>
          </div>
          {(data.teamMembers ?? []).length === 0 ? (
            <p className="text-muted-foreground rounded-lg border px-3 py-2 text-xs">
              No non-operator team members yet. Add members at{" "}
              <Link to={`/t/${encodeURIComponent(data.team.slug)}`} onClick={onClose} className="underline">
                team settings
              </Link>
              .
            </p>
          ) : (
            <ul className="divide-y rounded-lg border">
              {(data.teamMembers ?? []).map((tm) => (
                <li key={tm.email} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs">
                  <span className="truncate font-medium">{tm.email}</span>
                  <div className="flex items-center gap-1.5">
                    <Badge variant="outline" className="capitalize">team {tm.role}</Badge>
                    <Badge variant={tm.level === "editor" ? "default" : "secondary"} className="capitalize">
                      {tm.level}
                    </Badge>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}

      <div className="grid gap-2">
        <div className="flex items-center justify-between">
          <h3 className="text-muted-foreground text-xs font-medium tracking-wider uppercase">Project team</h3>
          <span className="text-muted-foreground text-xs tabular-nums">
            {data.members.length} {data.members.length === 1 ? "member" : "members"}
          </span>
        </div>
        {data.members.length === 0 ? (
          <Empty className="border py-6">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <UsersThree />
              </EmptyMedia>
              <EmptyTitle>No project members yet</EmptyTitle>
              <EmptyDescription>
                Operators below have global access. Invite teammates above to share this project as viewers or editors.
              </EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : (
          <ul className="divide-y rounded-lg border">
            {data.members.map((m) => {
              const other: Level = m.level === "viewer" ? "editor" : "viewer"
              return (
                <li key={m.email} className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5">
                  <div className="flex min-w-0 items-center gap-2">
                    <span className="truncate text-sm">{m.email}</span>
                    <Badge variant={m.level === "editor" ? "default" : "secondary"} className="capitalize">
                      {m.level}
                    </Badge>
                  </div>
                  {data.canManage && (
                    <div className="flex items-center gap-1.5">
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={busy}
                        onClick={() => void updateLevel(m.email, other)}
                      >
                        Make {other === "editor" ? "Editor" : "Viewer"}
                      </Button>
                      <Confirm
                        trigger={
                          <Button type="button" variant="outline" size="sm" className="text-danger" disabled={busy}>
                            <UserMinus aria-hidden /> Remove
                          </Button>
                        }
                        title={`Remove ${m.email}?`}
                        description={`They will immediately lose visibility and write access across ${project}.`}
                        confirmLabel="Remove member"
                        destructive
                        disabled={busy}
                        onConfirm={() => updateLevel(m.email, "")}
                      />
                    </div>
                  )}
                </li>
              )
            })}
          </ul>
        )}
      </div>

      <div className="grid gap-2">
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-muted-foreground text-xs font-medium tracking-wider uppercase">Operators (global access)</h3>
          {isOperator && (
            <Link
              to="/access"
              onClick={onClose}
              className="text-muted-foreground hover:text-foreground text-xs font-medium underline underline-offset-2"
            >
              Manage global roles
            </Link>
          )}
        </div>
        <ul className="divide-y rounded-lg border">
          {data.operators.map((opEmail) => (
            <li key={opEmail} className="flex items-center justify-between gap-2 px-3 py-2">
              <span className="truncate text-sm">{opEmail}</span>
              <Badge variant="outline" className="gap-1">
                <ShieldCheck className="size-3" aria-hidden /> Operator
              </Badge>
            </li>
          ))}
        </ul>
      </div>
    </div>
  )
}

function ProjectShareContent({
  project,
  isMobile,
  onClose,
  onChanged,
}: {
  project: string
  isMobile: boolean
  onClose: () => void
  onChanged?: () => void
}) {
  const Title = isMobile ? SheetTitle : DialogTitle
  const Description = isMobile ? SheetDescription : DialogDescription
  const Header = isMobile ? SheetHeader : DialogHeader

  return (
    <div className={isMobile ? "flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-4 pb-6" : "grid gap-5 pb-6"}>
      <Header className={isMobile ? "p-0" : undefined}>
        <Title className="flex items-center gap-2">
          <UsersThree className="size-4 shrink-0" aria-hidden />
          <span>
            Share <span className="font-mono">{project}</span>
          </span>
        </Title>
        <Description>
          People invited here receive this role across every existing and new conversation on this project.
        </Description>
      </Header>

      <ProjectAccessPanel project={project} onClose={onClose} onChanged={onChanged} />
    </div>
  )
}

export function ProjectShareDialog({
  project,
  open,
  onOpenChange,
  onChanged,
}: {
  project: string
  open: boolean
  onOpenChange: (open: boolean) => void
  onChanged?: () => void
}) {
  const isMobile = useIsMobile()
  const close = () => onOpenChange(false)

  if (open && isMobile === null) {
    return null
  }

  if (isMobile) {
    return (
      <Sheet open={open} onOpenChange={onOpenChange}>
        <SheetPopup side="bottom" className="max-h-[85dvh] gap-0 rounded-t-2xl">
          {open && <ProjectShareContent project={project} isMobile onClose={close} onChanged={onChanged} />}
        </SheetPopup>
      </Sheet>
    )
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup className="sm:max-w-xl" containerClassName="pb-0">
        {open && <ProjectShareContent project={project} isMobile={false} onClose={close} onChanged={onChanged} />}
      </DialogPopup>
    </Dialog>
  )
}
