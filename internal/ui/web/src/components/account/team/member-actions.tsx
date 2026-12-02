import { DotsThree, UserMinus } from "@phosphor-icons/react"
import { useState } from "react"

import type { TeamMemberView } from "@/api/types"
import { ConfirmDialog } from "@/components/account/team/confirm-dialog"
import { Button } from "@/components/optics/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import type { RunAction } from "@/lib/use-actions"

export function MemberActions({ m, teamName, teamSlug, busy, run }: { m: TeamMemberView; teamName: string; teamSlug: string; busy: boolean; run: RunAction }) {
  const [removing, setRemoving] = useState(false)
  const who = m.name || m.email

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
          <DropdownMenuItem variant="destructive" onClick={() => setRemoving(true)}>
            <UserMinus aria-hidden /> Remove from team
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>

      <ConfirmDialog
        open={removing}
        onOpenChange={setRemoving}
        title={`Remove ${who} from ${teamName}?`}
        description="They lose the access this team gave them to its projects. Their account stays."
        confirmLabel="Remove member"
        destructive
        onConfirm={() => run(`/api/t/${encodeURIComponent(teamSlug)}/members/remove`, { email: m.email })}
      />
    </>
  )
}
