import { ArrowClockwise, Broom, ChatsCircle, HardDrives } from "@phosphor-icons/react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { StoragePage } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { Tip } from "@/components/optics/tooltip"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { DataTable } from "@/components/telemetry/tables"
import { plural } from "@/components/telemetry/section"
import { MetricCell, MetricRow, Tile } from "@/components/ui-kit"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatNumber } from "@/lib/format"
import { useLanding } from "@/lib/landing"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { formatBytes, ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"

const keptAsProof = "Worktrees, evidence and records are the proof of what the factory did, so they are not cleared here. Deleting the project removes them."

export function ProjectStoragePage() {
  useTopBarViewSwitch()
  const project = useProjectName()
  const landing = useLanding()
  const detailed = useDetailed()
  const page = usePage<StoragePage>(projectApi(project, "storage"))

  const clearCache = async (): Promise<boolean> => {
    try {
      const res = await api.post<{ notice: string }>(projectApi(project, "storage/cleanup"), { target: "caches" })
      toast.success(res.notice || "Cleared the build cache.")
      page.refetch()
      return true
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not clear the build cache.")
      return false
    }
  }

  if (isTeamOnly(page)) return <TeamOnlyPage project={project} />

  return (
    <PageBody>
      <ProjectPageFrame
        project={project}
        title="Storage"
        actions={
          <Button type="button" variant="ghost" onClick={page.refetch}>
            <ArrowClockwise aria-hidden /> Measure again
          </Button>
        }
      >
        <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
          {(d) => {
            const rows = d.items.filter((i) => detailed || i.bytes > 0 || i.key === "caches").sort((a, b) => b.bytes - a.bytes)
            const largest = Math.max(1, ...rows.map((i) => i.bytes))
            return (
              <div className="grid gap-4">
                {d.partial && (
                  <Alert>
                    <HardDrives aria-hidden />
                    <AlertTitle>These sizes are partial</AlertTitle>
                    <AlertDescription>Measuring took longer than allowed. Measure again to retry.</AlertDescription>
                  </Alert>
                )}

                <Tile id="storage-disk" title="Disk">
                  <MetricRow label="Disk space" className={cn("[&>*]:border-b-0", d.diskTotal === 0 && "grid-cols-1")}>
                    <MetricCell label="Used" value={formatBytes(d.total)} hint="by this project" />
                    {d.diskTotal > 0 && <MetricCell label="Free" value={formatBytes(d.diskFree)} hint={`of ${formatBytes(d.diskTotal)}`} />}
                  </MetricRow>
                </Tile>

                <Tile id="storage-folders" title="Folders" info={keptAsProof}>
                  <ul className="-mx-2 flex flex-col">
                    {rows.map((it) => {
                      const empty = it.bytes === 0
                      return (
                        <li key={it.key} className={cn("relative flex min-h-10 items-center gap-4 rounded-md px-2 py-1 text-sm", empty && "text-muted-foreground")}>
                          <span aria-hidden className="bg-foreground/[0.07] pointer-events-none absolute inset-y-0 left-0 rounded-md" style={{ width: `${(it.bytes / largest) * 100}%` }} />
                          <span className="relative flex min-w-0 flex-1 items-center gap-3">
                            <Tip
                              label={
                                <>
                                  {it.detail}
                                  {it.blocked && ` ${it.blocked}`}
                                </>
                              }
                            >
                              <span tabIndex={0} className="focus-visible:ring-ring/50 min-w-0 truncate rounded font-medium outline-none focus-visible:ring-2">
                                {it.label}
                              </span>
                            </Tip>
                            {it.key === "caches" && (
                              <Tip label={it.cleanable ? undefined : it.blocked}>
                                <span className="inline-flex">
                                  <Confirm
                                    trigger={
                                      <Button type="button" variant="ghost" size="sm" disabled={!it.cleanable}>
                                        <Broom aria-hidden /> Clear cache
                                      </Button>
                                    }
                                    title="Clear the build cache?"
                                    description="This removes the compiler cache this project's runs share. Nothing is lost: the next run rebuilds it, a little slower."
                                    confirmLabel="Clear cache"
                                    onConfirm={clearCache}
                                  />
                                </span>
                              </Tip>
                            )}
                          </span>
                          <span className="text-muted-foreground relative w-24 shrink-0 text-right text-xs tabular-nums max-sm:hidden">{plural(it.files, "file")}</span>
                          <span className="relative w-20 shrink-0 text-right tabular-nums">{formatBytes(it.bytes)}</span>
                        </li>
                      )
                    })}
                  </ul>
                </Tile>

                {detailed && (
                  <Tile id="storage-conversations" title="Conversations" meta={formatNumber(d.conversations.length)}>
                    {d.conversations.length === 0 ? (
                      <p className="text-muted-foreground flex items-center gap-2 text-sm">
                        <ChatsCircle className="size-4" aria-hidden /> No conversations yet
                      </p>
                    ) : (
                      <DataTable
                        label="Storage by conversation"
                        rows={d.conversations}
                        rowKey={(c) => c.id}
                        columns={[
                          {
                            head: "Conversation",
                            cell: (c) => (
                              <Tip label={<span className="font-mono">{c.id}</span>}>
                                <Link to={landing(c.id)} className="hover:underline">
                                  {c.title}
                                </Link>
                              </Tip>
                            ),
                          },
                          { head: "Size", align: "right", cell: (c) => formatBytes(c.bytes) },
                        ]}
                      />
                    )}
                  </Tile>
                )}
              </div>
            )
          }}
        </Loaded>
      </ProjectPageFrame>
    </PageBody>
  )
}
