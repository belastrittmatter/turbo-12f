import { useState } from "react"

import type { ConversationPage } from "@/api/types"
import { MockUIStudio } from "@/components/mock-ui-studio"
import { Plan } from "@/components/overview/actions/plan-card"
import { useAnswer } from "@/components/overview/actions/use-answer"
import { RepoNameCard } from "@/components/repo-name-card"
import type { RunAction } from "@/lib/use-actions"

/** Whether the mock still has to be looked at before the plan is shown, as the conversation decides it. */
export function mockComesFirst(conv: ConversationPage, skipped: boolean): boolean {
  return Boolean(conv.mockUI) && !conv.mockUI?.approved && !skipped
}

/**
 * Confirming from the overview: the repository name, the mock to review and the plan with its confirm form, in the order
 * and under the same conditions the conversation shows them. They call the conversation's own endpoints.
 */
export function ConfirmPanel({ id, conv, pendingPath, run, name, onNameChange }: { id: string; conv: ConversationPage; pendingPath: string | null; run: RunAction; name: string; onNameChange: (v: string) => void }) {
  const [skipMock, setSkipMock] = useState(false)
  const pending = pendingPath !== null
  const blocked = pending || conv.busy
  const send = useAnswer(id, run, blocked)
  const showRepoName = !conv.bound && !conv.confirmed && !conv.project && conv.access.editor
  const mock = conv.mockUI && mockComesFirst(conv, skipMock)
  return (
    <div className="grid gap-4">
      {showRepoName && (
        <RepoNameCard
          id={id}
          suggestedName={conv.suggestedRepoName || "new-project"}
          confirmed={Boolean(conv.repoConfirmed)}
          githubOwner={conv.githubOwner}
          value={name}
          onValueChange={onNameChange}
          disabled={blocked}
          saving={pendingPath === `/api/c/${id}/repo-name`}
          run={run}
        />
      )}
      {conv.mockUI && mock ? (
        <MockUIStudio
          id={id}
          mockUI={conv.mockUI}
          canApprove={conv.access.acceptor}
          disabled={blocked}
          run={run}
          onSendFeedback={(text) => send({ text }, "Sent UI feedback.")}
          onSkipToPlan={() => setSkipMock(true)}
        />
      ) : (
        <Plan d={conv} id={id} pending={pending} confirming={pendingPath === `/api/c/${id}/confirm`} run={run} name={name} onNameChange={onNameChange} framed={false} />
      )}
    </div>
  )
}
