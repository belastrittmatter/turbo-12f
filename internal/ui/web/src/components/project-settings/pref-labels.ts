import type { PrefField } from "@/api/types"
import { formatReasoning } from "@/lib/reasoning"

export type PrefGroup = "models" | "limits" | "merging" | "checks" | "facts"

export const prefGroups: { id: PrefGroup; title: string; blurb: string }[] = [
  { id: "models", title: "Which agent and model work", blurb: "What the factory's agents run on, and how hard they think." },
  { id: "limits", title: "Limits and capacity", blurb: "How much the factory may try and how much it runs at once." },
  { id: "merging", title: "Merging and approval", blurb: "When a person has to say yes before a change lands." },
  { id: "checks", title: "Checks and tools", blurb: "What the factory looks up and how long it waits." },
  { id: "facts", title: "The project's own configuration", blurb: "Set in the project's repository by DevOps. You can read it here." },
]

const roleNames: Record<string, string> = {
  default: "Every step",
  review: "Review steps",
  judge: "Spec judge",
  explorer: "QC explorer",
  observer: "Observer",
}
const roleParts: Record<string, string> = { harness: "agent", model: "model", thinking: "reasoning effort" }

const labels: Record<string, string> = {
  "budgets.retry_tokens_per_task": "Extra tries after a blocking finding",
  "budgets.fix_attempts_per_lane": "Fix attempts per part",
  "budgets.diff_cap_lines": "Largest change, in lines",
  "capacity.agent_slots": "Agents working at once",
  "capacity.check_slots": "Checks running at once",
  "capacity.overlap": "When two parts touch the same files",
  "capacity.quiet_window_s": "Quiet time before the test site updates",
  "merge_policy.mode": "Merge rules",
  "merge_policy.rules": "Which rules apply",
  "merge_policy.approvers": "Who can approve a match",
  "autonomy.level": "How much the factory does alone",
  "strategist.rules": "Routing rules",
  "tools.docs": "Library documentation lookup",
  "qc.explorer": "Explore the running app like a user",
  "qc.unit_timeout_s": "Unit test time limit, in seconds",
  "decisions.assignees": "Who gets questions on GitHub",
  "context.max_issue_inputs": "Most GitHub issues per conversation",
  name: "Name",
  type: "Project type",
  stack: "Technology",
  repository: "GitHub repository",
  cage_image: "Sandbox image",
  "branches.staging": "Test branch",
  "branches.main": "Live branch",
  "delivery.target": "Deploys to",
  serve_url: "Address while testing",
  "globs.test": "Test files",
  "globs.source": "Source files",
  "deslop.exclude_paths": "Generated files to skip",
  schema: "File layout version",
}

export function prefLabel(key: string): string {
  const known = labels[key]
  if (known) return known
  const role = /^roles\.([^.]+)\.(harness|model|thinking)$/.exec(key)
  if (role) return `${roleNames[role[1]!] ?? role[1]}: ${roleParts[role[2]!]}`
  const command = /^commands\.(.+)$/.exec(key)
  if (command) return `Command: ${command[1]!.replace(/_/g, " ")}`
  const flat = key.replace(/[._]/g, " ")
  return flat.charAt(0).toUpperCase() + flat.slice(1)
}

export function prefGroup(f: PrefField, editableFile: string): PrefGroup {
  if (f.file !== editableFile) return "facts"
  if (f.key.startsWith("roles.")) return "models"
  if (f.key.startsWith("budgets.") || f.key.startsWith("capacity.") || f.key === "context.max_issue_inputs") return "limits"
  if (f.key.startsWith("merge_policy.") || f.key.startsWith("autonomy.") || f.key.startsWith("strategist.") || f.key.startsWith("decisions.")) return "merging"
  return "checks"
}

export function unquote(v: string): string {
  return v.length >= 2 && v.startsWith('"') && v.endsWith('"') ? v.slice(1, -1) : v
}

/** The value as a person reads it: no quotes or brackets, reasoning in words. */
export function prefValueText(f: PrefField): string {
  const raw = f.value.trim()
  if (raw === "") return ""
  if (raw.startsWith("[")) {
    try {
      const list: unknown = JSON.parse(raw)
      if (Array.isArray(list)) return list.map(String).join(f.kind === "command" ? " " : ", ")
    } catch {
      return raw
    }
  }
  const v = unquote(raw)
  return f.key.endsWith(".thinking") ? formatReasoning(v) : v
}
