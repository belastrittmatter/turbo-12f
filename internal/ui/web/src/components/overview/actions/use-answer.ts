import { useCallback } from "react"

import { buildTurnFormData } from "@/lib/image-attach"
import type { RunAction } from "@/lib/use-actions"

/** Send a message to the factory the way the conversation does: a reply, "decide for me" or "yes, accept". */
export function useAnswer(id: string, run: RunAction, blocked: boolean) {
  return useCallback(
    (form: { text: string; decide?: string }, notice: string) => {
      if (blocked) return
      void run(`/api/c/${id}/answer`, buildTurnFormData(form, []), notice)
    },
    [id, run, blocked],
  )
}
