import { ArrowsHorizontal, CaretRight, MagnifyingGlassMinus, MagnifyingGlassPlus } from "@phosphor-icons/react"
import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent as ReactPointerEvent } from "react"
import { createPortal } from "react-dom"

import type { TimelinePage, TimelineSpan, TimelineWait } from "@/api/types"
import { formatModelName, harnessLabel } from "@/components/agent-tile"
import { Button } from "@/components/optics/button"
import { TOOLTIP_DELAY } from "@/components/optics/tooltip"
import { pollUnlessAway } from "@/lib/away"
import { formatDuration, formatNumber, formatUsd } from "@/lib/format"
import {
  endOf,
  failedExit,
  fitDomain,
  ganttLinks,
  ganttRows,
  laneLabel,
  panWindow,
  snapshotNow,
  spanKey,
  spanTokens,
  tickLabel,
  ticks,
  waitKey,
  waitLabel,
  zoomWindow,
  laneSummaries,
  type Domain,
  type GanttRow,
  type LaneItem,
  type LaneSummary,
} from "@/lib/gantt"
import { ownerOf, ownerOrder, owners } from "@/lib/owners"
import { stepLabel } from "@/lib/steps"
import { cn } from "@/lib/utils"

const LABEL_W = 176
const ROW_H = 30
const LANE_H = 26
const AXIS_H = 28
const BAR_H = 16

type Active = { kind: "span"; item: TimelineSpan } | { kind: "wait"; item: TimelineWait }

type Tip = { active: Active; x: number; y: number }

function useWidth(): [(el: HTMLDivElement | null) => void, number] {
  const [width, setWidth] = useState(0)
  const observer = useRef<ResizeObserver | null>(null)
  const ref = useCallback((el: HTMLDivElement | null) => {
    observer.current?.disconnect()
    observer.current = null
    if (!el) return
    setWidth(el.clientWidth)
    if (typeof ResizeObserver === "undefined") return
    observer.current = new ResizeObserver(() => setWidth(el.clientWidth))
    observer.current.observe(el)
  }, [])
  useEffect(() => () => observer.current?.disconnect(), [])
  return [ref, width]
}

const clock = (ms: number) => new Date(ms).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit", second: "2-digit" })

function spanSentence(s: TimelineSpan, end: number): string {
  const parts = [`${ownerOf(s.role).name}, ${stepLabel(s.role)}${s.mode ? `, ${s.mode}` : ""}`, `${harnessLabel(s.harness) || "unknown harness"}${s.model ? ` ${formatModelName(s.model)}` : ""}`]
  parts.push(s.endMs === null ? `running since ${clock(s.startMs)}` : `${formatDuration((end - s.startMs) / 1000)}`)
  parts.push(`${formatNumber(spanTokens(s))} tokens`, formatUsd(s.costUsd), `${s.toolCalls} tool calls, ${s.toolFailures} failed`)
  if (failedExit(s)) parts.push(`ended ${s.exit}`)
  return parts.join(", ")
}

const TIP_W = 256
const TIP_GAP = 12

/** Drawn in a portal at viewport coordinates so no card or scroller clips it, and kept inside the window: it flips
 * to the other side of the pointer when the bar is near the right or bottom edge. */
function Tooltip({ tip, domainEnd }: { tip: Tip; domainEnd: number }) {
  const ref = useRef<HTMLDivElement | null>(null)
  const [at, setAt] = useState<{ left: number; top: number } | null>(null)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const { offsetWidth: w, offsetHeight: h } = el
    const vw = document.documentElement.clientWidth
    const vh = document.documentElement.clientHeight
    const left = tip.x + TIP_GAP + w > vw - 4 ? tip.x - TIP_GAP - w : tip.x + TIP_GAP
    const top = tip.y + TIP_GAP + h > vh - 4 ? tip.y - TIP_GAP - h : tip.y + TIP_GAP
    setAt({ left: Math.min(Math.max(left, 4), Math.max(vw - w - 4, 4)), top: Math.min(Math.max(top, 4), Math.max(vh - h - 4, 4)) })
  }, [tip])
  return createPortal(
    <div
      ref={ref}
      role="tooltip"
      style={{ left: at?.left ?? 0, top: at?.top ?? 0, width: TIP_W, visibility: at ? "visible" : "hidden" }}
      className="bg-popover text-popover-foreground pointer-events-none fixed z-50 rounded-lg border p-3 text-xs shadow-md"
    >
      {tip.active.kind === "wait" ? (
        <WaitTip wait={tip.active.item} domainEnd={domainEnd} />
      ) : (
        <SpanTip span={tip.active.item} domainEnd={domainEnd} />
      )}
    </div>,
    document.body,
  )
}

function WaitTip({ wait, domainEnd }: { wait: TimelineWait; domainEnd: number }) {
  return (
    <div className="space-y-1">
      <p className="text-sm font-medium">{waitLabel(wait.kind)}</p>
      <p className="text-muted-foreground tabular-nums">
        {clock(wait.startMs)} to {wait.endMs === null ? "now" : clock(wait.endMs)}
      </p>
      <p className="tabular-nums">{formatDuration((endOf(wait, domainEnd) - wait.startMs) / 1000)} spent waiting</p>
    </div>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="font-medium tabular-nums">{value}</dd>
    </div>
  )
}

function SpanTip({ span: s, domainEnd }: { span: TimelineSpan; domainEnd: number }) {
  const seconds = (endOf(s, domainEnd) - s.startMs) / 1000
  return (
    <div className="space-y-2">
      <div>
        <p className="text-sm font-medium">
          {stepLabel(s.role)}
          <span className={cn("font-normal", ownerOf(s.role).text)}> · {ownerOf(s.role).name}</span>
          {s.mode ? <span className="text-muted-foreground font-normal"> · {s.mode}</span> : null}
        </p>
        <p className="text-muted-foreground">
          {harnessLabel(s.harness) || "Unknown harness"}
          {s.model ? ` · ${formatModelName(s.model)}` : ""}
        </p>
      </div>
      <dl className="grid grid-cols-2 gap-x-3 gap-y-1.5">
        <Stat label={s.endMs === null ? "Running for" : "Took"} value={formatDuration(seconds)} />
        <Stat label="Cost" value={s.costSource === "unpriced" ? "no price" : formatUsd(s.costUsd)} />
        <Stat label="Tokens in" value={formatNumber(s.tokensIn)} />
        <Stat label="Tokens out" value={formatNumber(s.tokensOut)} />
        <Stat label="Cache read" value={formatNumber(s.cacheRead)} />
        <Stat label="Cache write" value={formatNumber(s.cacheWrite)} />
        <Stat label="Tool calls" value={String(s.toolCalls)} />
        <Stat label="Failed calls" value={String(s.toolFailures)} />
      </dl>
      {s.costSource.startsWith("estimated") && <p className="text-muted-foreground">Cost estimated from tokens at list prices.</p>}
      {failedExit(s) && <p className="text-destructive">Ended: {s.exit}</p>}
    </div>
  )
}

function rowHeight(r: GanttRow): number {
  return r.kind === "lane" ? LANE_H : ROW_H
}

const itemLabel = (i: LaneItem) => (i.kind === "span" ? stepLabel(i.span.role) : waitLabel(i.wait.kind))

/** The wait stripe, as a plain background so a flex segment can wear it. */
const HATCH = "bg-[repeating-linear-gradient(45deg,var(--muted-foreground)_0_2px,var(--muted)_2px_6px)]"

/** A lane without a clock: its steps in order as one bar, each segment as wide as its share of the lane's time but never
 * thinner than a tap-sized sliver, so a short step stays visible however long the others ran. Below the bar sit the
 * steps with their durations. Wide pages draw the same lane on the shared time axis instead. */
function LaneStrip({ lane }: { lane: LaneSummary }) {
  return (
    <details className="group rounded-lg border">
      <summary className="hover:bg-muted/40 block list-none space-y-2 px-3 py-2.5 [&::-webkit-details-marker]:hidden">
        <span className="flex items-center justify-between gap-3">
          <span className="flex items-center gap-1.5 text-sm font-medium">
            <CaretRight className="text-muted-foreground size-3 transition-transform group-open:rotate-90" aria-hidden />
            {laneLabel(lane.lane)}
          </span>
          <span className="text-muted-foreground text-xs tabular-nums">
            {formatDuration((lane.endMs - lane.startMs) / 1000)}
            {lane.running ? " so far" : ""} · from {clock(lane.startMs)}
          </span>
        </span>
        <span className="flex h-4 gap-0.5" aria-hidden>
          {lane.items.map((i) => (
            <span
              key={i.key}
              style={{ flexGrow: Math.max(i.seconds, 1) }}
              className={cn(
                "min-w-2 basis-0 rounded-sm",
                i.kind === "wait" ? cn(HATCH, "border-muted-foreground/60 border") : ownerOf(i.span.role).bg,
                i.kind === "span" && failedExit(i.span) && "ring-destructive ring-2 ring-inset",
                i.endMs === null && "motion-safe:animate-pulse",
              )}
            />
          ))}
        </span>
      </summary>
      <ol className="divide-y border-t text-sm">
        {lane.items.map((i) => (
          <li key={i.key} className="flex items-center gap-2 px-3 py-1.5">
            <span
              className={cn("size-2.5 shrink-0 rounded-sm", i.kind === "wait" ? cn(HATCH, "border-muted-foreground/60 border") : ownerOf(i.span.role).bg)}
              aria-hidden
            />
            <span className="min-w-0 flex-1">
              <span className="block">
                {itemLabel(i)}
                {i.kind === "span" && i.span.mode ? <span className="text-muted-foreground"> · {i.span.mode}</span> : null}
              </span>
              {i.kind === "span" && failedExit(i.span) ? <span className="text-destructive block text-xs">Ended {i.span.exit}</span> : null}
            </span>
            <span className="text-muted-foreground shrink-0 text-xs tabular-nums">{clock(i.startMs)}</span>
            <span className="w-14 shrink-0 text-right text-xs font-medium tabular-nums">{i.endMs === null ? "running" : formatDuration(i.seconds)}</span>
          </li>
        ))}
      </ol>
    </details>
  )
}

/** The agent timeline of a conversation: one bar per agent invocation, grouped by lane then role, coloured by
 * harness, with the time spent waiting on people hatched. Zoom with the buttons, ctrl + wheel, or + and -; pan by
 * dragging or with the arrow keys; every bar can be focused to read its numbers. */
export function GanttChart({ page, now: nowProp }: { page: TimelinePage; now?: number }) {
  const running = page.spans.some((s) => s.endMs === null) || page.waits.some((w) => w.endMs === null)
  const [tick, setTick] = useState(() => Date.now())
  useEffect(() => {
    if (!running || nowProp !== undefined) return
    // The growing bars only need a clock while someone looks; a hidden tab would re-render the chart every second.
    return pollUnlessAway(() => setTick(Date.now()), 1000)
  }, [running, nowProp])
  const now = nowProp ?? snapshotNow(page.asOfMs, tick)
  const patternId = useId()
  const [measure, measured] = useWidth()
  const width = measured > 0 ? measured : 720
  const plotW = Math.max(width - LABEL_W, 120)
  const rows = useMemo(() => ganttRows(page), [page])
  const links = useMemo(() => ganttLinks(page), [page])
  const { tops, centres } = useMemo(() => {
    const tops: number[] = []
    const centres = new Map<string, { y: number; startMs: number; endMs: number | null }>()
    let at = AXIS_H
    for (const r of rows) {
      tops.push(at)
      const y = at + ROW_H / 2
      if (r.kind === "spans") for (const s of r.spans) centres.set(spanKey(s), { y, startMs: s.startMs, endMs: s.endMs })
      if (r.kind === "waits") for (const w of r.waits) centres.set(waitKey(w), { y, startMs: w.startMs, endMs: w.endMs })
      at += rowHeight(r)
    }
    return { tops, centres }
  }, [rows])
  const full = useMemo(() => fitDomain(page, now), [page, now])
  const [win, setWin] = useState<Domain | null>(null)
  const view = win ?? full
  const [tip, setTip] = useState<Tip | null>(null)
  const drag = useRef<{ x: number; win: Domain } | null>(null)
  const box = useRef<HTMLDivElement | null>(null)

  const lanes = useMemo(() => laneSummaries(page, now), [page, now])
  const x = (t: number) => LABEL_W + ((t - view.start) / (view.end - view.start)) * plotW
  const height = AXIS_H + rows.reduce((h, r) => h + rowHeight(r), 0) + 8
  const zoomed = win !== null && (win.end - win.start < full.end - full.start - 1 || win.start !== full.start)

  const zoom = (factor: number, at = 0.5) => setWin(zoomWindow(view, full, factor, at))
  const pan = (share: number) => setWin(panWindow(view, full, share))
  const reset = () => {
    setWin(null)
    setTip(null)
  }

  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === "ArrowLeft") pan(-0.2)
    else if (e.key === "ArrowRight") pan(0.2)
    else if (e.key === "+" || e.key === "=") zoom(1.5)
    else if (e.key === "-") zoom(1 / 1.5)
    else if (e.key === "0") reset()
    else if (e.key === "Escape") setTip(null)
    else return
    e.preventDefault()
  }

  const live = useRef({ view, full, plotW })
  useEffect(() => {
    live.current = { view, full, plotW }
  })
  useEffect(() => {
    const el = box.current
    if (!el) return
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey) return
      e.preventDefault()
      const cur = live.current
      const at = Math.min(1, Math.max(0, (e.clientX - el.getBoundingClientRect().left - LABEL_W) / cur.plotW))
      setWin(zoomWindow(cur.view, cur.full, e.deltaY < 0 ? 1.25 : 1 / 1.25, at))
    }
    el.addEventListener("wheel", onWheel, { passive: false })
    return () => el.removeEventListener("wheel", onWheel)
  }, [])

  const onDown = (e: ReactPointerEvent<SVGRectElement>) => {
    drag.current = { x: e.clientX, win: view }
    e.currentTarget.setPointerCapture(e.pointerId)
    setTip(null)
  }
  const onMove = (e: ReactPointerEvent<SVGRectElement>) => {
    const d = drag.current
    if (!d) return
    const dx = e.clientX - d.x
    const shift = (-dx / plotW) * (d.win.end - d.win.start)
    setWin(panWindow(d.win, full, shift / (d.win.end - d.win.start)))
  }
  const onUp = (e: ReactPointerEvent<SVGRectElement>) => {
    drag.current = null
    e.currentTarget.releasePointerCapture(e.pointerId)
  }

  const show = (active: Active, el: Element, pointer?: { clientX: number; clientY: number }) => {
    const r = el.getBoundingClientRect()
    setTip({ active, x: pointer?.clientX ?? r.left + r.width / 2, y: pointer?.clientY ?? r.top })
  }

  const hoverTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  useEffect(() => () => clearTimeout(hoverTimer.current ?? undefined), [])
  const hide = () => {
    clearTimeout(hoverTimer.current ?? undefined)
    setTip(null)
  }
  /** A pointer gets the tooltip after the same pause as every other tooltip; once one is open it follows at once. */
  const hover = (active: Active, el: Element, e: { clientX: number; clientY: number }) => {
    const at = { clientX: e.clientX, clientY: e.clientY }
    clearTimeout(hoverTimer.current ?? undefined)
    if (tip) show(active, el, at)
    else hoverTimer.current = setTimeout(() => show(active, el, at), TOOLTIP_DELAY)
  }

  const present = useMemo(() => new Set(page.spans.map((s) => ownerOf(s.role).id)), [page.spans])
  const axis = ticks(view, plotW)
  const connectors = links.flatMap((l) => {
    const a = centres.get(l.from)
    const b = centres.get(l.to)
    if (!a || !b || a.endMs === null) return []
    const x1 = Math.max(x(a.endMs), x(a.startMs) + 3)
    const x2 = Math.max(x(b.startMs), x1)
    if (x2 < LABEL_W || x1 > LABEL_W + plotW) return []
    const mid = (x1 + x2) / 2
    return [{ key: `${l.from}>${l.to}`, d: a.y === b.y ? `M${x1} ${a.y}H${x2}` : `M${x1} ${a.y}H${mid}V${b.y}H${x2}` }]
  })

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <ul className="text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs" aria-label="Legend">
          {ownerOrder
            .filter((o) => present.has(o))
            .map((o) => (
              <li key={o} className="inline-flex items-center gap-1.5">
                <span className={cn("size-2.5 rounded-sm", owners[o].bg)} aria-hidden />
                {owners[o].name}
              </li>
            ))}
          {page.waits.length > 0 && (
            <li className="inline-flex items-center gap-1.5">
              <svg width="12" height="12" aria-hidden className="rounded-sm border">
                <defs>
                  <pattern id={`${patternId}-legend`} width="4" height="4" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
                    <rect width="1.6" height="4" className="fill-muted-foreground" />
                  </pattern>
                </defs>
                <rect width="12" height="12" fill={`url(#${patternId}-legend)`} />
              </svg>
              Waiting on a person
            </li>
          )}
          {page.spans.some(failedExit) && (
            <li className="inline-flex items-center gap-1.5">
              <span className="border-destructive size-2.5 rounded-sm border-2" aria-hidden />
              Did not finish cleanly
            </li>
          )}
        </ul>
        <div className="flex items-center gap-1 @max-2xl/main:hidden" role="group" aria-label="Zoom the timeline">
          <Button type="button" variant="outline" size="icon" aria-label="Zoom in" onClick={() => zoom(1.5)}>
            <MagnifyingGlassPlus aria-hidden />
          </Button>
          <Button type="button" variant="outline" size="icon" aria-label="Zoom out" disabled={!zoomed} onClick={() => zoom(1 / 1.5)}>
            <MagnifyingGlassMinus aria-hidden />
          </Button>
          <Button type="button" variant="ghost" size="sm" disabled={!zoomed} onClick={reset}>
            <ArrowsHorizontal aria-hidden /> Fit all
          </Button>
        </div>
      </div>

      <div
        ref={(el) => {
          box.current = el
          measure(el)
        }}
        role="group"
        aria-label="Agent timeline. Arrow keys pan, plus and minus zoom, zero fits everything."
        tabIndex={0}
        onKeyDown={onKey}
        onMouseLeave={() => setTip(null)}
        className="focus-visible:ring-ring/50 relative overflow-hidden rounded-lg border outline-none focus-visible:ring-2 @max-2xl/main:hidden"
      >
        <svg width={width} height={height} role="presentation" className="block select-none">
          <defs>
            <pattern id={`${patternId}-wait`} width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
              <rect width="7" height="7" className="fill-muted" />
              <rect width="2.4" height="7" className="fill-muted-foreground/70" />
            </pattern>
            <clipPath id={`${patternId}-plot`}>
              <rect x={LABEL_W} y={0} width={plotW} height={height} />
            </clipPath>
          </defs>

          <rect
            x={LABEL_W}
            y={0}
            width={plotW}
            height={height}
            className="cursor-grab fill-transparent active:cursor-grabbing"
            onPointerDown={onDown}
            onPointerMove={onMove}
            onPointerUp={onUp}
            onPointerCancel={onUp}
          />

          <g aria-hidden>
            {axis.map((t) => (
              <g key={t}>
                <line x1={x(t)} x2={x(t)} y1={AXIS_H - 4} y2={height} className="stroke-border" strokeDasharray="2 3" />
                <text x={x(t)} y={AXIS_H - 10} textAnchor="middle" className="fill-muted-foreground text-[10px] tabular-nums">
                  {tickLabel(t, view)}
                </text>
              </g>
            ))}
            <line x1={0} x2={width} y1={AXIS_H} y2={AXIS_H} className="stroke-border" />
          </g>

          {rows.map((r, i) => r.kind === "lane" && <rect key={r.key} x={0} y={tops[i]} width={width} height={LANE_H} className="fill-muted/50" aria-hidden />)}

          <g aria-hidden className="pointer-events-none" clipPath={`url(#${patternId}-plot)`}>
            {connectors.map((c) => (
              <path key={c.key} d={c.d} fill="none" strokeWidth={1} className="stroke-muted-foreground/50" />
            ))}
          </g>

          {rows.map((r, i) => {
            const top = tops[i] ?? 0
            if (r.kind === "lane") {
              return (
                <g key={r.key}>
                  <text x={10} y={top + LANE_H / 2 + 4} className="fill-foreground text-xs font-medium">
                    {laneLabel(r.lane)}
                  </text>
                </g>
              )
            }
            const barY = top + (ROW_H - BAR_H) / 2
            return (
              <g key={r.key}>
                {r.kind === "spans" ? (
                  <>
                    <circle cx={26} cy={top + ROW_H / 2} r={3} className={ownerOf(r.role).fill} aria-hidden />
                    <text x={36} y={top + ROW_H / 2 + 4} className="fill-muted-foreground text-xs">
                      {stepLabel(r.role)}
                    </text>
                  </>
                ) : (
                  <text x={22} y={top + ROW_H / 2 + 4} className="fill-muted-foreground text-xs">
                    Waiting on a person
                  </text>
                )}
                <g clipPath={`url(#${patternId}-plot)`}>
                  {r.kind === "spans"
                    ? r.spans.map((s) => {
                        const x0 = x(s.startMs)
                        const w = Math.max(x(endOf(s, full.end)) - x0, 3)
                        if (x0 + w < LABEL_W || x0 > LABEL_W + plotW) return null
                        const failed = failedExit(s)
                        const badge = s.model && w > 96 ? formatModelName(s.model) : ""
                        return (
                          <g
                            key={s.id}
                            tabIndex={0}
                            role="img"
                            data-slot="tooltip-trigger"
                            aria-label={spanSentence(s, endOf(s, full.end))}
                            className="outline-none [&:focus-visible>rect]:stroke-foreground [&:focus-visible>rect]:stroke-2"
                            onPointerEnter={(e) => hover({ kind: "span", item: s }, e.currentTarget, e)}
                            onPointerMove={(e) => hover({ kind: "span", item: s }, e.currentTarget, e)}
                            onPointerLeave={hide}
                            onFocus={(e) => show({ kind: "span", item: s }, e.currentTarget)}
                            onBlur={hide}
                          >
                            <rect
                              x={x0}
                              y={barY}
                              width={w}
                              height={BAR_H}
                              rx={3}
                              className={cn(ownerOf(s.role).fill, failed && "stroke-destructive stroke-2")}
                              strokeDasharray={s.endMs === null ? "4 2" : undefined}
                            />
                            {badge && (
                              <svg x={Math.max(x0, LABEL_W) + 5} y={barY} width={Math.max(w - 10, 0)} height={BAR_H}>
                                <text x={0} y={BAR_H / 2 + 3.5} className="fill-background text-[10px] font-medium">
                                  {badge}
                                </text>
                              </svg>
                            )}
                          </g>
                        )
                      })
                    : r.waits.map((w) => {
                        const x0 = x(w.startMs)
                        const wd = Math.max(x(endOf(w, full.end)) - x0, 3)
                        if (x0 + wd < LABEL_W || x0 > LABEL_W + plotW) return null
                        return (
                          <g
                            key={w.id}
                            tabIndex={0}
                            role="img"
                            data-slot="tooltip-trigger"
                            aria-label={`${waitLabel(w.kind)}, ${formatDuration((endOf(w, full.end) - w.startMs) / 1000)}${w.endMs === null ? ", still waiting" : ""}`}
                            className="outline-none [&:focus-visible>rect]:stroke-foreground [&:focus-visible>rect]:stroke-2"
                            onPointerEnter={(e) => hover({ kind: "wait", item: w }, e.currentTarget, e)}
                            onPointerMove={(e) => hover({ kind: "wait", item: w }, e.currentTarget, e)}
                            onPointerLeave={hide}
                            onFocus={(e) => show({ kind: "wait", item: w }, e.currentTarget)}
                            onBlur={hide}
                          >
                            <rect x={x0} y={barY} width={wd} height={BAR_H} rx={3} fill={`url(#${patternId}-wait)`} className="stroke-muted-foreground/60" strokeDasharray={w.endMs === null ? "4 2" : undefined} />
                          </g>
                        )
                      })}
                </g>
              </g>
            )
          })}
        </svg>
        {tip && <Tooltip tip={tip} domainEnd={full.end} />}
      </div>

      <div className="space-y-2 @2xl/main:hidden">
        {lanes.map((l) => (
          <LaneStrip key={l.lane} lane={l} />
        ))}
      </div>

      <details className="text-sm">
        <summary className="text-muted-foreground hover:text-foreground select-none">Show the same numbers as a table</summary>
        <div className="mt-2 overflow-x-auto rounded-lg border">
          <table className="w-full text-left text-xs tabular-nums">
            <thead className="bg-muted/50 text-muted-foreground">
              <tr>
                <th scope="col" className="px-3 py-2 font-medium">Lane</th>
                <th scope="col" className="px-3 py-2 font-medium">Role</th>
                <th scope="col" className="px-3 py-2 font-medium">Harness and model</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Started</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Took</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Tokens</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Cost</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Tool calls</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {page.spans.map((s) => (
                <tr key={s.id}>
                  <td className="px-3 py-1.5">{laneLabel(s.lane)}</td>
                  <td className="px-3 py-1.5">{stepLabel(s.role)}</td>
                  <td className="px-3 py-1.5">{[harnessLabel(s.harness), formatModelName(s.model)].filter(Boolean).join(" · ") || "Unknown"}</td>
                  <td className="px-3 py-1.5 text-right">{clock(s.startMs)}</td>
                  <td className="px-3 py-1.5 text-right">{s.endMs === null ? "running" : formatDuration((s.endMs - s.startMs) / 1000)}</td>
                  <td className="px-3 py-1.5 text-right">{formatNumber(spanTokens(s))}</td>
                  <td className="px-3 py-1.5 text-right">{formatUsd(s.costUsd)}</td>
                  <td className="px-3 py-1.5 text-right">
                    {s.toolCalls}
                    {s.toolFailures > 0 ? ` (${s.toolFailures} failed)` : ""}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  )
}
