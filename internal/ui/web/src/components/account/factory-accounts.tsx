import { ArrowsLeftRight, DotsThree, Key, LinkSimple, ShieldCheck, ShieldSlash } from "@phosphor-icons/react"
import { useState } from "react"

import type { AccessPage } from "@/api/types"
import { SettingsRow, SettingsRows } from "@/components/account/settings-group"
import { ConfirmDialog } from "@/components/account/team/confirm-dialog"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { ResetPasswordDialog, TailscaleDialog } from "@/components/team-operator-tools"
import { refreshProjects } from "@/lib/projects"
import { useApp } from "@/lib/store"
import { useActions, type RunAction } from "@/lib/use-actions"
import { usePage } from "@/lib/use-page"

type Dialog = "tailscale" | "password" | "handover"

function AccountActions({ u, self, contacts, busy, run }: { u: AccessPage["users"][number]; self: boolean; contacts: AccessPage["knownContacts"]; busy: boolean; run: RunAction }) {
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const close = (open: boolean) => {
    if (!open) setDialog(null)
  }
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button type="button" variant="ghost" size="icon" aria-label={`Actions for ${u.email}`} disabled={busy}>
              <DotsThree weight="bold" aria-hidden />
            </Button>
          }
        />
        <DropdownMenuContent align="end" className="min-w-56">
          <DropdownMenuItem onClick={() => setDialog("tailscale")}>
            <LinkSimple aria-hidden /> {u.tailscale ? "Edit Tailscale" : "Link Tailscale"}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => setDialog("password")}>
            <Key aria-hidden /> {u.hasPassword ? "Reset password" : "Set password"}
          </DropdownMenuItem>
          {!self && (
            <>
              <DropdownMenuItem
                onClick={() =>
                  void run("/api/access/operator", { email: u.email, operator: u.operator ? "0" : "1" }, u.operator ? `${u.email} is no longer an Operator.` : `${u.email} is now an Operator.`)
                }
              >
                {u.operator ? <ShieldSlash aria-hidden /> : <ShieldCheck aria-hidden />}
                {u.operator ? "Remove Operator" : "Make Operator"}
              </DropdownMenuItem>
              <DropdownMenuItem onClick={() => setDialog("handover")}>
                <ArrowsLeftRight aria-hidden /> Hand over my Operator role
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {dialog === "tailscale" && <TailscaleDialog email={u.email} current={u.tailscale} contacts={contacts ?? []} pending={busy} open onOpenChange={close} run={run} />}
      {dialog === "password" && <ResetPasswordDialog email={u.email} hasPassword={u.hasPassword} pending={busy} open onOpenChange={close} run={run} />}
      <ConfirmDialog
        open={dialog === "handover"}
        onOpenChange={close}
        title={`Hand over your Operator role to ${u.email}?`}
        description="They become the Operator. You keep your account but lose the Operator rights."
        confirmLabel="Hand over"
        destructive
        onConfirm={() =>
          run("/api/access/transfer", { email: u.email }, "The Operator role is handed over.").then((ok) => {
            if (ok) void refreshProjects()
            return ok
          })
        }
      />
    </>
  )
}

// The Operator flag is the factory's own administration (accounts, sign-in, setup). It grants nothing inside a team.
export function FactoryAccounts() {
  const self = useApp((s) => (s.session?.signedIn ? s.session.email : ""))
  const page = usePage<AccessPage>("/api/access", 0)
  const { pending, run } = useActions(page.refetch)
  const users = page.data?.users ?? []
  if (users.length === 0) return null
  return (
    <SettingsRows label="Accounts">
      {users.map((u) => (
        <SettingsRow
          key={u.email}
          title={u.email}
          status={u.operator ? <Badge variant="secondary">Operator</Badge> : undefined}
          action={<AccountActions u={u} self={u.email === self} contacts={page.data?.knownContacts} busy={pending} run={run} />}
        />
      ))}
    </SettingsRows>
  )
}
