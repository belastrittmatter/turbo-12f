import { FolderPlus, Plus } from "@phosphor-icons/react"
import { useState } from "react"

import type { Home } from "@/api/types"
import { type Agent } from "@/components/agent-tile"
import { ConnectProductDialog } from "@/components/connect-product-dialog"
import { Button } from "@/components/optics/button"
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Loaded, PageSkeleton } from "@/components/page"
import { PromptBar } from "@/components/prompt-bar"
import { type RepoTarget } from "@/components/repo-picker"
import { fetchHome } from "@/lib/home"
import { useApp } from "@/lib/store"
import { usePage } from "@/lib/use-page"

export function HomePage() {
  const cachedHome = useApp((s) => s.home)
  const fetched = usePage<Home>("/api/home", 15000, { initial: cachedHome, load: fetchHome })
  const page = { ...fetched, data: cachedHome ?? fetched.data }
  const agent = usePage<Agent>("/api/agent")
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [connectOpen, setConnectOpen] = useState(false)
  const [connectMode, setConnectMode] = useState<"github" | "init">("github")
  const [createdTarget, setCreatedTarget] = useState<RepoTarget | null>(null)

  return (
    <div className="mx-auto flex min-h-[calc(100dvh-3rem)] w-full max-w-3xl flex-col justify-center px-4 py-8 md:px-6">
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <div className="w-full space-y-6">
            <header className="space-y-2 text-center">
              <h1 className="font-serif text-4xl leading-tight tracking-tight text-balance md:text-5xl">
                What would you like to build?
              </h1>
              <p className="text-muted-foreground text-sm text-pretty">
                Start a conversation, attach files or issues, and let the factory plan and build it.
              </p>
            </header>

            {d.seen.length === 0 && d.products.length === 0 && d.productStats.length === 0 && (
              operator ? (
                <Empty className="border">
                  <EmptyHeader>
                    <EmptyMedia variant="icon">
                      <FolderPlus />
                    </EmptyMedia>
                    <EmptyTitle>Connect your first repository</EmptyTitle>
                    <EmptyDescription>Every product is backed by a Git repository. Connect a GitHub repository or initialize a new starter repository before starting a conversation.</EmptyDescription>
                  </EmptyHeader>
                  <EmptyContent>
                    <div className="flex flex-wrap justify-center gap-2">
                      <Button
                        type="button"
                        onClick={() => {
                          setConnectMode("github")
                          setConnectOpen(true)
                        }}
                      >
                        <Plus aria-hidden /> Connect GitHub repo
                      </Button>
                      <Button
                        type="button"
                        variant="outline"
                        onClick={() => {
                          setConnectMode("init")
                          setConnectOpen(true)
                        }}
                      >
                        <FolderPlus aria-hidden /> Create new project
                      </Button>
                    </div>
                  </EmptyContent>
                </Empty>
              ) : (
                <Empty className="border">
                  <EmptyHeader>
                    <EmptyMedia variant="icon">
                      <FolderPlus />
                    </EmptyMedia>
                    <EmptyTitle>No product access yet</EmptyTitle>
                    <EmptyDescription>Every conversation belongs to a repository-backed product. Ask an Operator to connect a repository and grant you access.</EmptyDescription>
                  </EmptyHeader>
                </Empty>
              )
            )}

            {(d.products.length > 0 || operator) && (
              <div className="space-y-2">
                <PromptBar
                  mode="new"
                  products={d.products}
                  productRepos={d.productRepos}
                  productMaxIssues={d.productMaxIssues}
                  maxIssues={d.maxIssues}
                  operator={operator}
                  agent={agent.data}
                  onAgentSaved={() => agent.refetch()}
                  targetOverride={createdTarget}
                  onTargetOverrideConsumed={() => setCreatedTarget(null)}
                  onConnectProduct={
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
                {d.products.length === 0 && !createdTarget && (
                  <p className="text-muted-foreground text-center text-xs">
                    No project selected — starting below creates a local draft project automatically and suggests a GitHub repository name you can confirm or edit.
                  </p>
                )}
              </div>
            )}

            {operator && (
              <ConnectProductDialog
                open={connectOpen}
                onOpenChange={setConnectOpen}
                initialMode={connectMode}
                connectedProducts={d.seen.length > 0 ? d.seen : d.products}
                onCreated={(name) => {
                  setCreatedTarget({ kind: "product", product: name })
                  page.refetch()
                }}
              />
            )}
          </div>
        )}
      </Loaded>
    </div>
  )
}
