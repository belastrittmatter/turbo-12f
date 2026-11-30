import { FolderPlus } from "@phosphor-icons/react"
import { useMemo, useState } from "react"
import { Link, useSearchParams } from "react-router"

import type { Home } from "@/api/types"
import { type Agent } from "@/components/agent-tile"
import { ConnectProjectDialog } from "@/components/connect-project-dialog"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Loaded, PageSkeleton } from "@/components/page"
import { PromptBar } from "@/components/prompt-bar"
import { type RepoTarget } from "@/components/repo-picker"
import { fetchHome } from "@/lib/home"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"

export function HomePage() {
  const cachedHome = useApp((s) => s.home)
  const fetched = usePage<Home>("/api/home", 15000, { initial: cachedHome, load: fetchHome })
  const seen = useApp((s) => s.seen)
  // /api/home can take seconds on a large workspace; the light project list lets the composer appear meanwhile.
  const early = useMemo<Home | null>(() => (seen.length > 0 ? { requests: [], projects: seen, seen, inbox: [], testing: [], projectStats: [] } : null), [seen])
  const page = { ...fetched, data: cachedHome ?? fetched.data ?? early }
  const agent = usePage<Agent>("/api/agent")
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [params] = useSearchParams()
  const initialProject = params.get("project") ?? undefined
  const [connectOpen, setConnectOpen] = useState(false)
  const [connectMode, setConnectMode] = useState<"github" | "init">("github")
  const [createdTarget, setCreatedTarget] = useState<RepoTarget | null>(null)

  return (
    <div className="mx-auto w-full max-w-3xl px-4 py-8 md:px-6 md:py-[12vh]">
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          return (
            <div className="w-full space-y-6">
              <header className="space-y-2">
                <h1 className="text-3xl leading-tight font-semibold text-balance md:text-4xl">What would you like to build?</h1>
                <p className="text-muted-foreground text-sm text-pretty">Start a conversation, attach files or issues, and let the factory plan and build it.</p>
              </header>

              {!operator && d.seen.length === 0 && d.projects.length === 0 && d.projectStats.length === 0 && (
                <Empty className="border">
                  <EmptyHeader>
                    <EmptyMedia variant="icon">
                      <FolderPlus />
                    </EmptyMedia>
                    <EmptyTitle>No project access yet</EmptyTitle>
                    <EmptyDescription>Every conversation belongs to a project. Ask an Operator to create or connect one and grant you access.</EmptyDescription>
                  </EmptyHeader>
                </Empty>
              )}

              {(d.projects.length > 0 || operator) && (
                <PromptBar
                  key={initialProject ?? ""}
                  mode="new"
                  projects={d.projects}
                  projectRepos={d.projectRepos}
                  projectMaxIssues={d.projectMaxIssues}
                  maxIssues={d.maxIssues}
                  operator={operator}
                  agent={agent.data}
                  onAgentSaved={() => agent.refetch()}
                  initialProject={initialProject}
                  targetOverride={createdTarget}
                  onTargetOverrideConsumed={() => setCreatedTarget(null)}
                  onConnectProject={
                    operator
                      ? () => {
                          setConnectMode("github")
                          setConnectOpen(true)
                        }
                      : undefined
                  }
                  onCreateProject={
                    operator
                      ? () => {
                          setConnectMode("init")
                          setConnectOpen(true)
                        }
                      : undefined
                  }
                />
              )}

              {d.requests.length > 0 && (
                <p className="text-muted-foreground text-sm">
                  Already started something? Find it under{" "}
                  <Link to="/projects" className="text-foreground focus-visible:ring-ring/50 rounded-sm underline underline-offset-4 outline-none focus-visible:ring-2">
                    All projects
                  </Link>
                  .
                </p>
              )}

              {operator && (
                <ConnectProjectDialog
                  open={connectOpen}
                  onOpenChange={setConnectOpen}
                  initialMode={connectMode}
                  connectedProjects={d.seen.length > 0 ? d.seen : d.projects}
                  onCreated={(name) => {
                    setCreatedTarget({ kind: "project", project: name })
                    page.refetch()
                  }}
                />
              )}
            </div>
          )
        }}
      </Loaded>
    </div>
  )
}
