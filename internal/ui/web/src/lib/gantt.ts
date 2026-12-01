import type { TimelinePage, TimelineSpan, TimelineWait } from "@/api/types"

/** The lane a span or wait belongs to: the conversation's own work (the context step, no lane) is "". */
export type GanttRow =
  | { kind: "lane"; key: string; lane: string }
  | { kind: "spans"; key: string; lane: string; role: string; spans: TimelineSpan[] }
  | { kind: "waits"; key: string; lane: string; waits: TimelineWait[] }

export type Domain = { start: number; end: number }

/** Rows grouped by lane, then by role; each lane's waits on a person get a row of their own at the end of the lane. */
export function ganttRows(page: Pick<TimelinePage, "spans" | "waits">): GanttRow[] {
  const lanes = new Map<string, { spans: Map<string, TimelineSpan[]>; waits: TimelineWait[]; first: number }>()
  const lane = (name: string) => {
    let l = lanes.get(name)
    if (!l) {
      l = { spans: new Map(), waits: [], first: Number.POSITIVE_INFINITY }
      lanes.set(name, l)
    }
    return l
  }
  for (const s of page.spans) {
    const l = lane(s.lane)
    l.first = Math.min(l.first, s.startMs)
    const list = l.spans.get(s.role) ?? []
    list.push(s)
    l.spans.set(s.role, list)
  }
  for (const w of page.waits) {
    const l = lane(w.lane)
    l.first = Math.min(l.first, w.startMs)
    l.waits.push(w)
  }
  const rows: GanttRow[] = []
  const ordered = [...lanes.entries()].sort((a, b) => a[1].first - b[1].first || a[0].localeCompare(b[0]))
  for (const [name, l] of ordered) {
    rows.push({ kind: "lane", key: `lane:${name}`, lane: name })
    const firstStart = (spans: TimelineSpan[]) => Math.min(...spans.map((s) => s.startMs))
    const roles = [...l.spans.entries()].sort((a, b) => firstStart(a[1]) - firstStart(b[1]) || a[0].localeCompare(b[0]))
    for (const [role, spans] of roles) {
      rows.push({ kind: "spans", key: `spans:${name}:${role}`, lane: name, role, spans: spans.toSorted((a, b) => a.startMs - b.startMs) })
    }
    if (l.waits.length > 0) rows.push({ kind: "waits", key: `waits:${name}`, lane: name, waits: l.waits.toSorted((a, b) => a.startMs - b.startMs) })
  }
  return rows
}

/** One step of a lane, or one wait on a person, with how long it took (to `now` while it still runs). */
export type LaneItem =
  | { kind: "span"; key: string; startMs: number; endMs: number | null; seconds: number; span: TimelineSpan }
  | { kind: "wait"; key: string; startMs: number; endMs: number | null; seconds: number; wait: TimelineWait }

/** A lane as a short list of what ran in it, in order, without a shared clock: for a window too narrow to draw time. */
export type LaneSummary = {
  lane: string
  /** First start to last end (to `now` while anything runs): the lane's own clock time. */
  startMs: number
  endMs: number
  running: boolean
  /** What ran in the lane, in the order it started. */
  items: LaneItem[]
  /** Sum of the items' durations: the base of each item's share of the bar. */
  seconds: number
}

/** Every lane's sessions and waits in start order, lanes in the order work started in them. */
export function laneSummaries(page: Pick<TimelinePage, "spans" | "waits">, now: number): LaneSummary[] {
  const lanes = new Map<string, LaneItem[]>()
  const add = (lane: string, item: LaneItem) => {
    const list = lanes.get(lane)
    if (list) list.push(item)
    else lanes.set(lane, [item])
  }
  const secondsOf = (startMs: number, endMs: number | null) => Math.max(0, ((endMs ?? now) - startMs) / 1000)
  for (const span of page.spans) add(span.lane, { kind: "span", key: spanKey(span), startMs: span.startMs, endMs: span.endMs, seconds: secondsOf(span.startMs, span.endMs), span })
  for (const wait of page.waits) add(wait.lane, { kind: "wait", key: waitKey(wait), startMs: wait.startMs, endMs: wait.endMs, seconds: secondsOf(wait.startMs, wait.endMs), wait })
  return [...lanes.entries()]
    .map(([lane, list]) => {
      const items = list.toSorted((a, b) => a.startMs - b.startMs)
      return {
        lane,
        startMs: Math.min(...items.map((i) => i.startMs)),
        endMs: Math.max(...items.map((i) => i.endMs ?? now)),
        running: items.some((i) => i.endMs === null),
        items,
        seconds: items.reduce((sum, i) => sum + i.seconds, 0),
      }
    })
    .sort((a, b) => a.startMs - b.startMs || a.lane.localeCompare(b.lane))
}

/** The time a bar ends at: its own end, or the end of the timeline while it still runs. */
export const endOf = (item: { endMs: number | null }, domainEnd: number): number => item.endMs ?? domainEnd

/** How far past the moment a timeline was read a running bar may be stretched by the viewer's clock. The page is read
 * every ten seconds, so a snapshot older than this stopped updating (a tab left alone, a failed read, a cache from
 * minutes ago): a bar stretched further would show a duration nobody measured, then jump back when the page catches up. */
export const STALE_AFTER_MS = 30_000

/** The time a running bar is drawn up to: the viewer's clock, but never before the page was read nor more than
 * STALE_AFTER_MS after it. A page that carries no read time (kept by the browser from an older server) uses the clock. */
export const snapshotNow = (asOfMs: number | undefined, clock: number): number => (asOfMs ? Math.min(Math.max(clock, asOfMs), asOfMs + STALE_AFTER_MS) : clock)

/** A connector from one bar to the one that came next. Keys are `span:<id>` or `wait:<id>`. */
export type GanttLink = { from: string; to: string }

export const spanKey = (s: Pick<TimelineSpan, "id">): string => `span:${s.id}`
export const waitKey = (w: Pick<TimelineWait, "id">): string => `wait:${w.id}`

/** Each finished span or wait joined to the first one that starts once it has ended, so the work reads as one chain. A bar still running has nothing after it yet. */
export function ganttLinks(page: Pick<TimelinePage, "spans" | "waits">): GanttLink[] {
  const items = [...page.spans.map((s) => ({ key: spanKey(s), startMs: s.startMs, endMs: s.endMs })), ...page.waits.map((w) => ({ key: waitKey(w), startMs: w.startMs, endMs: w.endMs }))].sort((a, b) => a.startMs - b.startMs)
  const links: GanttLink[] = []
  for (const from of items) {
    const ended = from.endMs
    if (ended === null) continue
    const to = items.find((t) => t !== from && t.startMs >= ended)
    if (to) links.push({ from: from.key, to: to.key })
  }
  return links
}

/** The span of time the chart fits: first start to last end, with a little air, never empty. */
export function fitDomain(page: Pick<TimelinePage, "spans" | "waits" | "startMs" | "endMs">, now: number): Domain {
  let start = page.startMs ?? now
  let end = page.endMs ?? start
  for (const s of page.spans) {
    start = Math.min(start, s.startMs)
    end = Math.max(end, s.endMs ?? end)
  }
  for (const w of page.waits) {
    start = Math.min(start, w.startMs)
    end = Math.max(end, w.endMs ?? end)
  }
  const running = page.spans.some((s) => s.endMs === null) || page.waits.some((w) => w.endMs === null)
  if (running) end = Math.max(end, now)
  const span = Math.max(end - start, 1000)
  const pad = span * 0.02
  return { start: start - pad, end: start + span + pad }
}

export const MIN_WINDOW_MS = 1000

/** Zoom the window by factor (>1 zooms in) around the fraction `at` (0..1) of it, staying inside the full domain. */
export function zoomWindow(win: Domain, full: Domain, factor: number, at = 0.5): Domain {
  const width = win.end - win.start
  const next = Math.min(full.end - full.start, Math.max(MIN_WINDOW_MS, width / factor))
  const anchor = win.start + width * at
  return clampWindow({ start: anchor - next * at, end: anchor + next * (1 - at) }, full)
}

/** Move the window by a share of its width, staying inside the full domain. */
export function panWindow(win: Domain, full: Domain, share: number): Domain {
  const width = win.end - win.start
  return clampWindow({ start: win.start + width * share, end: win.end + width * share }, full)
}

export function clampWindow(win: Domain, full: Domain): Domain {
  const width = Math.min(win.end - win.start, full.end - full.start)
  const start = Math.min(Math.max(win.start, full.start), full.end - width)
  return { start, end: start + width }
}

const steps = [1, 5, 10, 30, 60, 300, 600, 1800, 3600, 3 * 3600, 6 * 3600, 12 * 3600, 86400, 3 * 86400, 7 * 86400].map((s) => s * 1000)

/** Tick times for a window, no closer than minGapMs apart, on round clock boundaries. */
export function ticks(win: Domain, pxWidth: number, minPx = 90): number[] {
  const width = win.end - win.start
  if (width <= 0 || pxWidth <= 0) return []
  const wanted = (width / pxWidth) * minPx
  const step = steps.find((s) => s >= wanted) ?? steps.at(-1) ?? 86_400_000
  const out: number[] = []
  const offset = new Date(win.start).getTimezoneOffset() * 60_000
  for (let t = Math.ceil((win.start - offset) / step) * step + offset; t <= win.end; t += step) out.push(t)
  return out
}

export function tickLabel(t: number, win: Domain): string {
  const d = new Date(t)
  const long = win.end - win.start > 36 * 3600_000
  const fine = win.end - win.start < 600_000
  const time = d.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", second: fine ? "2-digit" : undefined })
  return long ? `${d.toLocaleDateString("en-GB", { day: "numeric", month: "short" })} ${time}` : time
}

export const laneLabel = (lane: string): string => (lane === "" ? "Whole conversation" : `Lane ${lane}`)

export const failedExit = (s: TimelineSpan): boolean => s.endMs !== null && s.exit !== "" && s.exit !== "accepted"

export function spanTokens(s: TimelineSpan): number {
  return s.tokensIn + s.tokensOut + s.cacheRead + s.cacheWrite
}

export const waitLabels: Record<string, string> = {
  question: "Waiting for an answer",
  blocked: "Blocked until a person answers",
  "plan-confirm": "Waiting for the plan to be confirmed",
  approval: "Waiting for a command approval",
}

export const waitLabel = (kind: string): string => waitLabels[kind] ?? "Waiting on a person"
