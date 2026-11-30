import { useState } from "react"

import type { KnownContact } from "@/api/types"
import { TailscaleCombobox } from "@/components/contact-combobox"
import { Button } from "@/components/optics/button"
import { Dialog, DialogClose, DialogDescription, DialogFooter, DialogHeader, DialogPopup, DialogTitle } from "@/components/optics/dialog"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import type { RunAction } from "@/lib/use-actions"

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
