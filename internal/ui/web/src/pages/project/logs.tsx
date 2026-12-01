import { ArrowLeft, ArrowRight, CaretRight, ListMagnifyingGlass, X } from "@phosphor-icons/react"
import { Link, useSearchParams } from "react-router"

import type { LogsPage, ProjectLogRow } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Tip } from "@/components/optics/tooltip"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import type { OutcomeTone } from "@/components/project/outcome"
import { toneClasses, type Tone } from "@/components/status"
import { isTeamOnly, TeamOnlyPage } from "@/components/team-only"
import { Chips } from "@/components/ui-kit"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { formatAgo, formatNumber, formatTime } from "@/lib/format"
import { ownerOf } from "@/lib/owners"
import { stepLabel } from "@/lib/steps"
import { plainTitle } from "@/lib/text"
import { usePage } from "@/lib/use-page"
import { cn } from "@/lib/utils"
import { ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"

const PAGE_SIZE = 50

const everything = "__all__"

/** The event kinds that mean something went wrong or stopped, so they come first as filters and carry the kerb. */
const trouble: Record<string, { tone: OutcomeTone; label: string }> = {
  problem: { tone: "danger", label: "Problem" },
  "request-blocked": { tone: "danger", label: "Blocked" },
  "lane-parked": { tone: "warning", label: "Part parked" },
  "send-back": { tone: "warning", label: "Sent back" },
}

const done: Record<string, string> = { delivered: "Delivered", merged: "Merged", "lane-done": "Part finished" }

/** Raw event names that read badly when only capitalised. */
const plainKinds: Record<string, string> = {
  "lane-pr-opened": "Part sent for review",
  "lane-pr-merged": "Part merged",
  "lane-issue-synced": "Part linked to GitHub",
  "decision-outcome": "Decision",
}

const dotTone: Record<OutcomeTone, Tone> = { danger: "danger", warning: "warn", success: "success", info: "info", neutral: "neutral" }

function kindLook(kind: string): { tone: OutcomeTone; label: string } {
  const bad = trouble[kind]
  if (bad) return bad
  const ok = done[kind]
  if (ok) return { tone: "success", label: ok }
  const plain = plainKinds[kind]
  if (plain) return { tone: "neutral", label: plain }
  const words = kind.replace(/-/g, " ").replace(/\blane\b/, "part")
  return { tone: "neutral", label: words.charAt(0).toUpperCase() + words.slice(1) }
}

const keyValue = /^[a-z][a-z0-9_]*=/i

/** Tokens the server prints that say nothing to a reader: a bare true or false, a timestamp as a float. */
const noise = /^(true|false|\d+(\.\d+)?e[+-]?\d+)$/i

/** Keys whose values are times or internal ids: kept in the tooltip, left out of the line. */
const quietKeys = new Set(["started", "ended", "id", "ts", "seq", "at"])

/**
 * The server sends either a sentence or, for events without one, `key=value · key=value`. A sentence is shown as is; the
 * pairs become a short human line (the number and base branch of a pull request, a short commit) and the whole payload
 * moves to the tooltip. A lone id such as `dy-language` is shown in mono.
 */
function describe(summary: string): { text: string; mono: boolean; full?: string } {
  const text = summary.trim()
  if (!text) return { text: "No details recorded.", mono: false }
  const parts = text.split(" · ")
  if (!parts.every((p) => keyValue.test(p))) {
    const kept = parts.filter((p) => !noise.test(p))
    const shown = kept.length > 0 ? kept : parts
    return { text: shown.join(" · "), mono: shown.every((p) => !/\s/.test(p)), full: shown.length < parts.length ? text : undefined }
  }
  const pairs = new Map(parts.map((p) => [p.slice(0, p.indexOf("=")), p.slice(p.indexOf("=") + 1)]))
  const line = [pairs.has("number") ? `#${pairs.get("number")}` : "", pairs.has("base") ? `into ${pairs.get("base")}` : "", !pairs.has("number") && pairs.has("commit") ? pairs.get("commit")!.slice(0, 7) : ""].filter(Boolean).join(" ")
  if (line) return { text: line, mono: !pairs.has("number") && !pairs.has("base"), full: text }
  const said = [...pairs].filter(([k, v]) => !quietKeys.has(k) && !noise.test(v)).map(([, v]) => v)
  return { text: (said.length > 0 ? said : [...pairs.values()]).slice(0, 2).join(" · "), mono: true, full: text }
}

function EventRow({ r, detailed }: { r: ProjectLogRow; detailed: boolean }) {
  const look = kindLook(r.kind)
  const detail = describe(r.summary)
  const who = r.step || r.role
  const owner = who ? ownerOf(who) : null
  const line = (
    <p className={cn("text-sm break-words text-pretty", detail.mono && "font-mono text-[0.8125rem]")}>{detail.text}</p>
  )
  return (
    <li className="relative">
      {look.tone === "danger" && <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />}
      <Link
        to={`/c/${r.request}/evidence/logs`}
        className="group hover:bg-accent/40 focus-visible:ring-ring/50 grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-6 gap-y-1 px-1 py-2.5 outline-none focus-visible:ring-2 focus-visible:ring-inset @xl/main:grid-cols-[10.5rem_minmax(0,1fr)_auto]"
      >
        <span className={cn("flex items-center gap-2 text-sm", look.tone === "danger" && "pl-3")}>
          <span aria-hidden className={cn("size-1.5 shrink-0 rounded-full", toneClasses[dotTone[look.tone]].dot)} />
          <span className={cn(look.tone === "neutral" ? "text-muted-foreground" : "text-foreground font-medium")}>{look.label}</span>
        </span>
        <div className={cn("order-last col-span-2 min-w-0 @xl/main:order-none @xl/main:col-span-1", look.tone === "danger" && "pl-3 @xl/main:pl-0")}>
          {detail.full ? <Tip label={<span className="font-mono text-xs break-all">{detail.full}</span>}>{line}</Tip> : line}
          <p className="text-muted-foreground flex flex-wrap items-center gap-x-1.5 text-xs">
            <span>{plainTitle(r.title)}</span>
            {detailed && owner && who && (
              <>
                <span aria-hidden>·</span>
                <span className="flex items-center gap-1">
                  <span aria-hidden className={cn("size-1.5 rounded-full", owner.bg)} />
                  {stepLabel(who)}
                </span>
              </>
            )}
            {detailed && r.lane && (
              <>
                <span aria-hidden>·</span>
                <span className="font-mono">{r.lane}</span>
              </>
            )}
          </p>
        </div>
        <span className="text-muted-foreground flex items-center justify-end gap-1 text-sm tabular-nums">
          <Tip label={formatTime(r.ts)}>
            <time dateTime={new Date(r.ts * 1000).toISOString()}>{formatAgo(r.ts)}</time>
          </Tip>
          <CaretRight className="size-4 opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100" aria-hidden />
        </span>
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
          const conversationItems = [{ value: everything, label: "All conversations" }, ...d.conversations.map((c) => ({ value: c.id, label: `${plainTitle(c.title)} (${formatNumber(c.count)})` }))]
          const kindItems = [{ value: everything, label: "All events" }, ...d.kinds.map((k) => ({ value: k.kind, label: `${kindLook(k.kind).label} (${formatNumber(k.count)})` }))]
          return (
            <ProjectPageFrame project={project} title="Logs">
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
                  <Select value={conversation || everything} onValueChange={(v) => update({ conversation: v === everything ? "" : String(v), offset: "" })} items={conversationItems}>
                    <SelectTrigger aria-label="Filter by conversation" className="w-full sm:w-64">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {conversationItems.map((i) => (
                        <SelectItem key={i.value} value={i.value}>
                          {i.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {detailed && (
                    <Select value={kind || everything} onValueChange={(v) => update({ kind: v === everything ? "" : String(v), offset: "" })} items={kindItems}>
                      <SelectTrigger aria-label="Filter by kind of event" className="w-full sm:w-56">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {kindItems.map((i) => (
                          <SelectItem key={i.value} value={i.value}>
                            {i.label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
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
                  <p className="text-muted-foreground flex flex-col items-center gap-2 py-10 text-sm">
                    <ListMagnifyingGlass className="size-6" aria-hidden />
                    {d.conversations.length === 0 ? "No events yet" : "No events match"}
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
