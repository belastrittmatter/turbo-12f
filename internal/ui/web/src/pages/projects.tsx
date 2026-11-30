import { FolderPlus, Plus } from "@phosphor-icons/react"
import { useState } from "react"

import type { Home } from "@/api/types"
import { ArchivedProjects } from "@/components/all-projects/archived"
import { FinishedList, NeedsList, RunningList } from "@/components/all-projects/lists"
import { readHome, readProjectRows } from "@/components/all-projects/model"
import { ProjectStatusList } from "@/components/all-projects/projects"
import { ConnectProjectDialog } from "@/components/connect-project-dialog"
import { Button } from "@/components/optics/button"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Loaded, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { useSidebarModel } from "@/components/shell/sidebar-model"
import { fetchHome } from "@/lib/home"
import { useApp } from "@/lib/store"
import { useTeamScope } from "@/lib/team-scope"
import { usePage } from "@/lib/use-page"

/** What needs you, what the factory is working on and what is finished, across the projects of the team. Usage numbers live on the Usage page. */
export function ProjectsPageView() {
  const cachedHome = useApp((s) => s.home)
  const fetched = usePage<Home>("/api/home", 15000, { initial: cachedHome, load: fetchHome })
  const page = { ...fetched, data: cachedHome ?? fetched.data }
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const scope = useTeamScope()
  const { drafts } = useSidebarModel()
  const [connectOpen, setConnectOpen] = useState(false)

  const names = [...scope.own.map((name) => ({ name, loose: false })), ...scope.unassigned.map((name) => ({ name, loose: scope.current !== null }))]
  const inScope = new Set(names.map((n) => n.name))

  return (
    <PageBody>
      <PageHeader
        title="All projects"
        description={scope.current ? `What needs you, what the factory is working on, and where each ${scope.current.name} project stands.` : "What needs you, what the factory is working on, and where each project stands."}
        actions={
          operator && (
            <Button type="button" variant="outline" onClick={() => setConnectOpen(true)}>
              <Plus aria-hidden /> Connect or create project
            </Button>
          )
        }
      />
      <Loaded page={page} skeleton={<PageSkeleton rows={4} />}>
        {(d) => {
          const requests = d.requests.filter((r) => !r.project || inScope.has(r.project))
          const keep = new Set(requests.map((r) => r.id))
          const lists = readHome({ requests, inbox: d.inbox.filter((i) => keep.has(i.request)) })
          const rows = readProjectRows(lists, { requests, projectStats: d.projectStats }, names)
          const empty = rows.length === 0 && drafts.length === 0
          return (
            <>
              {empty ? (
                <Empty className="border">
                  <EmptyHeader>
                    <EmptyMedia variant="icon">
                      <FolderPlus />
                    </EmptyMedia>
                    <EmptyTitle>{operator ? "No projects yet" : "No project access yet"}</EmptyTitle>
                    <EmptyDescription>
                      {operator ? "Connect a GitHub repository or create a new project, then start a conversation about it." : "Every conversation belongs to a project. Ask an Operator to create or connect one and give you access."}
                    </EmptyDescription>
                  </EmptyHeader>
                  {operator && (
                    <EmptyContent>
                      <Button type="button" onClick={() => setConnectOpen(true)}>
                        Connect or create project
                      </Button>
                    </EmptyContent>
                  )}
                </Empty>
              ) : (
                <div className="grid items-start gap-x-12 gap-y-9 xl:grid-cols-[minmax(0,1fr)_minmax(0,26rem)]">
                  <div className="min-w-0 space-y-9">
                    <NeedsList rows={lists.needs} />
                    <RunningList rows={lists.running} />
                    <FinishedList rows={lists.finished} />
                    {lists.needs.length + lists.running.length + lists.finished.length === 0 && (
                      <p className="text-muted-foreground text-sm text-pretty">Nothing is waiting on you and nothing is running. Start a conversation to change that.</p>
                    )}
                  </div>
                  <div className="min-w-0 space-y-9">
                    <ProjectStatusList rows={rows} drafts={drafts} />
                    <ArchivedProjects />
                  </div>
                </div>
              )}
            </>
          )
        }}
      </Loaded>
      {operator && page.data && (
        <ConnectProjectDialog
          open={connectOpen}
          onOpenChange={setConnectOpen}
          connectedProjects={page.data.seen.length > 0 ? page.data.seen : page.data.projects}
          defaultTeam={scope.current?.slug}
          onCreated={() => page.refetch()}
        />
      )}
    </PageBody>
  )
}
