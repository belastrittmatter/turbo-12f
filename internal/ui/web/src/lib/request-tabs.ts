import {
  ChatCircleText,
  ChartLineUp,
  ClipboardText,
  GearSix,
  Gauge,
  ListChecks,
  Pulse,
  Rocket,
  Bug,
  Scales,
  SquaresFour,
  type Icon,
} from "@phosphor-icons/react"

export type TabSlug = "" | "overview" | "progress" | "report" | "acceptance" | "release" | "settings"
export type ApiSlug = TabSlug | "conversation" | "decisions" | "trace" | "quality" | "bugbash"

export type RequestTab = { slug: TabSlug; label: string; icon: Icon }

export const requestTabs: RequestTab[] = [
  { slug: "", label: "Conversation", icon: ChatCircleText },
  { slug: "overview", label: "Overview", icon: SquaresFour },
  { slug: "progress", label: "Progress", icon: ChartLineUp },
  { slug: "report", label: "Report", icon: ClipboardText },
  { slug: "acceptance", label: "Checks", icon: ListChecks },
  { slug: "release", label: "Visuals & sign-off", icon: Rocket },
  { slug: "settings", label: "Settings", icon: GearSix },
]

export type ReportSection = "summary" | "decisions" | "quality" | "cost"
export type ReleaseSection = "gate" | "bugbash"

export type Shortcut = { label: string; icon: Icon; slug: TabSlug; section?: string; detailed?: boolean; operatorOnly?: boolean }

export const requestShortcuts: Shortcut[] = [
  ...requestTabs.map((t): Shortcut => ({ label: t.label, icon: t.icon, slug: t.slug })),
  { label: "Decisions", icon: Scales, slug: "report", section: "decisions" },
  { label: "Quality", icon: Gauge, slug: "report", section: "quality", operatorOnly: true },
  { label: "Activity", icon: Pulse, slug: "progress", detailed: true },
  { label: "Bug bash", icon: Bug, slug: "release", section: "bugbash" },
]

function query(params: Record<string, string | false | undefined>): string {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v) q.set(k, v)
  const s = q.toString()
  return s ? `?${s}` : ""
}

export function requestPath(id: string, slug: TabSlug, detailed = false): string {
  return `${slug === "" ? `/c/${id}` : `/c/${id}/${slug}`}${query({ view: detailed && "detailed" })}`
}

export function sectionPath(id: string, slug: TabSlug, section: string, detailed = false): string {
  return `/c/${id}/${slug}${query({ section, view: detailed && "detailed" })}`
}

export function apiPath(id: string, slug: ApiSlug, detailed: boolean): string {
  const path =
    slug === "" || slug === "conversation"
      ? `/api/c/${id}/conversation`
      : slug === "progress"
        ? `/api/c/${id}`
        : `/api/c/${id}/${slug}`
  return `${path}${query({ view: detailed && "detailed" })}`
}
