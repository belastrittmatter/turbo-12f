import type { ConnectionKind, ConnectionView } from "@/api/types"
import type { Headline } from "@/components/evidence/summary"

/** What a connection is for, in the words a person would use. `field` names the form field the server reads. */
export type ConnectionCopy = {
  usedFor: string
  idle: string
  connected: string
}

export const copy: Record<ConnectionKind, ConnectionCopy> = {
  github: {
    usedFor: "Creating your repositories, pushing branches, opening pull requests and issues",
    idle: "Sign in with GitHub so runs write to your own repositories.",
    connected: "Runs push branches and open pull requests as you.",
  },
  agy: {
    usedFor: "Runs on the agy agent (Gemini)",
    idle: "Add a Gemini API key, or sign in with Google, so agy runs use your own account.",
    connected: "agy runs use your own Gemini access.",
  },
  omp: {
    usedFor: "Runs on the omp agent (Anthropic and OpenAI models) and direct conversation turns",
    idle: "Add an Anthropic or OpenAI key, or omp's sign-in, so omp runs use your own models.",
    connected: "omp runs use your own keys.",
  },
}

const list = (items: string[]): string => (items.length <= 1 ? (items[0] ?? "") : `${items.slice(0, -1).join(", ")} and ${items[items.length - 1]}`)

/** The shape of a Google Cloud project ID (6 to 30 lowercase letters, digits and hyphens, starting with a letter) and of a location (global, us, europe-west4). The server checks the same. */
const projectId = /^[a-z][a-z0-9-]{4,28}[a-z0-9]$/
const location = /^[a-z]+(?:-[a-z]+[0-9]+)?$/

/** What is wrong with a Google Cloud project and location a person typed, in words; "" when they look right. */
export function gcpProblem(project: string, loc: string): string {
  if (!projectId.test(project.trim())) return "Enter the Google Cloud project ID: 6 to 30 lowercase letters, digits and hyphens, starting with a letter. It is not the project's name or number."
  if (loc.trim() !== "" && (loc.trim().length > 40 || !location.test(loc.trim()))) return "The location is global, a multi-region such as us or eu, or a region such as europe-west4."
  return ""
}

/** The sentence under agy: which entitlement its runs use, once it is connected. */
export function agySummary(c: ConnectionView): string {
  return c.licence ? `${copy.agy.connected} Licence: ${c.licence}.` : copy.agy.connected
}

/** The state of one person's connections in one sentence and what to do about it. */
export function personalHeadline(connections: ConnectionView[]): Headline {
  const github = connections.find((c) => c.kind === "github")
  const tools = connections.filter((c) => c.kind !== "github" && c.connected).map((c) => c.name)
  if (github?.reconnect) {
    return { headline: "Sign in with GitHub again", sub: "Your GitHub sign-in expired, so runs cannot write to your repositories.", attention: "failed" }
  }
  if (github?.connected && tools.length > 0) {
    return { headline: "Your connections are ready", sub: `Runs use your own GitHub and ${list(tools)}.`, attention: "none" }
  }
  if (github?.connected) {
    return { headline: "Connect an AI tool to run conversations", sub: "GitHub is connected. Add agy or omp so runs use your own account.", attention: "needs-you" }
  }
  if (tools.length > 0) {
    return { headline: "Connect GitHub so runs use your repositories", sub: `${list(tools)} can already run conversations for you.`, attention: "needs-you" }
  }
  return { headline: "Connect your accounts to run conversations", sub: "Runs use your own GitHub and one AI tool, so your work lands in your repositories and on your bills.", attention: "needs-you" }
}

export function when(iso?: string): string {
  if (!iso) return "—"
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? "—" : d.toLocaleString("en-US", { dateStyle: "medium", timeStyle: "short" })
}

/** "3 hours ago", "just now": when a run last used a connection. */
export function ago(iso: string | undefined, now = Date.now()): string {
  if (!iso) return ""
  const t = new Date(iso).getTime()
  if (Number.isNaN(t)) return ""
  const s = Math.max(0, Math.round((now - t) / 1000))
  if (s < 60) return "just now"
  const units: [number, string][] = [
    [86400, "day"],
    [3600, "hour"],
    [60, "minute"],
  ]
  for (const [size, unit] of units) {
    if (s >= size) {
      const n = Math.floor(s / size)
      return `${n.toLocaleString("en-US")} ${unit}${n === 1 ? "" : "s"} ago`
    }
  }
  return "just now"
}
