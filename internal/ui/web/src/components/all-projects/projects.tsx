import { WarningOctagon } from "@phosphor-icons/react"
import { Link } from "react-router"

import type { ProjectRow } from "@/components/all-projects/model"
import { DraftMark } from "@/components/shell/marks"
import type { DraftEntry } from "@/components/shell/sidebar-model"
import { formatAgo } from "@/lib/format"
import { projectPath } from "@/lib/request-tabs"
import { cn } from "@/lib/utils"

const plural = (n: number, one: string) => `${n} ${one}`

/** The status of a project in one sentence; what needs a person comes first and is the only part in full colour. */
function Status({ row }: { row: ProjectRow }) {
  if (row.needs + row.running + row.paused + row.finished === 0) return <span className="text-muted-foreground">No conversations yet</span>
  const parts = [
    row.needs > 0 && <span key="n" className="text-foreground font-medium">{plural(row.needs, row.needs === 1 ? "needs you" : "need you")}</span>,
    row.running > 0 && <span key="r">{plural(row.running, "in progress")}</span>,
    row.paused > 0 && <span key="p">{plural(row.paused, "paused")}</span>,
    row.finished > 0 && <span key="f">{plural(row.finished, "finished")}</span>,
  ].filter(Boolean)
  return (
    <span className="text-muted-foreground flex flex-wrap gap-x-2">
      {parts.map((part, i) => (
        <span key={i} className="flex gap-x-2">
          {i > 0 && <span aria-hidden>·</span>}
          {part}
        </span>
      ))}
    </span>
  )
}

function Tile({ name, draft = false }: { name: string; draft?: boolean }) {
  return (
    <span aria-hidden className={cn("border-border bg-muted/60 text-muted-foreground grid size-8 shrink-0 place-items-center rounded-md border font-mono text-sm font-semibold uppercase", draft && "border-dashed")}>
      {name.slice(0, 1)}
    </span>
  )
}

const rowLink = "focus-visible:ring-ring/50 hover:bg-accent/40 -mx-2 flex items-center gap-3 rounded-lg px-2 py-3 outline-none focus-visible:ring-2"

/** Every project of the team and where it stands. Counts say what to do next; they are not usage figures. */
export function ProjectStatusList({ rows, drafts }: { rows: ProjectRow[]; drafts: DraftEntry[] }) {
  const own = rows.filter((r) => !r.loose)
  const loose = rows.filter((r) => r.loose)
  const item = (row: ProjectRow) => (
    <li key={row.name}>
      <Link to={projectPath(row.name)} className={rowLink}>
        <Tile name={row.name} />
        <span className="min-w-0 flex-1 space-y-0.5 text-sm">
          <span className="block truncate font-mono text-[0.8125rem] font-medium">{row.name}</span>
          <Status row={row} />
          {!row.healthy && (
            <span className="text-danger flex items-start gap-1.5">
              <WarningOctagon className="mt-0.5 size-4 shrink-0" weight="fill" aria-hidden />
              <span className="text-pretty">{row.diagnostic || "The factory cannot reach the repository."}</span>
            </span>
          )}
        </span>
        {row.updated > 0 && <span className="text-muted-foreground shrink-0 self-start pt-1 text-xs tabular-nums">{formatAgo(row.updated)}</span>}
      </Link>
    </li>
  )
  return (
    <section aria-labelledby="all-projects-status" className="space-y-1">
      <h2 id="all-projects-status" className="flex items-center gap-2.5 pb-1 text-base font-semibold">
        Projects
        <span className="text-muted-foreground text-sm font-normal tabular-nums">{rows.length + drafts.length}</span>
      </h2>
      <ul className="divide-y">
        {own.map(item)}
        {drafts.map((d) => (
          <li key={d.conv.id}>
            <Link to={`/c/${d.conv.id}`} className={rowLink}>
              <Tile name={d.name} draft />
              <span className="min-w-0 flex-1 space-y-0.5 text-sm">
                <span className="flex items-center gap-2">
                  <span className="truncate font-mono text-[0.8125rem] font-medium">{d.name}</span>
                  <DraftMark />
                </span>
                <span className="text-muted-foreground block text-pretty">Not created yet. Confirm it in the conversation.</span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
      {loose.length > 0 && (
        <>
          <h3 className="text-muted-foreground pt-3 text-xs font-medium">Not in a team</h3>
          <ul className="divide-y">{loose.map(item)}</ul>
        </>
      )}
    </section>
  )
}
