import { ArrowLeft, ArrowRight, X } from "@phosphor-icons/react"
import { Link, useSearchParams } from "react-router"

import type { LogsPage, ProjectLogRow } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { Outcome, type OutcomeTone } from "@/components/project/outcome"
import { Chips } from "@/components/ui-kit"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatAgo, formatNumber, formatTime } from "@/lib/format"
import { plainTitle } from "@/lib/text"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"
import { Tip } from "@/components/optics/tooltip"

const PAGE_SIZE = 50

const selectClass =
  "bg-background focus-visible:border-ring focus-visible:ring-ring/30 h-9 min-w-0 max-w-full rounded-lg border px-2.5 text-sm outline-none focus-visible:ring-[2px]"

/** The event kinds that mean something went wrong or stopped, so they come first as filters and carry the kerb. */
const trouble: Record<string, { tone: OutcomeTone; label: string }> = {
  problem: { tone: "danger", label: "Problem" },
  "request-blocked": { tone: "danger", label: "Blocked" },
  "lane-parked": { tone: "warning", label: "Part parked" },
  "send-back": { tone: "warning", label: "Sent back" },
}

const done: Record<string, string> = { delivered: "Delivered", merged: "Merged", "lane-done": "Part finished" }

function kindLook(kind: string): { tone: OutcomeTone; label: string } {
  const bad = trouble[kind]
  if (bad) return bad
  const ok = done[kind]
  if (ok) return { tone: "success", label: ok }
  const words = kind.replace(/-/g, " ")
  return { tone: "neutral", label: words.charAt(0).toUpperCase() + words.slice(1) }
}

function EventRow({ r, detailed }: { r: ProjectLogRow; detailed: boolean }) {
  const look = kindLook(r.kind)
  const where = [r.lane, r.role, r.step].filter(Boolean).join(" · ")
  return (
    <li className="relative grid items-start gap-x-6 gap-y-1 py-3 pr-1 pl-1 sm:grid-cols-[6.5rem_9rem_minmax(0,1fr)_auto]">
      {look.tone === "danger" && <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />}
      <Tip label={formatTime(r.ts)}>
        <time dateTime={new Date(r.ts * 1000).toISOString()} className={cn("text-muted-foreground text-sm tabular-nums", look.tone === "danger" && "pl-4")}>
          {formatAgo(r.ts)}
        </time>
      </Tip>
      {look.tone === "neutral" ? <span className="text-muted-foreground text-sm">{look.label}</span> : <Outcome tone={look.tone}>{look.label}</Outcome>}
      <div className="min-w-0">
        <p className="text-sm break-words text-pretty">{r.summary || "No details recorded."}</p>
        <p className="text-muted-foreground text-xs">
          {plainTitle(r.title)}
          {detailed && where ? ` · ${where}` : ""}
          {detailed && <span className="font-mono"> · {r.request}</span>}
        </p>
      </div>
      <Link to={`/c/${r.request}/evidence/logs`} className="text-primary inline-flex items-center gap-1 text-sm font-medium underline-offset-4 hover:underline">
        View logs <ArrowRight className="size-4" aria-hidden />
      </Link>
    </li>
  )
}

export function ProjectLogsPage() {
  useTopBarViewSwitch()
  const project = useProjectName()
  const detailed = useDetailed()
  const [params, setParams] = useSearchParams()
  const conversation = params.get("conversation") ?? ""
  const kind = params.get("kind") ?? ""
  const offset = Math.max(0, Number(params.get("offset")) || 0)

  const query = new URLSearchParams({ limit: String(PAGE_SIZE), offset: String(offset) })
  if (conversation) query.set("conversation", conversation)
  if (kind) query.set("kind", kind)
  const page = usePage<LogsPage>(`${projectApi(project, "logs")}?${query.toString()}`)

  const update = (changes: Record<string, string>) => {
    const next = new URLSearchParams(params)
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, v)
      else next.delete(k)
    }
    setParams(next, { replace: true })
  }

  if (isTeamOnly(page)) return <TeamOnlyPage project={project} />

  return (
    <PageBody>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const from = d.total === 0 ? 0 : d.offset + 1
          const to = d.offset + d.rows.length
          const problemKinds = d.kinds.filter((k) => trouble[k.kind])
          return (
            <ProjectPageFrame project={project} title="Logs" description="What the factory did on this project, newest first.">
              <div className="space-y-4">
                <div className="flex flex-wrap items-center gap-2">
                  {problemKinds.length > 0 && (
                    <Chips
                      label="Show"
                      value={kind}
                      onChange={(v) => update({ kind: v, offset: "" })}
                      options={[{ value: "", label: "Everything", count: undefined }, ...problemKinds.map((k) => ({ value: k.kind, label: trouble[k.kind]!.label, count: k.count }))]}
                    />
                  )}
                  <label className="flex items-center gap-2 text-sm">
                    <span className="text-muted-foreground">Conversation</span>
                    <select className={selectClass} value={conversation} onChange={(e) => update({ conversation: e.target.value, offset: "" })} aria-label="Filter by conversation">
                      <option value="">All conversations</option>
                      {d.conversations.map((c) => (
                        <option key={c.id} value={c.id}>
                          {plainTitle(c.title)} ({formatNumber(c.count)})
                        </option>
                      ))}
                    </select>
                  </label>
                  {detailed && (
                    <label className="flex items-center gap-2 text-sm">
                      <span className="text-muted-foreground">Kind</span>
                      <select className={selectClass} value={kind} onChange={(e) => update({ kind: e.target.value, offset: "" })} aria-label="Filter by kind of event">
                        <option value="">All kinds</option>
                        {d.kinds.map((k) => (
                          <option key={k.kind} value={k.kind}>
                            {kindLook(k.kind).label} ({formatNumber(k.count)})
                          </option>
                        ))}
                      </select>
                    </label>
                  )}
                  {(conversation || kind) && (
                    <Button type="button" variant="ghost" size="sm" onClick={() => update({ conversation: "", kind: "", offset: "" })}>
                      <X aria-hidden /> Clear filters
                    </Button>
                  )}
                  <span className="text-muted-foreground ml-auto text-sm tabular-nums" aria-live="polite">
                    {d.total === 0 ? "No events" : `${formatNumber(from)}–${formatNumber(to)} of ${formatNumber(d.total)}`}
                  </span>
                </div>

                {d.rows.length === 0 ? (
                  <p className="text-muted-foreground py-8 text-center text-sm text-pretty">
                    {d.conversations.length === 0 ? "This project has no conversations yet, so there is nothing to log. Start a conversation to see events here." : "No events match these filters. Clear the filters to see everything."}
                  </p>
                ) : (
                  <ul className="divide-y border-y" aria-label="Events">
                    {d.rows.map((r) => (
                      <EventRow key={`${r.request}-${r.seq}`} r={r} detailed={detailed} />
                    ))}
                  </ul>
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
              </div>
            </ProjectPageFrame>
          )
        }}
      </Loaded>
    </PageBody>
  )
}
