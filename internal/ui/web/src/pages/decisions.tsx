import { useNavigate, useParams } from "react-router"

import type { DecisionsPage } from "@/api/types"
import { BusyBanner, FailedBanner } from "@/components/banners"
import { DecisionsDetailed, DecisionsSimple } from "@/components/evidence/decisions"
import { decisionKind } from "@/components/evidence/summary"
import { Loaded, PageSkeleton } from "@/components/page"
import { RequestFrame } from "@/components/request-frame"
import { useDetailed } from "@/components/view-switch"
import { apiPath, conversationPath } from "@/lib/request-tabs"
import { useApp } from "@/lib/store"
import { useActions } from "@/lib/use-actions"
import { usePage } from "@/lib/use-page"

export function DecisionsTab() {
  const { id = "" } = useParams()
  const navigate = useNavigate()
  const detailed = useDetailed()
  const page = usePage<DecisionsPage>(apiPath(id, "decisions", true), 5000)
  const { pending, run } = useActions(page.refetch)
  const me = useApp((s) => (s.session?.signedIn ? s.session.email : ""))

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const actions = {
            acceptor: d.access.acceptor,
            busy: d.busy,
            confirmed: Boolean(d.confirmed),
            pending,
            run,
            conversation: id,
            onNavigate: (newId: string) => void navigate(conversationPath(newId, "", detailed)),
          }
          return (
            <div className="space-y-4">
              {d.busy && <BusyBanner>The factory is working on your change. This page refreshes by itself.</BusyBanner>}
              <FailedBanner failed={d.failed} />
              {detailed ? (
                <DecisionsDetailed decisions={d.decisions} a={actions} me={me} />
              ) : (
                <DecisionsSimple decisions={d.decisions} a={actions} team={d.decisions.filter((x) => decisionKind(x) === "team").length} />
              )}
            </div>
          )
        }}
      </Loaded>
    </RequestFrame>
  )
}
