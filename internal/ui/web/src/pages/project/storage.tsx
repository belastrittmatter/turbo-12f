import { ArrowClockwise, Broom, HardDrives } from "@phosphor-icons/react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { StoragePage } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { DataTable } from "@/components/telemetry/tables"
import { Headline, plural } from "@/components/telemetry/section"
import { Meter } from "@/components/ui-kit"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatNumber } from "@/lib/format"
import { usePage } from "@/lib/use-page"
import { formatBytes, ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"

export function ProjectStoragePage() {
  useTopBarViewSwitch()
  const project = useProjectName()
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
        description="Disk space this project takes in the factory's state home."
        actions={
          <Button type="button" variant="outline" onClick={page.refetch}>
            <ArrowClockwise aria-hidden /> Measure again
          </Button>
        }
      >
        <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
          {(d) => {
            const largest = Math.max(1, ...d.items.map((i) => i.bytes))
            const rows = d.items.filter((i) => detailed || i.bytes > 0 || i.key === "caches").sort((a, b) => b.bytes - a.bytes)
            return (
              <div>
                <Headline>
                  This project uses <strong>{formatBytes(d.total)}</strong>
                  {d.diskTotal > 0 && (
                    <>
                      . The disk has <strong>{formatBytes(d.diskFree)}</strong> free of {formatBytes(d.diskTotal)}
                    </>
                  )}
                  .
                </Headline>

                {d.partial && (
                  <Alert className="mb-6">
                    <HardDrives aria-hidden />
                    <AlertTitle>These sizes are partial</AlertTitle>
                    <AlertDescription>Measuring took longer than allowed, so some folders are undercounted. Press Measure again to retry.</AlertDescription>
                  </Alert>
                )}

                <section aria-labelledby="storage-breakdown" className="mb-10">
                  <h2 id="storage-breakdown" className="mb-3 text-lg font-semibold">
                    What takes the space
                  </h2>
                  <ul className="divide-y border-y">
                    {rows.map((it) => (
                      <li key={it.key} className="grid gap-x-6 gap-y-2 py-3.5 sm:grid-cols-[minmax(0,1fr)_14rem_8rem] sm:items-center">
                        <div className="min-w-0">
                          <p className="text-sm font-medium">{it.label}</p>
                          <p className="text-muted-foreground text-sm text-pretty">{it.detail}</p>
                          {it.blocked && <p className="text-muted-foreground mt-0.5 text-xs">{it.blocked}</p>}
                        </div>
                        <div className="space-y-1">
                          <Meter value={it.bytes} max={largest} tone="bg-info" />
                          <p className="text-muted-foreground text-xs tabular-nums">
                            {formatBytes(it.bytes)}, {plural(it.files, "file")}
                          </p>
                        </div>
                        <div className="sm:text-right">
                          {it.key === "caches" && (
                            <Confirm
                              trigger={
                                <Button type="button" variant="outline" size="sm" disabled={!it.cleanable}>
                                  <Broom aria-hidden /> Clear cache
                                </Button>
                              }
                              title="Clear the build cache?"
                              description="This removes the compiler cache this project's runs share. Nothing is lost: the next run rebuilds it, a little slower."
                              confirmLabel="Clear cache"
                              onConfirm={clearCache}
                            />
                          )}
                        </div>
                      </li>
                    ))}
                  </ul>
                  <p className="text-muted-foreground mt-3 max-w-2xl text-sm text-pretty">
                    Worktrees, evidence and records are the factory's proof of what it did, so they are not cleared here. Deleting the project removes them.
                  </p>
                </section>

                {detailed && (
                  <section aria-labelledby="storage-conversations" className="space-y-3">
                    <h2 id="storage-conversations" className="text-lg font-semibold">
                      By conversation
                    </h2>
                    {d.conversations.length === 0 ? (
                      <p className="text-muted-foreground text-sm">No conversations in this project yet.</p>
                    ) : (
                      <DataTable
                        label="Storage by conversation"
                        rows={d.conversations}
                        rowKey={(c) => c.id}
                        columns={[
                          {
                            head: "Conversation",
                            cell: (c) => (
                              <span className="block min-w-0">
                                <Link to={`/c/${c.id}`} className="hover:underline">
                                  {c.title}
                                </Link>
                                <span className="text-muted-foreground block font-mono text-xs font-normal">{c.id}</span>
                              </span>
                            ),
                          },
                          { head: "Size", align: "right", cell: (c) => formatBytes(c.bytes) },
                        ]}
                      />
                    )}
                    <p className="text-muted-foreground text-sm tabular-nums">
                      {formatNumber(d.conversations.length)} {d.conversations.length === 1 ? "conversation" : "conversations"} in total.
                    </p>
                  </section>
                )}
              </div>
            )
          }}
        </Loaded>
      </ProjectPageFrame>
    </PageBody>
  )
}
