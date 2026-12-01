import { ArrowsClockwise } from "@phosphor-icons/react"

import { Button } from "@/components/optics/button"
import type { RunAction } from "@/lib/use-actions"

/** Sends one conversation's plan and its tasks to the project's GitHub repository again. Belongs to the conversation,
 * not the project: the project's board holds the issues. */
export function PlanSyncButton({ id, synced, disabled, run }: { id: string; synced: boolean; disabled: boolean; run: RunAction }) {
  return (
    <Button type="button" variant="outline" size="xs" disabled={disabled} onClick={() => void run(`/api/c/${id}/github/sync`, {}, "Plan and issues synced to GitHub.")}>
      <ArrowsClockwise aria-hidden />
      {synced ? "Re-sync plan" : "Sync plan to GitHub"}
    </Button>
  )
}
