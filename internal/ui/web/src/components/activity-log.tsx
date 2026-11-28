import { ArrowUUpLeft, CheckCircle, Circle, Flag, PlayCircle, WarningOctagon } from "@phosphor-icons/react"
import { useMemo, useState, type ReactNode } from "react"

import type { EventRow } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Trace, TraceCollapsible, TraceCollapsibleContent, TraceCollapsibleTrigger, TraceDescription, TraceIcon, TraceLine, TraceTitle } from "@/components/optics/trace"
import { SearchInput } from "@/components/ui-kit"
import { formatTime, matches } from "@/lib/format"
import { stepLabel } from "@/lib/steps"

const all = "__all__"

function eventIcon(type: string): { icon: ReactNode; status?: "error" | "running" } {
  const t = type.toLowerCase()
  if (t.includes("problem") || t.includes("blocked") || t.includes("stuck")) return { icon: <WarningOctagon weight="fill" className="text-danger" />, status: "error" }
  if (t.includes("send") || t.includes("back")) return { icon: <ArrowUUpLeft weight="bold" className="text-amber-600 dark:text-amber-400" /> }
  if (t.includes("done") || t.includes("merged") || t.includes("confirmed") || t.includes("pass")) return { icon: <CheckCircle weight="fill" className="text-emerald-600 dark:text-emerald-400" /> }
  if (t.includes("start")) return { icon: <PlayCircle weight="bold" className="text-blue-600 dark:text-blue-400" /> }
  if (t.includes("added") || t.includes("request")) return { icon: <Flag weight="bold" /> }
  return { icon: <Circle weight="bold" className="opacity-50" /> }
}

export function EventLine({ e }: { e: EventRow }) {
  const { icon, status } = eventIcon(e.type)
  const title = e.text || e.type.replace(/[._-]+/g, " ")
  const facts: [string, string][] = [
    ["Event", e.type],
    ["Lane", e.lane ? `${e.lane}${e.laneTitle ? `: ${e.laneTitle}` : ""}` : ""],
    ["Role", e.role ? `${stepLabel(e.role)} (${e.role})` : ""],
    ["Step", e.step ? `${stepLabel(e.step)} (${e.step})` : ""],
    ["Detail", e.detail],
    ["Number", `#${e.seq}`],
  ]
  const shown = facts.filter(([, v]) => v)
  return (
    <TraceCollapsible>
      <TraceCollapsibleTrigger>
        <TraceLine status={status}>
          <TraceIcon>{icon}</TraceIcon>
          <TraceTitle>{title}</TraceTitle>
          <TraceDescription>{formatTime(e.ts)}</TraceDescription>
        </TraceLine>
      </TraceCollapsibleTrigger>
      <TraceCollapsibleContent>
        <dl className="grid grid-cols-[5rem_1fr] gap-x-3 gap-y-1 text-xs">
          {shown.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-muted-foreground/80">{k}</dt>
              <dd className="font-mono break-words">{v}</dd>
            </div>
          ))}
        </dl>
      </TraceCollapsibleContent>
    </TraceCollapsible>
  )
}

export function ActivityLog({ events, filters = true, pageSize = 60, footer }: { events: EventRow[]; filters?: boolean; pageSize?: number; footer?: ReactNode }) {
  const [q, setQ] = useState("")
  const [type, setType] = useState(all)
  const [lane, setLane] = useState(all)
  const [shown, setShown] = useState(pageSize)

  const types = useMemo(() => [...new Set(events.map((e) => e.type))].sort(), [events])
  const lanes = useMemo(() => [...new Map(events.filter((e) => e.lane).map((e) => [e.lane, e.laneTitle || e.lane])).entries()], [events])
  const typeItems = [{ value: all, label: "All events" }, ...types.map((t) => ({ value: t, label: t }))]
  const laneItems = [{ value: all, label: "All parts" }, ...lanes.map(([v, l]) => ({ value: v, label: `${v}: ${l}`.slice(0, 60) }))]

  const rows = events.filter((e) => (type === all || e.type === type) && (lane === all || e.lane === lane) && matches(q, e.text, e.detail, e.type, e.laneTitle, e.role, e.step, e.lane))
  const visible = rows.slice(Math.max(0, rows.length - shown))

  return (
    <div className="space-y-4">
      {filters && (
        <div className="flex flex-wrap items-center gap-2">
          <SearchInput value={q} onChange={setQ} label="Search activity" placeholder="Search activity" className="w-full sm:w-64" />
          <Select value={type} onValueChange={(v) => setType(String(v))} items={typeItems}>
            <SelectTrigger aria-label="Event type" className="w-full sm:w-52">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {typeItems.map((i) => (
                <SelectItem key={i.value} value={i.value}>
                  {i.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Select value={lane} onValueChange={(v) => setLane(String(v))} items={laneItems}>
            <SelectTrigger aria-label="Part" className="w-full sm:w-64">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {laneItems.map((i) => (
                <SelectItem key={i.value} value={i.value}>
                  {i.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <span className="text-muted-foreground ml-auto text-sm tabular-nums" aria-live="polite">
            {rows.length.toLocaleString("en-US")} of {events.length.toLocaleString("en-US")} events
          </span>
        </div>
      )}
      {rows.length === 0 ? (
        <p className="text-muted-foreground py-6 text-center text-sm">No events match.</p>
      ) : (
        <>
          {rows.length > visible.length && (
            <Button variant="outline" size="sm" onClick={() => setShown((n) => n + pageSize)}>
              Show earlier ({(rows.length - visible.length).toLocaleString("en-US")} more)
            </Button>
          )}
          <Trace className="gap-2.5">
            {visible.map((e) => (
              <EventLine key={e.seq} e={e} />
            ))}
          </Trace>
        </>
      )}
      {footer}
    </div>
  )
}
