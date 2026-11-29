import { ArrowLeft, ArrowRight, ListBullets, X } from "@phosphor-icons/react"
import { Link, useSearchParams } from "react-router"

import type { LogsPage } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ScrollRegion } from "@/components/scroll-region"
import { Tile } from "@/components/ui-kit"
import { formatNumber, formatTime } from "@/lib/format"
import { usePage } from "@/lib/use-page"
import { ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"

const PAGE_SIZE = 50

const tip = "The factory's event log across every conversation on this project, newest first. Filter by conversation or by kind of event."

const selectClass =
  "bg-background focus-visible:border-ring focus-visible:ring-ring/30 h-9 min-w-0 max-w-full rounded-lg border px-2.5 text-sm outline-none focus-visible:ring-[2px]"

export function ProjectLogsPage() {
  const product = useProjectName()
  const [params, setParams] = useSearchParams()
  const conversation = params.get("conversation") ?? ""
  const kind = params.get("kind") ?? ""
  const offset = Math.max(0, Number(params.get("offset")) || 0)

  const query = new URLSearchParams({ limit: String(PAGE_SIZE), offset: String(offset) })
  if (conversation) query.set("conversation", conversation)
  if (kind) query.set("kind", kind)
  const page = usePage<LogsPage>(`${projectApi(product, "logs")}?${query.toString()}`)

  const update = (changes: Record<string, string>) => {
    const next = new URLSearchParams(params)
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, v)
      else next.delete(k)
    }
    setParams(next, { replace: true })
  }

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const from = d.total === 0 ? 0 : d.offset + 1
          const to = d.offset + d.rows.length
          return (
            <ProjectPageFrame product={product} title="Logs" description="Run event logs across the conversations of this project.">
              <Tile
                id="project-logs"
                info={tip}
                title="Events"
                icon={<ListBullets aria-hidden />}
                action={
                  <span className="text-muted-foreground text-xs tabular-nums" aria-live="polite">
                    {d.total === 0 ? "No events" : `${formatNumber(from)}–${formatNumber(to)} of ${formatNumber(d.total)}`}
                  </span>
                }
              >
                <div className="flex flex-wrap items-center gap-2">
                  <label className="flex items-center gap-2 text-xs">
                    <span className="text-muted-foreground">Conversation</span>
                    <select
                      className={selectClass}
                      value={conversation}
                      onChange={(e) => update({ conversation: e.target.value, offset: "" })}
                      aria-label="Filter by conversation"
                    >
                      <option value="">All conversations</option>
                      {d.conversations.map((c) => (
                        <option key={c.id} value={c.id}>
                          {c.title} ({formatNumber(c.count)})
                        </option>
                      ))}
                    </select>
                  </label>
                  <label className="flex items-center gap-2 text-xs">
                    <span className="text-muted-foreground">Kind</span>
                    <select className={selectClass} value={kind} onChange={(e) => update({ kind: e.target.value, offset: "" })} aria-label="Filter by kind of event">
                      <option value="">All kinds</option>
                      {d.kinds.map((k) => (
                        <option key={k.kind} value={k.kind}>
                          {k.kind} ({formatNumber(k.count)})
                        </option>
                      ))}
                    </select>
                  </label>
                  {(conversation || kind) && (
                    <Button type="button" variant="ghost" size="sm" onClick={() => update({ conversation: "", kind: "", offset: "" })}>
                      <X aria-hidden /> Clear filters
                    </Button>
                  )}
                </div>

                {d.rows.length === 0 ? (
                  <p className="text-muted-foreground py-6 text-center text-sm">
                    {d.conversations.length === 0 ? "This project has no conversations yet, so there is nothing to log." : "No events match these filters."}
                  </p>
                ) : (
                  <ScrollRegion label="Event log" className="rounded-lg border">
                    <table className="w-full text-sm">
                      <thead>
                        <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                          <th scope="col" className="px-3 py-2 font-medium">When</th>
                          <th scope="col" className="px-3 py-2 font-medium">Conversation</th>
                          <th scope="col" className="px-3 py-2 font-medium">Event</th>
                          <th scope="col" className="px-3 py-2 font-medium">Where</th>
                          <th scope="col" className="px-3 py-2 font-medium">What</th>
                        </tr>
                      </thead>
                      <tbody className="divide-y">
                        {d.rows.map((r) => (
                          <tr key={`${r.request}-${r.seq}`} className="align-top">
                            <td className="px-3 py-2 text-xs whitespace-nowrap tabular-nums">{formatTime(r.ts)}</td>
                            <td className="max-w-56 px-3 py-2">
                              <Link to={`/c/${r.request}/evidence/logs`} className="line-clamp-1 text-xs font-medium hover:underline">
                                {r.title}
                              </Link>
                              <span className="text-muted-foreground font-mono text-[0.6875rem]">{r.request}</span>
                            </td>
                            <td className="px-3 py-2">
                              <Badge variant="outline" className="font-mono text-[0.6875rem]">
                                {r.kind}
                              </Badge>
                            </td>
                            <td className="text-muted-foreground px-3 py-2 text-xs">{[r.lane, r.role, r.step].filter(Boolean).join(" · ")}</td>
                            <td className="max-w-xl px-3 py-2 text-xs break-words">{r.summary}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </ScrollRegion>
                )}

                {d.total > PAGE_SIZE && (
                  <div className="flex items-center justify-between gap-2">
                    <Button type="button" variant="outline" size="sm" disabled={d.offset === 0} onClick={() => update({ offset: String(Math.max(0, d.offset - PAGE_SIZE)) })}>
                      <ArrowLeft aria-hidden /> Newer
                    </Button>
                    <Button type="button" variant="outline" size="sm" disabled={to >= d.total} onClick={() => update({ offset: String(d.offset + PAGE_SIZE) })}>
                      Older <ArrowRight aria-hidden />
                    </Button>
                  </div>
                )}
              </Tile>
            </ProjectPageFrame>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
