import type { ConversationPage } from "@/api/types"
import { apiPath } from "@/lib/request-tabs"
import { usePage, type Page } from "@/lib/use-page"

export function useConversation(id: string): Page<ConversationPage> {
  return usePage<ConversationPage>(apiPath(id, "conversation", false), 5000)
}
