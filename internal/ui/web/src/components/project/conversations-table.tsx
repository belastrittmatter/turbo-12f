import { Images, MagnifyingGlass } from "@phosphor-icons/react"
import { useMemo, useState } from "react"
import { Link } from "react-router"

import type { ProjectPage } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Tip } from "@/components/optics/tooltip"
import { PersonLink } from "@/components/person/person-link"
import { isFinished, isStopped } from "@/components/project/needs"
import { DotWord, EmptyLine } from "@/components/project/standing"
import { ScrollRegion } from "@/components/scroll-region"
import { Chips, SearchInput, Tile } from "@/components/ui-kit"
import { requestStage, stages } from "@/lib/client-view"
import { formatDuration, formatNumber, formatUsd, matches } from "@/lib/format"
import { resolveSources } from "@/lib/github-issue"
import { useLanding } from "@/lib/landing"
import { plainTitle } from "@/lib/text"

type Filter = "all" | "active" | "needs" | "done"

/** `done/total` for a table cell, "–" when nothing is planned. */
const ratio = (done: number, total: number) => (total > 0 ? `${formatNumber(done)}/${formatNumber(total)}` : "–")

/** Every conversation on the project, to search and compare: stage, progress, time and spend. */
export function ConversationsTable({ d }: { d: ProjectPage }) {
  const landing = useLanding()
  const [q, setQ] = useState("")
  const [filter, setFilter] = useState<Filter>("all")
  const rows = useMemo(
    () =>
      d.requests.filter((r) => {
        const done = isFinished(r)
        const matchFilter = filter === "all" || (filter === "active" ? !done : filter === "needs" ? Boolean(r.needsYou) : done)
        const rowSources = resolveSources(r.sources, r.source)
        return matchFilter && matches(q, r.title, r.id, r.now ?? "", r.state, ...rowSources.map((s) => s.ref))
      }),
    [d.requests, q, filter],
  )
  const activeTotal = d.requests.filter((r) => !isFinished(r)).length
  const needsCount = d.requests.filter((r) => r.needsYou).length
  const doneCount = d.requests.length - activeTotal

  return (
    <Tile id="all-conversations" title="Conversations" meta={<span aria-live="polite">{`${formatNumber(rows.length)}/${formatNumber(d.requests.length)}`}</span>}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <SearchInput value={q} onChange={setQ} label="Search project conversations" placeholder="Search conversations" className="w-full sm:w-80" />
        <Chips
          label="Conversation state"
          value={filter}
          onChange={(v) => setFilter(v as Filter)}
          options={[
            { value: "all", label: "All", count: d.requests.length },
            ...(activeTotal > 0 ? [{ value: "active", label: "Active", count: activeTotal }] : []),
            ...(needsCount > 0 ? [{ value: "needs", label: "Needs you", count: needsCount }] : []),
            ...(doneCount > 0 ? [{ value: "done", label: "Done", count: doneCount }] : []),
          ]}
        />
      </div>
      {rows.length === 0 ? (
        <EmptyLine icon={MagnifyingGlass}>No match</EmptyLine>
      ) : (
        <ScrollRegion label="Conversations" className="max-h-[34rem] overflow-y-auto">
          <table className="w-full text-sm">
            <thead>
              <tr className="text-muted-foreground bg-card sticky top-0 z-10 border-b text-left text-xs">
                <th scope="col" className="px-1 py-2.5 font-medium">Conversation</th>
                <th scope="col" className="px-3 py-2.5 font-medium">Stage</th>
                <th scope="col" className="px-3 py-2.5 text-right font-medium">Parts</th>
                <th scope="col" className="px-3 py-2.5 text-right font-medium">Requirements</th>
                <th scope="col" className="px-3 py-2.5 text-right font-medium">Time</th>
                <th scope="col" className="px-1 py-2.5 text-right font-medium">Cost</th>
              </tr>
            </thead>
            <tbody className="divide-y tabular-nums">
              {rows.map((r) => {
                const rowSources = resolveSources(r.sources, r.source)
                const stage = stages[Math.min(requestStage(r), stages.length - 1)]?.label ?? ""
                return (
                  <tr key={r.id} className="hover:bg-muted/40 transition-colors">
                    <td className="max-w-lg px-1 py-3">
                      <Tip label={<span className="font-mono">{r.id}</span>}>
                        <Link to={landing(r.id)} className="line-clamp-2 font-medium outline-none hover:underline focus-visible:underline">
                          {plainTitle(r.title)}
                        </Link>
                      </Tip>
                      {r.now && <span className="text-muted-foreground mt-0.5 block line-clamp-1 text-xs">{r.now}</span>}
                      <div className="text-muted-foreground mt-1 flex flex-wrap items-center gap-1.5 text-xs empty:hidden">
                        {r.opener && <PersonLink email={r.opener}>{r.opener}</PersonLink>}
                        {(r.snapshotCount ?? 0) > 0 && (
                          <Badge variant="outline" className="gap-1 text-[0.625rem]">
                            <Images className="size-3" aria-hidden />
                            {formatNumber(r.snapshotCount ?? 0)} snapshot{r.snapshotCount === 1 ? "" : "s"}
                          </Badge>
                        )}
                        {rowSources.slice(0, 2).map((src) => (
                          <Badge key={src.ref} variant="outline" className="font-mono text-[0.625rem]">
                            {src.ref}
                          </Badge>
                        ))}
                      </div>
                    </td>
                    <td className="px-3 py-3">
                      {isFinished(r) ? (
                        <DotWord tone="success">Done</DotWord>
                      ) : isStopped(r) ? (
                        <DotWord tone="danger">Stopped</DotWord>
                      ) : r.waitPaused ? (
                        <DotWord tone="neutral">Paused</DotWord>
                      ) : r.needsYou ? (
                        <DotWord tone="warn">Needs you</DotWord>
                      ) : (
                        <DotWord tone="info">{stage}</DotWord>
                      )}
                    </td>
                    <td className="px-3 py-3 text-right">{ratio(r.lanesDone, r.lanes)}</td>
                    <td className="px-3 py-3 text-right">{ratio(r.criteriaMet ?? r.lanesDone, r.criteriaTotal ?? r.lanes)}</td>
                    <td className="px-3 py-3 text-right">{formatDuration(r.seconds)}</td>
                    <td className="px-1 py-3 text-right">
                      {r.usd > 0 || r.tokens === 0 ? (
                        formatUsd(r.usd)
                      ) : (
                        <Tip label="Not reported">
                          <span>–</span>
                        </Tip>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </ScrollRegion>
      )}
    </Tile>
  )
}
