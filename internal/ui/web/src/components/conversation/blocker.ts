import type { OpenFinding } from "@/api/types"
import { stepLabel } from "@/lib/steps"

/** One row of a blocker's technical details: the same finding on several viewports is one row with a chip per viewport. */
export type FindingGroup = {
  key: string
  lane: string
  laneTitle: string
  step: string
  rule: string
  screen: string
  after: string
  viewports: string[]
  message: string
  path: string
  line: number
}

const shot = /shots? of (\S+) at (\d{2,5}x\d{2,5})(?: after "([^"]*)")?/
const viewportToken = /\b\d{2,5}x\d{2,5}\b/
const afterStep = /after "([^"]*)"/

const unstableShot = /not byte-identical|not deterministic/i

export const isUnstableShot = (g: Pick<FindingGroup, "rule" | "message">) => (g.rule === "qc-ui-capture" || g.rule === "") && unstableShot.test(g.message)

function readFinding(f: OpenFinding) {
  const m = shot.exec(f.message)
  const viewport = m?.[2] ?? viewportToken.exec(f.message)?.[0] ?? ""
  return {
    screen: f.screen || m?.[1] || "",
    viewport,
    after: m?.[3] ?? afterStep.exec(f.message)?.[1] ?? "",
  }
}

export function groupFindings(findings: OpenFinding[]): FindingGroup[] {
  const groups = new Map<string, FindingGroup>()
  for (const f of findings) {
    const { screen, viewport, after } = readFinding(f)
    const step = f.step || f.role
    const rule = f.rule ?? ""
    const shape = viewport ? f.message.replace(viewport, "{viewport}") : f.message
    const key = [f.lane, step, rule, screen, after, shape].join("\u0000")
    const seen = groups.get(key)
    if (seen) {
      if (viewport && !seen.viewports.includes(viewport)) seen.viewports.push(viewport)
      continue
    }
    groups.set(key, { key, lane: f.lane, laneTitle: f.laneTitle, step, rule, screen, after, viewports: viewport ? [viewport] : [], message: f.message, path: f.path ?? "", line: f.line ?? 0 })
  }
  return [...groups.values()].map((g) => {
    if (g.viewports.length < 2) return g
    const viewports = [...g.viewports].sort((a, b) => parseInt(a) - parseInt(b))
    return { ...g, viewports, message: g.message.replace(g.viewports[0]!, viewports.join(", ")) }
  })
}

const prefix = /^\s*(?:[-*]\s*)?(?:\[(blocking|should-fix|note)\]\s*)?/

/** The findings a stuck part's reason lists, for a page that has no structured findings (one per line, "- [blocking] …"). */
export function findingsFromReason(reason: string, lane: string, laneTitle: string): OpenFinding[] {
  return reason
    .split("\n")
    .map((line) => line.replace(prefix, "").trim())
    .filter(Boolean)
    .map((message) => ({ lane, laneTitle, role: "", step: "", severity: "blocking", message }))
}

const list = (names: string[]) => (names.length <= 2 ? names.join(" and ") : `${names.slice(0, 2).join(", ")} and ${names.length - 2} more`)

export type PlainBlocker = { what: string; todo: string }

/** What happened in one sentence and what to do, for a person who is not a developer. */
export function plainBlocker(title: string, groups: FindingGroup[], reason: string): PlainBlocker {
  const generic = "Try again, or tell the factory how to fix it."
  if (groups.length > 0 && groups.every(isUnstableShot)) {
    const screens = [...new Set(groups.map((g) => g.screen).filter(Boolean))]
    return {
      what: screens.length > 0 ? `The pictures of ${list(screens)} kept changing between shots, so the checks cannot tell if it looks right.` : `The pictures of “${title}” kept changing between shots, so the checks cannot tell if it looks right.`,
      todo: "Tell the factory how to make the page hold still (for example, pause the animation while it is photographed), then try again.",
    }
  }
  if (groups.some((g) => g.rule !== "" || g.step !== "")) return { what: `The factory could not get “${title}” past its checks.`, todo: generic }
  if (groups.length > 0 || reason.trim() !== "") return { what: `“${title}” stopped and needs you.`, todo: generic }
  return { what: `“${title}” stopped.`, todo: generic }
}

/** The short headline of one finding row in the Blockers tile. */
export function findingHeadline(g: FindingGroup): string {
  if (isUnstableShot(g)) return g.screen ? `Pictures of ${g.screen} keep changing` : "Pictures keep changing between shots"
  return g.message
}

export const stepName = (g: Pick<FindingGroup, "step">) => (g.step ? stepLabel(g.step) : "")

/** The details as one block of text to paste into a ticket or a chat. */
export function technicalText(title: string, lane: string, groups: FindingGroup[], reason: string): string {
  const out = [`Part: ${title} (${lane})`]
  if (reason.trim() !== "") out.push(`Reason: ${reason.trim()}`)
  groups.forEach((g, i) => {
    const facts = [
      g.screen && `screen=${g.screen}`,
      g.viewports.length > 0 && `viewports=${g.viewports.join(",")}`,
      g.after && `step="${g.after}"`,
      g.step && `check=${g.step}`,
      g.rule && `rule=${g.rule}`,
      g.path && `at=${g.path}${g.line ? `:${g.line}` : ""}`,
    ].filter(Boolean)
    out.push(`${i + 1}. ${facts.join(" ")}`, `   ${g.message}`)
  })
  return out.join("\n")
}
