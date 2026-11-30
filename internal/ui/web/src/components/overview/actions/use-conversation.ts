import type { ConversationPage } from "@/api/types"
import { apiPath } from "@/lib/request-tabs"
import { usePage, type Page } from "@/lib/use-page"

/**
 * The conversation page's own data, which the overview needs for what the overview payload leaves out: the open
 * questions, the plan, the mock, who may sign off or release and whether a job is running or paused. It is read through
 * the same endpoint as the conversation, so every action the overview offers is gated by the same facts.
 */
export function useConversation(id: string): Page<ConversationPage> {
  return usePage<ConversationPage>(apiPath(id, "conversation", false), 5000)
}
