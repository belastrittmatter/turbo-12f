import type { Headline } from "@/components/evidence/summary"

const list = (items: string[]): string => (items.length <= 1 ? (items[0] ?? "") : `${items.slice(0, -1).join(", ")} and ${items[items.length - 1]}`)

export type LocalConnections = {
  github: boolean
  /** Names of the AI tools that are connected. */
  tools: string[]
  /** Names of connections that broke or failed a test. */
  broken: string[]
}

/** The state of the host's connections in one sentence, and what to do about it. */
export function localHeadline({ github, tools, broken }: LocalConnections): Headline {
  const trouble = broken.length > 0 ? `${list(broken)} ${broken.length === 1 ? "needs" : "need"} attention.` : undefined
  if (github && tools.length > 0) {
    return {
      headline: `${list(["GitHub", ...tools])} are connected`,
      sub: trouble ?? "You can run conversations. Connect another AI tool if you want a second option.",
      attention: trouble ? "failed" : "none",
    }
  }
  if (github) {
    return { headline: "Connect an AI tool to run conversations", sub: trouble ?? "GitHub is connected. Choose agy, omp or Claude Code below.", attention: trouble ? "failed" : "needs-you" }
  }
  if (tools.length > 0) {
    return { headline: "Connect GitHub so projects can use your repositories", sub: trouble ?? `${list(tools)} can already run conversations.`, attention: trouble ? "failed" : "needs-you" }
  }
  return {
    headline: "Nothing is connected yet",
    sub: trouble ?? "Connect GitHub for your repositories and one AI tool (agy, omp or Claude Code) to run conversations.",
    attention: trouble ? "failed" : "needs-you",
  }
}

export type CloudChecks = { ready: number; total: number; allReady: boolean }

export function cloudHeadline({ ready, total, allReady }: CloudChecks): Headline {
  const sub = `${ready.toLocaleString("en-US")} of ${total.toLocaleString("en-US")} checks pass. Settings are managed in your cloud environment, so this page only shows their status.`
  return allReady ? { headline: "The cloud factory is ready", sub, attention: "none" } : { headline: "Finish cloud setup to run conversations", sub, attention: "needs-you" }
}
