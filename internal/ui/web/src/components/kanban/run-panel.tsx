import { ArrowSquareOut } from "@phosphor-icons/react"
import { useCallback, useState } from "react"
import { Link } from "react-router"

import type { OverviewPage } from "@/api/types"
import { useConversation } from "@/components/overview/actions/use-conversation"
import { JobButtons, WorkStatus, isInterrupted } from "@/components/overview/actions/work-controls"
import { NextBand } from "@/components/overview/next-band"
import { readConversation } from "@/components/overview/stage"
import { Alert, AlertDescription } from "@/components/optics/alert"
import { Skeleton } from "@/components/optics/skeleton"
import { apiPath, conversationPath } from "@/lib/request-tabs"
import { useApp } from "@/lib/store"
import { useActions } from "@/lib/use-actions"
import { usePage } from "@/lib/use-page"

/**
 * What the factory's run behind a ticket asks of the viewer, with the buttons that settle it: the same band the
 * conversation's overview shows, read from the same endpoints, so every action here is gated by the same facts.
 */
export function RunPanel({ id, detailed, onChanged }: { id: string; detailed: boolean; onChanged: () => void }) {
  const overview = usePage<OverviewPage>(apiPath(id, "overview", detailed), 5000)
  const conv = useConversation(id)
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [nameDraft, setName] = useState<string | null>(null)
  const refetchOverview = overview.refetch
  const refetchConversation = conv.refetch
  const refetch = useCallback(() => {
    refetchOverview()
    refetchConversation()
    onChanged()
  }, [refetchOverview, refetchConversation, onChanged])
  const { pending, pendingPath, run } = useActions(refetch)

  const d = overview.data
  if (!d) {
    if (overview.error) {
      return (
        <Alert variant="destructive">
          <AlertDescription>{overview.error.status === 404 ? "This conversation is not available to you." : overview.error.message}</AlertDescription>
        </Alert>
      )
    }
    return <Skeleton aria-label="Loading" className="h-20 w-full" />
  }
  const c = conv.data
  const asking = d.state === "asking" && d.lanes.length === 0
  const reading = readConversation(d, asking && c ? { planReady: Boolean(c.plain), questions: c.questions?.length ?? 0 } : null)
  return (
    <div className="space-y-3">
      <NextBand
        id={id}
        d={d}
        detailed={detailed}
        pending={pending}
        pendingPath={pendingPath}
        run={run}
        operator={operator}
        reading={reading}
        eta={null}
        conv={c}
        name={nameDraft ?? c?.suggestedRepoName ?? ""}
        setName={setName}
      />
      {c && (
        <div className="flex flex-wrap items-center gap-2">
          <JobButtons d={c} id={id} pendingPath={pendingPath} run={run} />
          <WorkStatus d={c} id={id} interrupted={isInterrupted(c)} pendingPath={pendingPath} run={run} />
        </div>
      )}
      <Link to={conversationPath(id, "", detailed)} className="text-primary inline-flex items-center gap-1 text-sm font-medium underline-offset-2 hover:underline">
        Open the conversation <ArrowSquareOut className="size-3.5" aria-hidden />
      </Link>
    </div>
  )
}
