import {
  Bug,
  ChartLineUp,
  ChatCircleText,
  ChatsCircle,
  ClipboardText,
  Database,
  Files,
  FlowArrow,
  Gauge,
  GearSix,
  GitBranch,
  Key,
  Kanban,
  ListChecks,
  Pulse,
  Rocket,
  RocketLaunch,
  Scales,
  Scroll,
  SlidersHorizontal,
  SquaresFour,
  Terminal,
  UsersThree,
  Warning,
  type Icon,
} from "@phosphor-icons/react"

export type ApiSlug =
  | ""
  | "conversation"
  | "overview"
  | "progress"
  | "report"
  | "acceptance"
  | "release"
  | "settings"
  | "decisions"
  | "trace"
  | "quality"
  | "bugbash"
  | "questions"

/** Places a link may name: the conversation's own pages, and the retired page names that still resolve to their new home. */
export type TabSlug =
  | ""
  | "overview"
  | "evidence"
  | "signoff"
  | "settings"
  | "progress"
  | "report"
  | "acceptance"
  | "release"
  | "conversation"
  | "decisions"
  | "quality"
  | "trace"
  | "bugbash"

export type SignoffSection = "gate" | "report" | "checks" | "bugbash" | "quality"
export type SettingsSection = "general" | "actions" | "preferences"
export type EvidenceSection = "questions" | "decisions" | "plan" | "factory" | "logs"

export type ConversationLink = { label: string; icon: Icon; path: string; operatorOnly?: boolean }

export const overviewLink: ConversationLink = { label: "Overview", icon: SquaresFour, path: "overview" }
export const chatLink: ConversationLink = { label: "Conversation", icon: ChatCircleText, path: "" }
export const signoffLink: ConversationLink = { label: "Sign-off", icon: Rocket, path: "signoff" }
export const evidenceLink: ConversationLink = { label: "Evidence", icon: Files, path: "evidence/questions" }
export const settingsLink: ConversationLink = { label: "Settings", icon: GearSix, path: "settings/general" }

export const evidenceLinks: ConversationLink[] = [
  { label: "Questions", icon: ChatsCircle, path: "evidence/questions" },
  { label: "Decisions", icon: Scales, path: "evidence/decisions" },
  { label: "Plan", icon: ClipboardText, path: "evidence/plan" },
  { label: "Factory", icon: FlowArrow, path: "evidence/factory" },
  { label: "Logs", icon: Terminal, path: "evidence/logs" },
]

export const settingsLinks: ConversationLink[] = [
  { label: "General", icon: GearSix, path: "settings/general" },
  { label: "Actions", icon: Pulse, path: "settings/actions" },
  { label: "Preferences", icon: SlidersHorizontal, path: "settings/preferences" },
]

/** Every page of a conversation a person can jump to, in sidebar order. */
export const conversationLinks: ConversationLink[] = [
  overviewLink,
  chatLink,
  ...evidenceLinks,
  signoffLink,
  { label: "Checks", icon: ListChecks, path: "signoff?section=checks" },
  { label: "Bug bash", icon: Bug, path: "signoff?section=bugbash" },
  ...settingsLinks,
]

/** A project's settings, one page each, like a conversation's; the danger zone is the Operator's alone. */
export type ProjectSettingsSection = "general" | "preferences" | "access" | "danger"

export const projectSettingsLink: ConversationLink = { label: "Settings", icon: GearSix, path: "settings/general" }

export const projectSettingsLinks: (ConversationLink & { section: ProjectSettingsSection })[] = [
  { label: "General", icon: GearSix, path: "settings/general", section: "general" },
  { label: "Preferences", icon: SlidersHorizontal, path: "settings/preferences", section: "preferences" },
  { label: "Access", icon: UsersThree, path: "settings/access", section: "access" },
  { label: "Danger zone", icon: Warning, path: "settings/danger", section: "danger", operatorOnly: true },
]

/** The sections of a project, in sidebar order; `path` is under /p/:project. */
export const projectLinks: ConversationLink[] = [
  { label: "Overview", icon: SquaresFour, path: "" },
  { label: "Board", icon: Kanban, path: "board" },
  { label: "Deployment", icon: RocketLaunch, path: "deployments" },
  { label: "CI", icon: GitBranch, path: "ci" },
  { label: "Logs", icon: Scroll, path: "logs" },
  { label: "Analytics", icon: ChartLineUp, path: "analytics" },
  { label: "Environment Variables", icon: Key, path: "env" },
  { label: "Storage", icon: Database, path: "storage" },
  { label: "Usage", icon: Gauge, path: "usage" },
  projectSettingsLink,
]

export function projectPath(project: string, path = ""): string {
  const base = `/p/${encodeURIComponent(project)}`
  return path === "" ? base : `${base}/${path}`
}

function query(params: Record<string, string | false | undefined>): string {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v) q.set(k, v)
  const s = q.toString()
  return s ? `?${s}` : ""
}

function withQuery(path: string, detailed: boolean): string {
  if (!detailed) return path
  return `${path}${path.includes("?") ? "&" : "?"}view=detailed`
}

/** The address of a conversation page, given its path under /c/:id (for example "evidence/questions"). */
export function conversationPath(id: string, path: string, detailed = false): string {
  return withQuery(path === "" ? `/c/${id}` : `/c/${id}/${path}`, detailed)
}

/** Where a retired page name (and its ?section) lives now. Pages that merged into another land on that page. */
export function movedPath(slug: TabSlug, section = ""): string {
  switch (slug) {
    case "":
    case "conversation":
      return ""
    case "overview":
    case "progress":
      return "overview"
    case "report":
      if (section === "decisions") return "evidence/decisions"
      if (section === "quality") return "signoff?section=quality"
      if (section === "cost") return "overview#spend"
      return "signoff?section=report"
    case "decisions":
      return "evidence/decisions"
    case "quality":
      return "signoff?section=quality"
    case "trace":
      return "evidence/logs"
    case "acceptance":
      return "signoff?section=checks"
    case "release":
    case "bugbash":
      return section === "bugbash" || slug === "bugbash" ? "signoff?section=bugbash" : "signoff"
    case "signoff":
      return section ? `signoff?section=${section}` : "signoff"
    case "evidence":
      return `evidence/${section || "questions"}`
    case "settings":
      return `settings/${section || "general"}`
  }
}

export function sectionPath(id: string, slug: TabSlug, section: string, detailed = false): string {
  const moved = movedPath(slug, section)
  const hash = moved.indexOf("#")
  const path = hash === -1 ? moved : moved.slice(0, hash)
  return `${conversationPath(id, path, detailed)}${hash === -1 ? "" : moved.slice(hash)}`
}

export function requestPath(id: string, slug: TabSlug, detailed = false): string {
  return sectionPath(id, slug, "", detailed)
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
