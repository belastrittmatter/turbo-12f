import { DeviceMobile, DeviceTablet, Images, Laptop } from "@phosphor-icons/react"

import type { VisualPair } from "@/api/types"
import { formatNumber } from "@/lib/format"

export type Pair = VisualPair
export type Device = "phone" | "tablet" | "desktop" | "other"
export type Side = "before" | "after"

export const deviceOf = (p: Pair): Device => (p.width <= 0 ? "other" : p.width <= 600 ? "phone" : p.width <= 1024 ? "tablet" : "desktop")
export const deviceLabel: Record<Device, string> = { phone: "Phone", tablet: "Tablet", desktop: "Desktop", other: "Other" }
export const DeviceGlyph = { phone: DeviceMobile, tablet: DeviceTablet, desktop: Laptop, other: Images }

export const evidenceUrl = (id: string, name: string) => `/api/c/${id}/evidence/${encodeURIComponent(name)}`

export const sizeOf = (p: Pair) => (p.width > 0 ? `${formatNumber(p.width)} × ${formatNumber(p.height)}` : "")

/** The short name of a pair: the screen and its viewport, never the whole finding. */
export const pairTitle = (p: Pair) => (p.width > 0 ? `${p.screen} at ${sizeOf(p)}` : p.screen || p.what)

/** The alt text of one screenshot of a pair. */
export const pairAlt = (p: Pair, side: Side) => `${pairTitle(p)}, ${side}`

/** What the check said about a screen the plan did not name; a screen the plan named has nothing more to say. */
export const findingOf = (p: Pair) => (p.predicted ? "" : p.what)

export const pairKey = (p: Pair) => `${p.before}|${p.after}`
