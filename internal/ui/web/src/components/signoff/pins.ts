import { useCallback, useState } from "react"

import { formatNumber } from "@/lib/format"
import { findingOf, pairKey, pairTitle, type Pair, type Side } from "./pairs"

/** A note dropped on a screenshot. Its place is in the screenshot's own pixels, so it stays put when the view zooms. */
export type Pin = {
  id: string
  n: number
  side: Side
  x: number
  y: number
  note: string
  /** The issue this comment became. */
  issue?: { number: number; url: string }
}

export type Pins = {
  of: (p: Pair) => Pin[]
  count: (p: Pair) => number
  add: (p: Pair, pin: Omit<Pin, "id" | "n">) => void
  remove: (p: Pair, id: string) => void
  filed: (p: Pair, ids: string[], issue: NonNullable<Pin["issue"]>) => void
}

/** Comments live with the page that shows the screenshots, so closing the viewer does not lose them. */
export function usePins(): Pins {
  const [all, setAll] = useState<{ pins: Record<string, Pin[]>; used: Record<string, number> }>({ pins: {}, used: {} })

  /** A pin's number is never reused after it is deleted, so an id never means two comments. */
  const add = useCallback((p: Pair, pin: Omit<Pin, "id" | "n">) => {
    const key = pairKey(p)
    setAll((s) => {
      const n = (s.used[key] ?? 0) + 1
      return { pins: { ...s.pins, [key]: [...(s.pins[key] ?? []), { ...pin, id: `pin-${key}-${n}`, n }] }, used: { ...s.used, [key]: n } }
    })
  }, [])
  const remove = useCallback((p: Pair, id: string) => {
    setAll((s) => ({ ...s, pins: { ...s.pins, [pairKey(p)]: (s.pins[pairKey(p)] ?? []).filter((c) => c.id !== id) } }))
  }, [])
  const filed = useCallback((p: Pair, ids: string[], issue: NonNullable<Pin["issue"]>) => {
    setAll((s) => ({ ...s, pins: { ...s.pins, [pairKey(p)]: (s.pins[pairKey(p)] ?? []).map((c) => (ids.includes(c.id) ? { ...c, issue } : c)) } }))
  }, [])
  const of = useCallback((p: Pair) => all.pins[pairKey(p)] ?? [], [all])
  const count = useCallback((p: Pair) => (all.pins[pairKey(p)] ?? []).length, [all])
  return { of, count, add, remove, filed }
}

const firstLine = (s: string) => s.trim().split("\n")[0] ?? ""
const clip = (s: string, n: number) => (s.length > n ? `${s.slice(0, n - 1).trimEnd()}…` : s)

/** The words an issue about these comments starts with. */
export function issueTitle(p: Pair, pins: Pin[]): string {
  const first = pins[0]
  if (pins.length === 1 && first) return clip(`${pairTitle(p)}: ${firstLine(first.note)}`, 100)
  return clip(`${pairTitle(p)}: ${pins.length} visual comments`, 100)
}

/**
 * The issue's text: where the screen is, what was said and where on the screenshot, and a link to the saved
 * screenshot for anyone who opens the issue without the pictures.
 */
export function issueBody(p: Pair, pins: Pin[], links: Record<Side, string>): string {
  const lines = [`**Screen:** ${p.screen || pairTitle(p)}`]
  if (p.width > 0) lines.push(`**Viewport:** ${formatNumber(p.width)} × ${formatNumber(p.height)}`)
  const finding = findingOf(p)
  if (finding) lines.push(`**What the check said:** ${finding}`)
  lines.push("", "### Comments", "")
  for (const c of pins) {
    const note = c.note.trim().split("\n").join("\n   ")
    lines.push(`${c.n}. ${note}`, `   _On the ${c.side} screenshot, ${formatNumber(Math.round(c.x))} px across and ${formatNumber(Math.round(c.y))} px down._`)
  }
  const sides = (["before", "after"] as const).filter((s) => pins.some((c) => c.side === s))
  lines.push("", ...sides.map((s) => `Saved ${s} screenshot: ${links[s]}`))
  return lines.join("\n")
}
