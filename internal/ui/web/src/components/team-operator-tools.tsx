import { Key, LinkSimple, UserCheck, WarningCircle, X } from "@phosphor-icons/react"
import { useState } from "react"

import type { AccessPage, KnownContact } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { TailscaleCombobox } from "@/components/contact-combobox"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/optics/table"
import { ScrollRegion } from "@/components/scroll-region"
import { formatAgo, formatTime } from "@/lib/format"
import type { RunAction } from "@/lib/use-actions"

export function WaitingForAccess({ people, pending, run, onApproved }: { people: AccessPage["pending"]; pending: boolean; run: RunAction; onApproved: (email: string) => void }) {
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

export function TailscaleDialog({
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

export function ResetPasswordDialog({ email, hasPassword, pending, run }: { email: string; hasPassword: boolean; pending: boolean; run: RunAction }) {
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
