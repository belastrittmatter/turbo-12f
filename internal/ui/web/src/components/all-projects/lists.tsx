import { ChatsCircle, CircleNotch, HandPalm, PauseCircle, Rocket, WarningOctagon, type Icon } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"
import { Link } from "react-router"

import type { FinishedRow, NeedKind, NeedRow, PausedRow, RunningRow } from "@/components/all-projects/model"
import { Button } from "@/components/optics/button"
import { formatAgo } from "@/lib/format"
import { useLanding } from "@/lib/landing"
import { conversationPath } from "@/lib/request-tabs"
import { cn } from "@/lib/utils"

const VISIBLE = 4

const needIcon: Record<NeedKind, { icon: Icon; tone: string }> = {
  stuck: { icon: WarningOctagon, tone: "text-danger" },
  signoff: { icon: Rocket, tone: "text-foreground" },
  part: { icon: HandPalm, tone: "text-foreground" },
  questions: { icon: ChatsCircle, tone: "text-foreground" },
}

/** A list that shows its first few rows and keeps the rest one click away. */
function Rows<T extends { id: string }>({ rows, children }: { rows: T[]; children: (row: T) => ReactNode }) {
  const [all, setAll] = useState(false)
  const shown = all ? rows : rows.slice(0, VISIBLE)
  return (
    <>
      <ul className="divide-y">
        {shown.map((row) => (
          <li key={row.id}>{children(row)}</li>
        ))}
      </ul>
      {rows.length > VISIBLE && (
        <Button type="button" variant="ghost" size="sm" className="text-muted-foreground mt-1 -ml-2.5" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? "Show fewer" : `Show ${rows.length - VISIBLE} more`}
        </Button>
      )}
    </>
  )
}

function Group({ id, title, count, lead, children }: { id: string; title: string; count: number; lead?: ReactNode; children: ReactNode }) {
  return (
    <section aria-labelledby={id} className="space-y-1">
      <h2 id={id} className="flex items-center gap-2.5 pb-1 text-base font-semibold">
        {lead}
        {title}
        <span className="text-muted-foreground text-sm font-normal tabular-nums">{count}</span>
      </h2>
      {children}
    </section>
  )
}

function Where({ project }: { project: string }) {
  return project ? <span className="text-muted-foreground shrink-0 truncate text-xs">{project}</span> : null
}

/** What waits on a person, across every project. The striped kerb on the left edge says "now"; it turns red when something failed. */
export function NeedsList({ rows }: { rows: NeedRow[] }) {
  const landing = useLanding()
  if (rows.length === 0) return null
  return (
    <Group id="home-needs" title="Needs you" count={rows.length}>
      <Rows rows={rows}>
        {(row) => {
          const { icon: Icon, tone } = needIcon[row.kind]
          return (
            <div className="relative flex flex-col gap-2 py-3 pr-1 pl-4 sm:flex-row sm:items-center sm:gap-4">
              <span aria-hidden className={cn("absolute inset-y-2.5 left-0 w-1 rounded-full", row.kind === "stuck" ? "kerb-danger" : "kerb")} />
              <div className="min-w-0 flex-1 space-y-0.5">
                <div className="flex flex-wrap items-baseline gap-x-2">
                  <Link
                    to={landing(row.id)}
                    className="focus-visible:ring-ring/50 min-w-0 rounded-sm font-medium text-balance outline-none hover:underline focus-visible:ring-2"
                  >
                    {row.title}
                  </Link>
                  <Where project={row.project} />
                </div>
                <p className="text-muted-foreground flex items-start gap-1.5 text-sm">
                  <Icon className={cn("mt-0.5 size-4 shrink-0", tone)} weight={row.kind === "stuck" ? "fill" : "regular"} aria-hidden />
                  <span className="text-pretty">{row.why}</span>
                </p>
              </div>
              <Button variant="outline" size="sm" className="self-start sm:self-center" render={<Link to={row.action.to} />}>
                {row.action.label}
              </Button>
            </div>
          )
        }}
      </Rows>
    </Group>
  )
}

/** What the factory is working on now. The racing line is the way already driven; the dots are the parts still to come. */
export function RunningList({ rows }: { rows: RunningRow[] }) {
  if (rows.length === 0) return null
  return (
    <Group id="home-running" title="In progress" count={rows.length}>
      <Rows rows={rows}>
        {(row) => (
          <Link
            to={conversationPath(row.id, "overview")}
            className="focus-visible:ring-ring/50 hover:bg-accent/40 -mx-2 block space-y-1.5 rounded-lg px-2 py-3 outline-none focus-visible:ring-2"
          >
            <span className="flex flex-wrap items-baseline gap-x-2">
              <span className="min-w-0 font-medium text-balance">{row.title}</span>
              <Where project={row.project} />
            </span>
            <span className="text-muted-foreground flex items-start gap-1.5 text-sm">
              {row.working && <CircleNotch className="mt-0.5 size-4 shrink-0 animate-spin motion-reduce:animate-none" weight="bold" aria-hidden />}
              <span className="text-pretty">{row.now}</span>
            </span>
            {row.total > 0 && (
              <span className="flex items-center gap-3">
                <span
                  role="progressbar"
                  aria-label="Parts finished"
                  aria-valuemin={0}
                  aria-valuemax={row.total}
                  aria-valuenow={row.done}
                  className="flex h-1 min-w-0 flex-1 items-center"
                >
                  <span className="racing-line h-1 rounded-full" style={{ width: `${(row.done / row.total) * 100}%` }} />
                  <span className="track-dots h-1 min-w-0 flex-1" />
                </span>
                <span className="text-muted-foreground shrink-0 text-xs tabular-nums">
                  {row.done} of {row.total} parts
                </span>
              </span>
            )}
          </Link>
        )}
      </Rows>
    </Group>
  )
}

/** What was finished lately, kept quiet: the chequered flag marks it as done. */
export function FinishedList({ rows }: { rows: FinishedRow[] }) {
  const landing = useLanding()
  if (rows.length === 0) return null
  return (
    <Group id="home-finished" title="Finished" count={rows.length} lead={<span aria-hidden className="chequered ring-border h-3.5 w-8 rounded-[3px] ring-1" />}>
      <Rows rows={rows}>
        {(row) => (
          <Link
            to={landing(row.id)}
            className="focus-visible:ring-ring/50 hover:bg-accent/40 text-muted-foreground hover:text-foreground -mx-2 flex items-baseline gap-2 rounded-lg px-2 py-2 text-sm outline-none focus-visible:ring-2"
          >
            <span className="min-w-0 flex-1 truncate">{row.title}</span>
            <Where project={row.project} />
            <span className="shrink-0 text-xs tabular-nums">{formatAgo(row.updated)}</span>
          </Link>
        )}
      </Rows>
    </Group>
  )
}

/** Conversations nobody answered for longer than their limit: the factory stopped, and answering resumes them. Kept quiet, never red. */
export function PausedList({ rows }: { rows: PausedRow[] }) {
  const landing = useLanding()
  if (rows.length === 0) return null
  return (
    <Group id="home-paused" title="Paused" count={rows.length} lead={<PauseCircle aria-hidden className="text-muted-foreground size-4" weight="fill" />}>
      <Rows rows={rows}>
        {(row) => (
          <Link
            to={landing(row.id)}
            className="focus-visible:ring-ring/50 hover:bg-accent/40 text-muted-foreground hover:text-foreground -mx-2 block space-y-0.5 rounded-lg px-2 py-2 text-sm outline-none focus-visible:ring-2"
          >
            <span className="flex items-baseline gap-2">
              <span className="min-w-0 flex-1 truncate">{row.title}</span>
              <Where project={row.project} />
              <span className="shrink-0 text-xs tabular-nums">{formatAgo(row.updated)}</span>
            </span>
            <span className="block text-xs text-pretty">{row.now}</span>
          </Link>
        )}
      </Rows>
    </Group>
  )
}
