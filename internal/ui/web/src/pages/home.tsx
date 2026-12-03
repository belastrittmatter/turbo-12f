import { useMemo, useState } from "react"
import { useSearchParams } from "react-router"

import type { Home } from "@/api/types"
import { type Agent } from "@/components/agent-tile"
import { ConnectProjectDialog } from "@/components/connect-project-dialog"
import { Loaded, PageSkeleton } from "@/components/page"
import { PromptBar } from "@/components/prompt-bar"
import { type RepoTarget } from "@/components/repo-picker"
import { fetchHome } from "@/lib/home"
import { useSendGate } from "@/components/connect-gate"
import { useApp } from "@/lib/store"
import { useTeamScope } from "@/lib/team-scope"
import { usePage } from "@/lib/use-page"

export function HomePage() {
  const cachedHome = useApp((s) => s.home)
  const fetched = usePage<Home>("/api/home", 15000, { initial: cachedHome, load: fetchHome })
  const seen = useApp((s) => s.seen)
  const early = useMemo<Home | null>(() => (seen.length > 0 ? { requests: [], projects: seen, seen, inbox: [], testing: [], projectStats: [] } : null), [seen])
  const page = { ...fetched, data: cachedHome ?? fetched.data ?? early }
  const agent = usePage<Agent>("/api/agent")
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [params] = useSearchParams()
  const initialProject = params.get("project") ?? undefined
  const [connectOpen, setConnectOpen] = useState(false)
  const [connectMode, setConnectMode] = useState<"github" | "init">("github")
  const scope = useTeamScope()
  const sendReason = useSendGate(scope.current?.slug)
  const [createdTarget, setCreatedTarget] = useState<RepoTarget | null>(null)

  return (
    <div className="flex min-h-full flex-col px-4 py-8 md:px-6">
      <div className="mx-auto my-auto w-full max-w-3xl">
        <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
          {(d) => {
            return (
              <div className="w-full space-y-6">
                <h1 className="text-3xl leading-tight font-semibold text-balance md:text-4xl">What would you like to build?</h1>

                <PromptBar
                  key={initialProject ?? ""}
                  mode="new"
                  projects={d.projects}
                  team={scope.current?.slug}
                  projectRepos={d.projectRepos}
                  projectMaxIssues={d.projectMaxIssues}
                  maxIssues={d.maxIssues}
                  operator={operator}
                  disabled={Boolean(sendReason)}
                  disabledReason={sendReason}
                  agent={agent.data}
                  onAgentSaved={() => agent.refetch()}
                  initialProject={initialProject}
                  targetOverride={createdTarget}
                  onTargetOverrideConsumed={() => setCreatedTarget(null)}
                  onConnectProject={() => {
                    setConnectMode("github")
                    setConnectOpen(true)
                  }}
                  onCreateProject={() => {
                    setConnectMode("init")
                    setConnectOpen(true)
                  }}
                />

                <ConnectProjectDialog
                  open={connectOpen}
                  onOpenChange={setConnectOpen}
                  initialMode={connectMode}
                  connectedProjects={d.seen.length > 0 ? d.seen : d.projects}
                  defaultTeam={scope.current?.slug}
                  onCreated={(name) => {
                    setCreatedTarget({ kind: "project", project: name })
                    page.refetch()
                  }}
                />
              </div>
            )
          }}
        </Loaded>
      </div>
    </div>
  )
}
