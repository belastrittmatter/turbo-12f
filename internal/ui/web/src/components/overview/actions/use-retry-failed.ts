import type { Form } from "@/api/client"
import type { ConversationPage } from "@/api/types"
import type { RunAction } from "@/lib/use-actions"

export type RetryFailed = { label: string; retry: () => void }

/**
 * What "Try again" means when planning failed: confirming the plan again (with the project name it needs) or asking the
 * factory to answer again. Null once the work is confirmed, or when this person may do neither.
 */
export function retryFailed(d: ConversationPage, id: string, name: string, run: RunAction): RetryFailed | null {
  const canRetryConfirm = Boolean(d.failed && !d.confirmed && d.plain && d.access.acceptor)
  const canRetryAnswer = Boolean(d.failed && !d.confirmed && d.pending && d.access.editor)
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
  if (canRetryAnswer) return { label: "Retry answer", retry: () => void run(`/api/c/${id}/resume`, {}, "Retrying your answer.") }
  return null
}
