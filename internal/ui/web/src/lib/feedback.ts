import type { FeedbackItem, FeedbackStatus } from "@/api/types"
import type { Tone } from "@/components/status"

/** The same limits the server keeps (internal/feedbackdb): a longer text is refused, so the form stops it first. */
export const FEEDBACK_LIMITS = { wentWrong: 4000, goal: 2000, suggestion: 2000 } as const

export const feedbackStatuses: { value: FeedbackStatus; label: string; tone: Tone }[] = [
  { value: "new", label: "New", tone: "info" },
  { value: "seen", label: "Seen", tone: "neutral" },
  { value: "done", label: "Done", tone: "success" },
]

export const feedbackStatusInfo = (status: FeedbackStatus) => feedbackStatuses.find((s) => s.value === status) ?? feedbackStatuses[0]!

/** What the form attaches and shows before sending. `clientTime` is what the server stores, `shownTime` what the person reads. */
export type FeedbackContext = {
  page: string
  conversation: string
  project: string
  team: string
  version: string
  browser: string
  clientTime: string
  shownTime: string
}

const browsers: [RegExp, string][] = [
  [/Edg\/(\d+)/, "Edge"],
  [/OPR\/(\d+)/, "Opera"],
  [/Firefox\/(\d+)/, "Firefox"],
  [/(?:Chrome|CriOS)\/(\d+)/, "Chrome"],
  [/Version\/(\d+)[\d.]* .*Safari/, "Safari"],
]

const systems: [RegExp, string][] = [
  [/Windows/, "Windows"],
  [/Android/, "Android"],
  [/iPhone|iPad|iPod/, "iOS"],
  [/Mac OS X|Macintosh/, "macOS"],
  [/CrOS/, "ChromeOS"],
  [/Linux|X11/, "Linux"],
]

/** "Chrome 150 · Linux · 1440×900": enough to reproduce a layout problem, without the user-agent string's noise. */
export function browserLabel(ua: string, width: number, height: number): string {
  const name = browsers.map(([re, label]) => ({ m: re.exec(ua), label })).find((b) => b.m)
  const system = systems.find(([re]) => re.test(ua))?.[1]
  const parts = [name?.m ? `${name.label} ${name.m[1]}` : ua.slice(0, 60) || "Unknown browser", system, width > 0 && height > 0 ? `${width}×${height}` : ""]
  return parts.filter(Boolean).join(" · ")
}

export function feedbackContext(input: {
  pathname: string
  conversation: string
  project: string
  team: string
  version: string
  now: Date
  ua: string
  width: number
  height: number
}): FeedbackContext {
  return {
    page: input.pathname,
    conversation: input.conversation,
    project: input.project,
    team: input.team,
    version: input.version,
    browser: browserLabel(input.ua, input.width, input.height),
    clientTime: input.now.toISOString(),
    shownTime: input.now.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" }),
  }
}

/** The report as multipart fields, in the names POST /api/feedback reads. */
export function feedbackFields(
  text: { wentWrong: string; goal: string; suggestion: string },
  context: FeedbackContext,
  key: string,
  detail: string,
): Record<string, string> {
  return {
    key,
    wentWrong: text.wentWrong.trim(),
    goal: text.goal.trim(),
    suggestion: text.suggestion.trim(),
    detail,
    page: context.page,
    conversation: context.conversation,
    project: context.project,
    team: context.team,
    browser: context.browser,
    clientTime: context.clientTime,
  }
}

const oneLine = (s: string, max: number) => {
  const line = s.replace(/\s+/g, " ").trim()
  return line.length > max ? `${line.slice(0, max - 1).trimEnd()}…` : line
}

export const feedbackTitle = (item: Pick<FeedbackItem, "wentWrong">) => oneLine(item.wentWrong, 80)

/** The report as a GitHub issue: the title is the first heading, the rest is the body. Picture links need a signed-in Operator. */
export function feedbackIssueMarkdown(item: FeedbackItem, origin: string): string {
  const who = item.name && item.name !== item.email ? `${item.name} (${item.email})` : item.email
  const context: [string, string][] = [
    ["Reported by", who],
    ["Page", item.page ? `${origin}${item.page}` : ""],
    ["Conversation", item.conversation ? `\`${item.conversation}\`` : ""],
    ["Project", item.project ? `\`${item.project}\`` : ""],
    ["Team", item.team],
    ["Version", item.version ? `\`${item.version}\`` : ""],
    ["Browser", item.browser],
    ["Screen said", item.detail],
    ["Sent", item.at ? item.at.replace("T", " ").replace(/:\d\dZ$/, " UTC") : ""],
  ]
  const lines = [`# ${feedbackTitle(item)}`, "", "## What went wrong", item.wentWrong.trim(), "", "## What they were trying to do", item.goal.trim()]
  if (item.suggestion.trim()) lines.push("", "## How they would fix it", item.suggestion.trim())
  lines.push("", "## Context", ...context.filter(([, v]) => v).map(([k, v]) => `- ${k}: ${v.replace(/\s*\n\s*/g, " ")}`))
  if (item.pictures.length > 0) lines.push("", "## Pictures", ...item.pictures.map((p) => `- [${p.name}](${origin}${p.url})`))
  return `${lines.join("\n")}\n`
}
