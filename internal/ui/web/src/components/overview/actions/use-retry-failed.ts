import type { Form } from "@/api/client"
import type { ConversationPage } from "@/api/types"
import type { ErrorPhase } from "@/lib/error-guidance"
import type { RunAction } from "@/lib/use-actions"

export type RetryFailed = { label: string; retry: () => void }

export function failedPhaseOf(d: Pick<ConversationPage, "confirmed" | "lanes" | "plain" | "pending">): ErrorPhase {
  if (d.confirmed && d.lanes.length > 0) return "build"
  if (d.confirmed || (d.plain && !d.pending)) return "confirm"
  return "ask"
}

export function retryFailed(d: ConversationPage, id: string, name: string, run: RunAction): RetryFailed | null {
  const canRetryAnswer = Boolean(d.failed && !d.confirmed && d.pending && d.access.editor && d.access.run)
  const canRetryConfirm = Boolean(d.failed && !d.confirmed && !d.pending && d.plain && d.access.acceptor)
  if (canRetryAnswer) return { label: "Retry answer", retry: () => void run(`/api/c/${id}/resume`, {}, "Retrying your answer.") }
  if (canRetryConfirm) {
    return {
      label: "Retry confirm & setup",
      retry: () => {
        if (d.needsName && !name.trim()) {
          document.getElementById("project-name")?.focus()
          return
        }
        const form: Form = d.needsName ? { name } : {}
        if (d.access.run) form.autostart = "1"
        void run(`/api/c/${id}/confirm`, form, "Retrying setup and build.")
      },
    }
  }
  return null
}
