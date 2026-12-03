import { useCallback } from "react"

import { buildTurnFormData } from "@/lib/image-attach"
import type { RunAction } from "@/lib/use-actions"

export function useAnswer(id: string, run: RunAction, blocked: boolean) {
  return useCallback(
    (form: { text: string; decide?: string; redraw_mock?: string }, notice: string) => {
      if (blocked) return
      void run(`/api/c/${id}/answer`, buildTurnFormData(form, []), notice)
    },
    [id, run, blocked],
  )
}
