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
    usedFor: "Runs that use the agy agent (Gemini through your Google account)",
    idle: "Paste your agy sign-in so runs use your Google account.",
    connected: "Runs that use agy sign in as you.",
  },
  omp: {
    usedFor: "Runs that use the omp agent",
    idle: "Paste your omp sign-in so runs use your own models.",
    connected: "Runs that use omp sign in as you.",
  },
  claude: {
    usedFor: "Runs that use Claude, and direct conversation turns",
    idle: "Add your Anthropic API key so Claude runs are billed to you.",
    connected: "Claude runs use your key.",
  },
}

const list = (items: string[]): string => (items.length <= 1 ? (items[0] ?? "") : `${items.slice(0, -1).join(", ")} and ${items[items.length - 1]}`)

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
    return { headline: "Connect an AI tool to run conversations", sub: "GitHub is connected. Add agy, omp or Claude so runs use your own account.", attention: "needs-you" }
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
