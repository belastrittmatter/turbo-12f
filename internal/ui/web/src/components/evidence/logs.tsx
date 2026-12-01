import { ArrowUUpLeft, CaretDown, CaretRight, CheckCircle, Circle, HandPalm, LinkSimple, UserCircle, WarningOctagon } from "@phosphor-icons/react"
import { useMemo, useState, type ReactNode } from "react"
import { Link } from "react-router"

import type { EventRow } from "@/api/types"
import { proofPath, useAnchor, useCapped } from "@/components/evidence/anchor"
import { eventNote, eventTitle, keyMoments, shortHash, weightOf, type Weight } from "@/components/evidence/events"
import { EvidenceHeadline, MoreButton, ProofLink, Row, Rows } from "@/components/evidence/frame"
import { logsHeadline } from "@/components/evidence/summary"
import { Button } from "@/components/optics/button"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/optics/table"
import { ScrollRegion } from "@/components/scroll-region"
import { StepLabel } from "@/components/step-name"
import { Chips, CopyButton, SearchInput } from "@/components/ui-kit"
import { formatTime, matches } from "@/lib/format"
import { conversationPath } from "@/lib/request-tabs"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

function EventIcon({ weight, parked }: { weight: Weight; parked: boolean }) {
  if (weight === "problem") return <WarningOctagon className="text-danger size-4" weight="fill" aria-label="Problem" />
  if (weight === "retry") return <ArrowUUpLeft className="text-warning size-4" weight="bold" aria-label="Sent back" />
  if (weight === "human") return parked ? <HandPalm className="text-warning size-4" weight="fill" aria-label="Needs you" /> : <UserCircle className="size-4" aria-label="You" />
  if (weight === "milestone") return <CheckCircle className="text-success size-4" weight="fill" aria-label="Milestone" />
  return <Circle className="text-muted-foreground/60 size-4" aria-hidden />
}

const problemCount = (events: EventRow[]) => events.filter((e) => weightOf(e) === "problem").length

function MomentLine({ e, conversation }: { e: EventRow; conversation: string }) {
  const weight = weightOf(e)
  const note = eventNote(e)
  return (
    <Row
      icon={<EventIcon weight={weight} parked={e.type === "lane-parked" || e.type === "approval"} />}
      trailing={<ProofLink to={proofPath(conversation, "logs", `event-${e.seq}`)} />}
    >
      <p className="text-sm leading-snug break-words">{eventTitle(e)}</p>
      {note && <p className="text-muted-foreground mt-0.5 line-clamp-2 text-xs break-words">{note}</p>}
      <p className="text-muted-foreground mt-0.5 text-xs">
        <time dateTime={new Date(e.ts * 1000).toISOString()}>{formatTime(e.ts)}</time>
      </p>
    </Row>
  )
}

/** The short version: the headline and the moments worth a look. The rest of the log is a click away. */
export function LogsSimple({ conversation, events }: { conversation: string; events: EventRow[] }) {
  const head = logsHeadline(events, problemCount(events))
  const moments = useMemo(() => keyMoments(events), [events])
  const { visible, hidden, open, toggle } = useCapped(moments, 6)
  return (
    <div className="space-y-4">
      <EvidenceHeadline
        {...head}
        action={
          events.length > 0 && (
            <Button render={<Link to={conversationPath(conversation, "evidence/logs", true)} />} variant="outline">
              All {events.length.toLocaleString("en-US")} events
            </Button>
          )
        }
      />
      {moments.length > 0 && (
        <>
          <Rows label="Moments worth a look">
            {visible.map((e) => (
              <MomentLine key={e.seq} e={e} conversation={conversation} />
            ))}
          </Rows>
          <MoreButton hidden={hidden} open={open} noun={hidden === 1 ? "moment" : "moments"} onClick={toggle} />
        </>
      )}
    </div>
  )
}

type Scope = "all" | "key" | "trouble"
const all = "__all__"

function Seal({ e }: { e: EventRow }): ReactNode {
  if (!e.hash) return <span className="text-muted-foreground">-</span>
  return (
    <Tip label={e.hash}>
      <span className="inline-flex items-center gap-1 font-mono text-xs">
        <LinkSimple className="text-muted-foreground size-3" aria-hidden />
        {shortHash(e.hash)}
      </span>
    </Tip>
  )
}

function EventRowDetail({ e }: { e: EventRow }) {
  const facts: [string, ReactNode][] = [
    ["Event", <code key="t" className="font-mono text-xs">{e.type}</code>],
    ["Part", e.lane ? `${e.laneTitle ? `${e.laneTitle} ` : ""}(${e.lane})` : ""],
    ["Detail", e.detail ? <span key="d" className="font-mono text-xs break-words">{e.detail}</span> : ""],
  ]
  return (
    <TableRow className="hover:bg-transparent">
      <TableCell colSpan={5} className="bg-muted/30 px-4 py-3 whitespace-normal">
        <dl className="grid grid-cols-[6rem_minmax(0,1fr)] gap-x-3 gap-y-1.5 text-sm">
          {facts
            .filter(([, v]) => v)
            .map(([k, v]) => (
              <div key={k} className="contents">
                <dt className="text-muted-foreground text-xs">{k}</dt>
                <dd className="break-words">{v}</dd>
              </div>
            ))}
          {e.hash && (
            <div className="contents">
              <dt className="text-muted-foreground text-xs">Sealed with</dt>
              <dd className="flex items-center gap-1 font-mono text-xs break-all">
                {e.hash}
                <CopyButton text={e.hash} label="Copy the hash" />
              </dd>
            </div>
          )}
          {e.prev && (
            <div className="contents">
              <dt className="text-muted-foreground text-xs">Follows</dt>
              <dd className="flex items-center gap-1 font-mono text-xs break-all">
                {e.prev}
                <CopyButton text={e.prev} label="Copy the previous hash" />
              </dd>
            </div>
          )}
        </dl>
      </TableCell>
    </TableRow>
  )
}

function EventTableRow({ e, open, active, onToggle }: { e: EventRow; open: boolean; active: boolean; onToggle: () => void }) {
  const weight = weightOf(e)
  const title = eventTitle(e)
  return (
    <>
      <TableRow
        id={`event-${e.seq}`}
        className={cn(
          "scroll-mt-4",
          active && "bg-accent/50",
          weight === "problem" && "bg-danger/5",
          "@max-2xl/main:flex @max-2xl/main:flex-wrap @max-2xl/main:items-center @max-2xl/main:gap-x-3 @max-2xl/main:gap-y-1 @max-2xl/main:px-4 @max-2xl/main:py-3",
        )}
      >
        <TableCell className="text-muted-foreground w-14 align-top text-xs tabular-nums @max-2xl/main:w-auto @max-2xl/main:p-0">
          <span className="font-mono">
            <span className="font-sans @2xl/main:hidden">No. </span>
            {e.seq}
          </span>
        </TableCell>
        <TableCell className="text-muted-foreground w-36 align-top text-xs whitespace-nowrap tabular-nums @max-2xl/main:w-auto @max-2xl/main:p-0">{formatTime(e.ts)}</TableCell>
        <TableCell className="min-w-56 align-top whitespace-normal @max-2xl/main:order-first @max-2xl/main:w-full @max-2xl/main:min-w-0 @max-2xl/main:p-0">
          <button type="button" aria-expanded={open} onClick={onToggle} className="focus-visible:ring-ring/50 flex w-full items-start gap-2 rounded text-left outline-none focus-visible:ring-2">
            <span className="mt-0.5 shrink-0">
              <EventIcon weight={weight} parked={e.type === "lane-parked" || e.type === "approval"} />
            </span>
            <span className="min-w-0 flex-1">
              <span className={cn("block text-sm break-words", weight === "detail" && "text-muted-foreground")}>{title}</span>
              {e.laneTitle && !title.includes(e.laneTitle) && <span className="text-muted-foreground block text-xs break-words">{e.laneTitle}</span>}
            </span>
            {open ? <CaretDown className="text-muted-foreground mt-1 size-3 shrink-0" aria-hidden /> : <CaretRight className="text-muted-foreground mt-1 size-3 shrink-0" aria-hidden />}
          </button>
        </TableCell>
        <TableCell className="w-40 align-top whitespace-normal @max-2xl/main:w-auto @max-2xl/main:p-0">{e.step || e.role ? <StepLabel id={e.step || e.role} className="text-xs" /> : null}</TableCell>
        <TableCell className="w-32 align-top @max-2xl/main:w-auto @max-2xl/main:p-0">
          <Seal e={e} />
        </TableCell>
      </TableRow>
      {open && <EventRowDetail e={e} />}
    </>
  )
}

const pageSize = 100

/** The long version: every event in order with its step and the hash that seals it to the one before. */
export function LogsDetailed({ events }: { events: EventRow[] }) {
  const head = logsHeadline(events, problemCount(events))
  const [text, setText] = useState("")
  const [scope, setScope] = useState<Scope>("all")
  const [lane, setLane] = useState(all)
  const [open, setOpen] = useState<ReadonlySet<number>>(new Set())
  const active = useAnchor(true)
  const target = active.startsWith("event-") ? Number(active.slice("event-".length)) : 0
  const [extra, setExtra] = useState(0)

  const lanes = useMemo(() => [...new Map(events.filter((e) => e.lane).map((e) => [e.lane, e.laneTitle || e.lane])).entries()], [events])
  const laneItems = [{ value: all, label: "All parts" }, ...lanes.map(([v, l]) => ({ value: v, label: l.slice(0, 60) }))]
  const key = events.filter((e) => weightOf(e) !== "detail").length
  const trouble = events.filter((e) => ["problem", "retry"].includes(weightOf(e))).length

  const rows = events.filter(
    (e) =>
      (scope === "all" || (scope === "key" ? weightOf(e) !== "detail" : ["problem", "retry"].includes(weightOf(e)))) &&
      (lane === all || e.lane === lane) &&
      matches(text, eventTitle(e), e.detail, e.type, e.laneTitle, e.role, e.step, e.lane),
  )
  const newest = rows.toReversed()
  const reach = target > 0 ? newest.findIndex((e) => e.seq === target) + 1 : 0
  const visible = newest.slice(0, Math.max(pageSize + extra, reach))
  const toggle = (seq: number) =>
    setOpen((cur) => {
      const next = new Set(cur)
      if (!next.delete(seq)) next.add(seq)
      return next
    })

  return (
    <div className="space-y-4">
      <EvidenceHeadline {...head} />
      {events.length > 0 && (
        <>
          <div className="flex flex-wrap items-center gap-3">
            <SearchInput value={text} onChange={setText} label="Search the log" placeholder="Search the log" className="w-full sm:w-64" />
            <Chips
              label="Which events"
              value={scope}
              onChange={setScope}
              options={[
                { value: "all", label: "Every event", count: events.length },
                { value: "key", label: "Moments worth a look", count: key },
                ...(trouble > 0 ? [{ value: "trouble" as const, label: "Problems and retries", count: trouble }] : []),
              ]}
            />
            {lanes.length > 0 && (
              <Select value={lane} onValueChange={(v) => setLane(String(v))} items={laneItems}>
                <SelectTrigger aria-label="Part" className="w-full sm:w-56">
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
            )}
          </div>
          <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
            <LinkSimple className="size-3.5 shrink-0" aria-hidden />
            Each event is sealed with a hash of the event before it, so changing one breaks the chain after it.
            <span className="ml-auto tabular-nums" aria-live="polite">
              {rows.length.toLocaleString("en-US")} of {events.length.toLocaleString("en-US")} events
            </span>
          </p>
          {rows.length === 0 ? (
            <p className="text-muted-foreground py-8 text-center text-sm">No event matches.</p>
          ) : (
            <>
              <ScrollRegion label="Events" className="rounded-xl border">
                <Table>
                  <TableHeader className="@max-2xl/main:hidden">
                    <TableRow>
                      <TableHead>No.</TableHead>
                      <TableHead>When</TableHead>
                      <TableHead>What happened</TableHead>
                      <TableHead>Step</TableHead>
                      <TableHead>Hash</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {visible.map((e) => (
                      <EventTableRow key={e.seq} e={e} open={open.has(e.seq)} active={target === e.seq} onToggle={() => toggle(e.seq)} />
                    ))}
                  </TableBody>
                </Table>
              </ScrollRegion>
              {newest.length > visible.length && (
                <Button variant="outline" size="sm" onClick={() => setExtra((n) => n + pageSize)}>
                  Show older events ({(newest.length - visible.length).toLocaleString("en-US")} more)
                </Button>
              )}
            </>
          )}
        </>
      )}
    </div>
  )
}
