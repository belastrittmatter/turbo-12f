import type { PrefField } from "@/api/types"
import { formatReasoning } from "@/lib/reasoning"

export type PrefGroup = "models" | "limits" | "merging" | "checks" | "facts"

export const prefGroups: { id: PrefGroup; title: string }[] = [
  { id: "models", title: "Team and models" },
  { id: "limits", title: "Limits" },
  { id: "merging", title: "Approval" },
  { id: "checks", title: "Checks and tools" },
  { id: "facts", title: "Project configuration" },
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
  const role = roleKey(key)
  if (role) return `${roleNames[role.role] ?? role.role}: ${roleParts[role.part]}`
  const command = /^commands\.(.+)$/.exec(key)
  if (command) return `Command: ${command[1]!.replace(/_/g, " ")}`
  const flat = key.replace(/[._]/g, " ")
  return flat.charAt(0).toUpperCase() + flat.slice(1)
}

export function prefGroup(f: PrefField, editableFile: string): PrefGroup {
  if (f.file !== editableFile) return "facts"
  if (f.key.startsWith("roles.") || f.key === "flow") return "models"
  if (f.key.startsWith("budgets.") || f.key.startsWith("capacity.") || f.key === "context.max_issue_inputs") return "limits"
  if (f.key.startsWith("merge_policy.") || f.key.startsWith("autonomy.") || f.key.startsWith("strategist.") || f.key.startsWith("decisions.")) return "merging"
  return "checks"
}

/** The role group and part of a `roles.<group>.<part>` key, or null for any other key. */
export function roleKey(key: string): { role: string; part: "harness" | "model" | "thinking" } | null {
  const m = /^roles\.([^.]+)\.(harness|model|thinking)$/.exec(key)
  return m ? { role: m[1]!, part: m[2] as "harness" | "model" | "thinking" } : null
}

export function sentence(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1)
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
