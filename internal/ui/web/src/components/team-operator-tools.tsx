import { Hourglass, UserCheck, WarningCircle, X } from "@phosphor-icons/react"
import { useState } from "react"

import type { AccessPage, KnownContact } from "@/api/types"
import { agoInWords, PersonRow } from "@/components/account/team/person-row"
import { Confirm } from "@/components/confirm"
import { TailscaleCombobox } from "@/components/contact-combobox"
import { Section, Rows } from "@/components/evidence/frame"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { formatTime } from "@/lib/format"
import type { RunAction } from "@/lib/use-actions"

/** People who asked for access on the sign-in page. They need an Operator now, so they carry the kerb and Approve comes first. */
export function WaitingForAccess({ people, pending, run, onApproved }: { people: AccessPage["pending"]; pending: boolean; run: RunAction; onApproved: (email: string) => void }) {
  const approve = (p: AccessPage["pending"][number]) =>
    run("/api/access/approve", { email: p.email, code: p.code }, `${p.email} can come in now.`).then((ok) => {
      if (ok) onApproved(p.email)
      return ok
    })
  return (
    <Section
      title="Waiting for access"
      count={people.length}
      action={
        <Confirm
          trigger={
            <Button variant="ghost" size="sm" className="text-danger" disabled={pending}>
              <X aria-hidden /> Deny all
            </Button>
          }
          title={`Deny all ${people.length} waiting?`}
          description="Every waiting request is removed. People can ask again from the sign-in page."
          confirmLabel="Deny all"
          destructive
          onConfirm={() => run("/api/access/deny-all", undefined, "Nobody who was waiting is let in.")}
        />
      }
    >
      <p className="text-muted-foreground text-sm text-pretty">Ask each person for the code on their screen and approve only when it matches. Approved people can then be invited to this team.</p>
      <Rows label="People waiting for access">
        {people.map((p) => (
          <PersonRow
            key={p.email}
            edge
            avatar={
              <span aria-hidden className="text-muted-foreground grid size-8 shrink-0 place-items-center rounded-full border border-dashed">
                <Hourglass className="size-4" />
              </span>
            }
            trailing={
              <>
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
                    <Button variant="outline" size="sm" disabled={pending}>
                      Deny
                    </Button>
                  }
                  title={`Deny ${p.email}?`}
                  description="Their request is removed. They can ask again from the sign-in page."
                  confirmLabel="Deny"
                  destructive
                  onConfirm={() => run("/api/access/deny", { email: p.email }, `${p.email} is not let in.`)}
                />
              </>
            }
          >
            <div className="truncate text-sm font-medium">{p.email}</div>
            <div className="text-muted-foreground text-xs" title={formatTime(p.created)}>
              Asked {agoInWords(p.created)}. Their code is <span className="text-foreground font-mono text-sm font-semibold tracking-[0.2em]">{p.code}</span>
            </div>
            {p.tailscale && <div className="text-muted-foreground text-xs">Tailscale login {p.tailscale} links on approval.</div>}
            {p.existing && (
              <p className="text-danger mt-1 flex items-start gap-1 text-xs">
                <WarningCircle weight="fill" className="mt-px size-3.5 shrink-0" aria-hidden />
                Already has an account. Approving signs them in as this person, {p.operator ? "an Operator" : "a Member"}.
              </p>
            )}
          </PersonRow>
        ))}
      </Rows>
    </Section>
  )
}

/** Opened from a member's menu. */
export function TailscaleDialog({
  email,
  current,
  contacts,
  pending,
  open,
  onOpenChange,
  run,
}: {
  email: string
  current?: string
  contacts: KnownContact[]
  pending: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
  run: RunAction
}) {
  const [login, setLogin] = useState(current ?? "")
  const submit = async () => {
    const clean = login.trim()
    const notice = clean ? `Tailscale login linked for ${email}.` : `Tailscale login cleared for ${email}.`
    const ok = await run("/api/access/tailscale", { email, login: clean }, notice)
    if (ok) onOpenChange(false)
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogPopup containerClassName="gap-5 pb-0">
        <form
          onSubmit={(e) => {
            e.preventDefault()
            void submit()
          }}
          className="grid gap-4"
        >
          <DialogHeader>
            <DialogTitle>
              {current ? "Edit Tailscale login" : "Link Tailscale login"} for {email}
            </DialogTitle>
            <DialogDescription>They will sign in automatically over Tailscale Serve when their Tailscale-User-Login matches. Leave empty to unlink.</DialogDescription>
          </DialogHeader>
          <div className="grid gap-1.5">
            <Label htmlFor={`ts-${email}`}>Tailscale login</Label>
            <TailscaleCombobox id={`ts-${email}`} value={login} onChange={setLogin} contacts={contacts} disabled={pending} />
          </div>
          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" />}>Cancel</DialogClose>
            <Button type="submit" disabled={pending}>
              Save
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}

/** Opened from a member's menu. Mounted only while open, so the field starts empty every time. */
export function ResetPasswordDialog({
  email,
  hasPassword,
  pending,
  open,
  onOpenChange,
  run,
}: {
  email: string
  hasPassword: boolean
  pending: boolean
  open: boolean
  onOpenChange: (open: boolean) => void
  run: RunAction
}) {
  const [password, setPassword] = useState("")
  const handleOpenChange = (next: boolean) => {
    onOpenChange(next)
    if (!next) setPassword("")
  }
  const submit = async () => {
    const ok = await run("/api/access/password", { email, password }, `Password updated for ${email}.`)
    if (ok) handleOpenChange(false)
  }
  return (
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
            <DialogTitle>
              {hasPassword ? "Reset" : "Set"} password for {email}
            </DialogTitle>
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
            <Button type="submit" disabled={pending}>
              Save password
            </Button>
          </DialogFooter>
        </form>
      </DialogPopup>
    </Dialog>
  )
}
