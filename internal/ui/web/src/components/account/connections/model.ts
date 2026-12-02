import type { ConnectionKind } from "@/api/types"

/** What each connection is used for: the tooltip on its name. */
export const usedFor: Record<ConnectionKind, string> = {
  github: "Creating repositories, pushing branches, opening pull requests and issues",
  agy: "Runs on the agy agent (Gemini)",
  omp: "Runs on the omp agent (Anthropic and OpenAI models) and direct conversation turns",
  cloudflare: "Putting your project online on your own Cloudflare account when you release it",
  vercel: "Putting your project online on your own Vercel account when you release it",
}

/** The two accounts a release can deploy to; they sit in their own Deploy section, not among the runs' credentials. */
export const deployKinds: readonly ConnectionKind[] = ["cloudflare", "vercel"]
export const isDeployKind = (kind: ConnectionKind): boolean => deployKinds.includes(kind)

/** What a Cloudflare account id looks like (32 letters and digits); the server checks the same. */
const accountId = /^[0-9a-fA-F]{32}$/

/** What is wrong with a Cloudflare token and account id a person typed, in words; "" when they look right. */
export function cloudflareProblem(token: string, account: string, connected: boolean): string {
  if (!connected && token.trim() === "") return "Paste your Cloudflare API token first."
  if (!connected && account.trim() === "") return "Paste your Cloudflare account id too."
  if (account.trim() !== "" && !accountId.test(account.trim())) return "A Cloudflare account id is 32 letters and digits. Copy it from your dashboard."
  return ""
}

/** The shape of a Google Cloud project ID (6 to 30 lowercase letters, digits and hyphens, starting with a letter) and of a location (global, us, europe-west4). The server checks the same. */
const projectId = /^[a-z][a-z0-9-]{4,28}[a-z0-9]$/
const location = /^[a-z]+(?:-[a-z]+[0-9]+)?$/

/** What is wrong with a Google Cloud project and location a person typed, in words; "" when they look right. */
export function gcpProblem(project: string, loc: string): string {
  if (!projectId.test(project.trim())) return "Enter the Google Cloud project ID: 6 to 30 lowercase letters, digits and hyphens. It is not the project's name or number."
  if (loc.trim() !== "" && (loc.trim().length > 40 || !location.test(loc.trim()))) return "The location is global, a multi-region such as us or eu, or a region such as europe-west4."
  return ""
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
