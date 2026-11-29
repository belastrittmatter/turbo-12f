import { useCallback } from "react"

import { api } from "@/api/client"
import type { ConversationPage } from "@/api/types"
import type { AskFacts } from "@/components/overview/stage"
import { apiPath } from "@/lib/request-tabs"
import { usePage } from "@/lib/use-page"

type Facts = AskFacts & { busy: boolean }

const none: Facts = { planReady: false, questions: 0, busy: false }

/**
 * Before the work is confirmed the overview cannot tell "still answering questions" from "plan waits for your
 * confirmation": only the conversation knows. It is read while the conversation is still asking, and not at all after.
 */
export function useAskFacts(id: string, asking: boolean): AskFacts | null {
  const load = useCallback(
    (signal: AbortSignal): Promise<Facts> =>
      asking
        ? api.get<ConversationPage>(apiPath(id, "conversation", false), signal).then((c) => ({ planReady: Boolean(c.plain), questions: c.questions?.length ?? 0, busy: c.busy }))
        : Promise.resolve(none),
    [id, asking],
  )
  const page = usePage<Facts>(`overview-ask:${id}:${asking}`, 5000, { load })
  return asking && page.data ? page.data : null
}
