import { ArrowClockwise, Broom, HardDrives } from "@phosphor-icons/react"
import { Link } from "react-router"

import { api } from "@/api/client"
import type { StoragePage } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ScrollRegion } from "@/components/scroll-region"
import { Meter, Tile } from "@/components/ui-kit"
import { formatNumber } from "@/lib/format"
import { usePage } from "@/lib/use-page"
import { formatBytes, ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"

const tips = {
  breakdown: "What this project occupies in the factory's state home, by kind. Sizes are disk blocks actually allocated.",
  conversations: "Records, evidence and verification checkouts per conversation, largest first.",
}

export function ProjectStoragePage() {
  const project = useProjectName()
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

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const largest = Math.max(1, ...d.items.map((i) => i.bytes))
          return (
            <ProjectPageFrame
              project={project}
              title="Storage"
              description="Disk space this project takes in the factory's state home."
              actions={
                <Button type="button" variant="outline" size="sm" onClick={page.refetch}>
                  <ArrowClockwise aria-hidden /> Recalculate
                </Button>
              }
            >
              <div className="space-y-4">
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                  <div className="bg-card rounded-xl border p-4 shadow-xs">
                    <p className="text-muted-foreground text-sm">Used by this project</p>
                    <p className="mt-1 text-2xl font-semibold tabular-nums">{formatBytes(d.total)}</p>
                  </div>
                  <div className="bg-card rounded-xl border p-4 shadow-xs">
                    <p className="text-muted-foreground text-sm">Free on this disk</p>
                    <p className="mt-1 text-2xl font-semibold tabular-nums">{d.diskTotal > 0 ? formatBytes(d.diskFree) : "unknown"}</p>
                    {d.diskTotal > 0 && <p className="text-muted-foreground text-xs">of {formatBytes(d.diskTotal)}</p>}
                  </div>
                  <div className="bg-card rounded-xl border p-4 shadow-xs">
                    <p className="text-muted-foreground text-sm">Conversations</p>
                    <p className="mt-1 text-2xl font-semibold tabular-nums">{formatNumber(d.conversations.length)}</p>
                  </div>
                </div>

                {d.partial && (
                  <Alert>
                    <HardDrives aria-hidden />
                    <AlertTitle>Sizes are partial</AlertTitle>
                    <AlertDescription>Measuring took longer than the time allowed, so some folders are undercounted. Recalculate to try again.</AlertDescription>
                  </Alert>
                )}

                <Tile id="storage-breakdown" info={tips.breakdown} title="Breakdown" icon={<HardDrives aria-hidden />}>
                  <ul className="divide-y rounded-lg border">
                    {d.items.map((it) => (
                      <li key={it.key} className="grid gap-2 px-3.5 py-3 sm:grid-cols-[minmax(0,1fr)_14rem_auto] sm:items-center">
                        <div className="min-w-0">
                          <p className="text-sm font-medium">{it.label}</p>
                          <p className="text-muted-foreground text-xs">{it.detail}</p>
                          {it.blocked && <p className="text-muted-foreground mt-0.5 text-xs">{it.blocked}</p>}
                        </div>
                        <div className="space-y-1">
                          <Meter value={it.bytes} max={largest} tone="bg-blue-500" />
                          <p className="text-muted-foreground text-xs tabular-nums">
                            {formatBytes(it.bytes)} · {formatNumber(it.files)} file{it.files === 1 ? "" : "s"}
                          </p>
                        </div>
                        <div className="sm:w-32 sm:text-right">
                          {it.key === "caches" && (
                            <Confirm
                              trigger={
                                <Button type="button" variant="outline" size="xs" disabled={!it.cleanable}>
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
                  <p className="text-muted-foreground text-xs">
                    Worktrees, evidence and records are the factory's proof of what it did, so they are not cleared here. Deleting a project removes them.
                  </p>
                </Tile>

                <Tile id="storage-conversations" info={tips.conversations} title="By conversation">
                  {d.conversations.length === 0 ? (
                    <p className="text-muted-foreground text-sm">No conversations on this project yet.</p>
                  ) : (
                    <ScrollRegion label="Storage by conversation" className="max-h-96 overflow-y-auto rounded-lg border">
                      <table className="w-full text-sm tabular-nums">
                        <thead>
                          <tr className="bg-muted/50 text-muted-foreground sticky top-0 text-left text-xs">
                            <th scope="col" className="px-3 py-2 font-medium">Conversation</th>
                            <th scope="col" className="px-3 py-2 text-right font-medium">Size</th>
                          </tr>
                        </thead>
                        <tbody className="divide-y">
                          {d.conversations.map((c) => (
                            <tr key={c.id}>
                              <td className="px-3 py-2">
                                <Link to={`/c/${c.id}`} className="line-clamp-1 text-xs font-medium hover:underline">
                                  {c.title}
                                </Link>
                                <span className="text-muted-foreground font-mono text-[0.6875rem]">{c.id}</span>
                              </td>
                              <td className="px-3 py-2 text-right text-xs">{formatBytes(c.bytes)}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </ScrollRegion>
                  )}
                </Tile>
              </div>
            </ProjectPageFrame>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
