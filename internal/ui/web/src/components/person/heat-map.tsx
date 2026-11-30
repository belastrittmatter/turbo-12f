import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from "react"

import type { ActivityKind, ActivityPage } from "@/api/types"
import { actionsLabel, buildWeeks, formatLong, formatShort, kindCount, kindOrder, monthLabels, neighbour, type HeatCell } from "@/lib/heat-map"
import { cn } from "@/lib/utils"

/**
 * Five shades from the plum rule to orchid, drawn from tokens so dark and light both work. The count and the date are
 * always in the tooltip and the cell's label, so colour is never the only carrier.
 */
const shades = [
  "bg-muted ring-1 ring-inset ring-border",
  "bg-[color-mix(in_oklab,var(--primary)_18%,var(--plum-rule))] ring-1 ring-inset ring-foreground/10",
  "bg-[color-mix(in_oklab,var(--primary)_45%,var(--plum-rule))] ring-1 ring-inset ring-foreground/10",
  "bg-[color-mix(in_oklab,var(--primary)_75%,var(--plum-rule))] ring-1 ring-inset ring-foreground/10",
  "bg-primary ring-1 ring-inset ring-foreground/10",
] as const

/** A cell is never smaller than this; below the width it needs, the graph scrolls. */
const MIN_CELL = 10
const GAP = 3
const LABEL = 32
const weekdayLabels = ["", "Mon", "", "Wed", "", "Fri", ""]

function cellLabel(cell: HeatCell) {
  const kinds = kindOrder.flatMap((k) => (cell.kinds[k] ? [kindCount(k, cell.kinds[k])] : []))
  return `${actionsLabel(cell.count)} on ${formatLong(cell.date)}${kinds.length ? `: ${kinds.join(", ")}` : ""}`
}

/** The legend: Less, the five shades, More. */
export function HeatLegend({ className }: { className?: string }) {
  return (
    <div className={cn("text-muted-foreground flex items-center gap-1.5 text-xs", className)} aria-hidden>
      <span>Less</span>
      {shades.map((s, i) => (
        <span key={i} className={cn("size-3 rounded-[3px]", s)} />
      ))}
      <span>More</span>
    </div>
  )
}

/**
 * The activity graph: weeks as columns, days as rows, Sunday first. One tab stop; arrow keys move between days (left
 * and right a week, up and down a day), Home and End jump to the ends of the row, Enter or Space picks the day to
 * filter the feed with. The tooltip follows hover and focus.
 */
export function HeatMap({ page, selected, onSelect, label }: { page: ActivityPage; selected?: string | null; onSelect?: (date: string | null) => void; label: string }) {
  const weeks = useMemo(() => buildWeeks(page), [page])
  const months = useMemo(() => monthLabels(weeks), [weeks])
  const home = page.year === 0 ? page.end : (page.days.at(-1)?.date ?? page.start)
  const [stop, setStop] = useState(home)
  const [tip, setTip] = useState<{ cell: HeatCell; left: number; top: number } | null>(null)
  const root = useRef<HTMLDivElement>(null)
  const scroller = useRef<HTMLDivElement>(null)
  const tipId = useId()

  // The tab stop returns to the latest day when the window changes; the default view opens on its right edge, today.
  useEffect(() => {
    setStop(home)
    setTip(null)
    if (scroller.current) scroller.current.scrollLeft = page.year === 0 ? scroller.current.scrollWidth : 0
  }, [home, page.year, page.start])

  const move = (e: KeyboardEvent<HTMLButtonElement>, date: string) => {
    const next = neighbour(date, e.key, page)
    if (e.key === "Escape") {
      setTip(null)
      return
    }
    if (!next) return
    e.preventDefault()
    setStop(next)
    root.current?.querySelector<HTMLButtonElement>(`[data-date="${next}"]`)?.focus()
  }

  // The tooltip sits above the cell, measured when it opens and kept inside the graph's box.
  const show = (cell: HeatCell, el: HTMLElement) => {
    const box = root.current?.getBoundingClientRect()
    const at = el.getBoundingClientRect()
    if (!box) return
    const middle = at.left - box.left + at.width / 2
    setTip({ cell, left: Math.min(Math.max(middle, 80), Math.max(box.width - 80, 80)), top: at.top - box.top - 4 })
  }
  const kinds = tip ? kindOrder.filter((k: ActivityKind) => tip.cell.kinds[k]) : []
  const columns = `${LABEL}px repeat(${weeks.length}, minmax(${MIN_CELL}px, 1fr))`

  return (
    <div ref={root} className="relative">
      <div ref={scroller} className="overflow-x-auto pt-1 pb-2">
        <div style={{ minWidth: LABEL + weeks.length * (MIN_CELL + GAP) }}>
          <div aria-hidden className="text-muted-foreground grid h-4 text-xs" style={{ gridTemplateColumns: columns, columnGap: GAP }}>
            <span />
            {months.map((m, i) => (
              <span key={i} className="relative">
                <span className="absolute top-0 left-0 whitespace-nowrap">{m}</span>
              </span>
            ))}
          </div>
          <div role="grid" aria-label={label} aria-describedby={tip ? tipId : undefined} className="grid" style={{ rowGap: GAP }}>
            {weekdayLabels.map((day, row) => (
              <div key={row} role="row" className="grid items-center" style={{ gridTemplateColumns: columns, columnGap: GAP }}>
                <span role="rowheader" aria-hidden={!day} className="text-muted-foreground text-xs">
                  {day}
                </span>
                {weeks.map((week, col) => {
                  const cell = week[row]
                  if (!cell) return <span key={col} role="presentation" />
                  return (
                    <button
                      key={col}
                      type="button"
                      role="gridcell"
                      data-date={cell.date}
                      data-level={cell.level}
                      tabIndex={stop === cell.date ? 0 : -1}
                      aria-label={cellLabel(cell)}
                      aria-selected={selected === cell.date}
                      onClick={() => onSelect?.(selected === cell.date ? null : cell.date)}
                      onKeyDown={(e) => move(e, cell.date)}
                      onFocus={(e) => {
                        setStop(cell.date)
                        show(cell, e.currentTarget)
                      }}
                      onBlur={() => setTip(null)}
                      onMouseEnter={(e) => show(cell, e.currentTarget)}
                      onMouseLeave={() => setTip(null)}
                      className={cn(
                        "aspect-square w-full cursor-pointer rounded-[3px] outline-none",
                        "focus-visible:outline-ring focus-visible:outline-2 focus-visible:outline-offset-2",
                        "aria-selected:outline-foreground aria-selected:outline-2 aria-selected:outline-offset-1",
                        shades[cell.level],
                      )}
                    />
                  )
                })}
              </div>
            ))}
          </div>
        </div>
      </div>
      {tip && (
        <div
          id={tipId}
          role="tooltip"
          className="bg-popover text-popover-foreground pointer-events-none absolute z-10 w-max max-w-64 -translate-x-1/2 -translate-y-full rounded-md border px-2.5 py-1.5 text-xs shadow-md"
          style={{ left: tip.left, top: tip.top }}
        >
          <div className="font-medium">{actionsLabel(tip.cell.count)}</div>
          <div className="text-muted-foreground">{formatShort(tip.cell.date)}</div>
          {kinds.length > 0 && (
            <ul className="text-muted-foreground mt-1 grid gap-0.5">
              {kinds.map((k) => (
                <li key={k}>{kindCount(k, tip.cell.kinds[k] ?? 0)}</li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  )
}
