import { ArrowsLeftRight, DotsThree, Key, LinkSimple, ShieldCheck, ShieldSlash, UserMinus } from "@phosphor-icons/react"
import { useState } from "react"

import type { AccessPage, KnownContact, TeamMemberView } from "@/api/types"
import { ConfirmDialog } from "@/components/account/team/confirm-dialog"
import { Button } from "@/components/optics/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { ResetPasswordDialog, TailscaleDialog } from "@/components/team-operator-tools"
import { refreshProjects } from "@/lib/projects"
import type { RunAction } from "@/lib/use-actions"

type Dialog = "remove" | "handover" | "tailscale" | "password"

/**
 * Everything else one can do with a member, behind a single menu: remove them from the team (owners) and the account tools only an
 * Operator has. `account` is the member's sign-in account, present only for Operators.
 */
export function MemberActions({
  m,
  teamName,
  teamSlug,
  self,
  canManage,
  account,
  contacts,
  busy,
  run,
}: {
  m: TeamMemberView
  teamName: string
  teamSlug: string
  self: boolean
  canManage: boolean
  account?: AccessPage["users"][number]
  contacts: KnownContact[]
  busy: boolean
  run: RunAction
}) {
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const who = m.name || m.email
  const close = (open: boolean) => {
    if (!open) setDialog(null)
  }
  if (!canManage && !account) return null

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button type="button" variant="ghost" size="icon" aria-label={`Actions for ${who}`} disabled={busy}>
              <DotsThree weight="bold" aria-hidden />
            </Button>
          }
        />
        <DropdownMenuContent align="end" className="min-w-56">
          {account && (
            <>
              <DropdownMenuItem onClick={() => setDialog("tailscale")}>
                <LinkSimple aria-hidden /> {account.tailscale ? "Edit Tailscale" : "Link Tailscale"}
              </DropdownMenuItem>
              <DropdownMenuItem onClick={() => setDialog("password")}>
                <Key aria-hidden /> {account.hasPassword ? "Reset password" : "Set password"}
              </DropdownMenuItem>
              {!self && (
                <>
                  <DropdownMenuItem
                    onClick={() =>
                      void run(
                        "/api/access/operator",
                        { email: m.email, operator: account.operator ? "0" : "1" },
                        account.operator ? `${m.email} is now a Member.` : `${m.email} is now an Operator.`,
                      )
                    }
                  >
                    {account.operator ? <ShieldSlash aria-hidden /> : <ShieldCheck aria-hidden />}
                    {account.operator ? "Make Member" : "Make Operator"}
                  </DropdownMenuItem>
                  <DropdownMenuItem onClick={() => setDialog("handover")}>
                    <ArrowsLeftRight aria-hidden /> Hand over my Operator role
                  </DropdownMenuItem>
                </>
              )}
            </>
          )}
          {account && canManage && <DropdownMenuSeparator />}
          {canManage && (
            <DropdownMenuItem variant="destructive" onClick={() => setDialog("remove")}>
              <UserMinus aria-hidden /> Remove from team
            </DropdownMenuItem>
          )}
        </DropdownMenuContent>
      </DropdownMenu>

      <ConfirmDialog
        open={dialog === "remove"}
        onOpenChange={close}
        title={`Remove ${who} from ${teamName}?`}
        description="They lose the access this team gave them to its projects. Their account stays."
        confirmLabel="Remove member"
        destructive
        onConfirm={() => run(`/api/t/${encodeURIComponent(teamSlug)}/members/remove`, { email: m.email })}
      />
      <ConfirmDialog
        open={dialog === "handover"}
        onOpenChange={close}
        title={`Hand over your Operator role to ${m.email}?`}
        description="They become the Operator. You keep your account but lose the Operator rights."
        confirmLabel="Hand over"
        destructive
        onConfirm={() =>
          run("/api/access/transfer", { email: m.email }, "The Operator role is handed over.").then((ok) => {
            if (ok) void refreshProjects()
            return ok
          })
        }
      />
      {account && dialog === "tailscale" && (
        <TailscaleDialog email={m.email} current={account.tailscale} contacts={contacts} pending={busy} open onOpenChange={close} run={run} />
      )}
      {account && dialog === "password" && <ResetPasswordDialog email={m.email} hasPassword={account.hasPassword} pending={busy} open onOpenChange={close} run={run} />}
    </>
  )
}
