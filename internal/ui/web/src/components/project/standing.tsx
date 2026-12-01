import type { Icon } from "@phosphor-icons/react"
import type { ReactNode } from "react"

import type { ProjectPage } from "@/api/types"
import { Tip } from "@/components/optics/tooltip"
import { toneClasses, type Tone } from "@/components/status"
import { formatNumber } from "@/lib/format"
import { cn } from "@/lib/utils"

/** Status the way the project pages say it: a dot and one word. Only a state that is still moving pulses; `tip` holds the reason. */
export function DotWord({ tone, children, tip, pulse = false, className }: { tone: Tone; children: ReactNode; tip?: ReactNode; pulse?: boolean; className?: string }) {
  const word = (
    <span tabIndex={tip ? 0 : undefined} className={cn("inline-flex items-center gap-1.5 text-sm whitespace-nowrap", tone === "neutral" && "text-muted-foreground", className)}>
      <span aria-hidden className={cn("size-2 shrink-0 rounded-full", toneClasses[tone].dot, pulse && "animate-pulse motion-reduce:animate-none")} />
      {children}
    </span>
  )
  return tip ? <Tip label={tip}>{word}</Tip> : word
}

/** An empty state: one icon and one line, positive when it can be. `tip` holds the reason when there is one. */
export function EmptyLine({ icon: Glyph, tone = "neutral", tip, children }: { icon: Icon; tone?: Tone; tip?: ReactNode; children: ReactNode }) {
  const line = (
    <p tabIndex={tip ? 0 : undefined} className="text-muted-foreground flex items-center gap-2 text-sm">
      <Glyph className={cn("size-4 shrink-0", tone !== "neutral" && toneClasses[tone].text)} aria-hidden />
      {children}
    </p>
  )
  return tip ? <Tip label={tip}>{line}</Tip> : line
}

type Release = ProjectPage["release"]

/** Where the project's release stands as a word. Waiting slows work (amber); only a finished gate is green. The server's reasons wait in `why`. */
export function releaseStanding(rel: Release): { tone: Tone; word: string; why?: string } {
  const why = rel.reasons.length > 0 ? rel.reasons.join(" ") : undefined
  if (rel.state === "green") return { tone: "success", word: rel.canRelease ? "Ready to release" : "Ready", why }
  if (rel.state === "unavailable") return { tone: "warn", word: "Unavailable", why }
  if (rel.state === "red") {
    if (rel.checks.some((c) => c.verdict.toLowerCase() !== "pass")) return { tone: "warn", word: "Checks failing", why }
    const standing = rel.requests[0]?.standing
    return { tone: "warn", word: standing ? standing.charAt(0).toUpperCase() + standing.slice(1) : "Blocked", why }
  }
  return { tone: "neutral", word: "Nothing waiting" }
}

/** How a set of checks ended: "All 3 pass" and `3/3`, or the number failing. A failing check blocks the release now. */
export function checksStanding(checks: { name: string; verdict: string }[]): { tone: Tone; word: string; ratio: string; failing: string[] } {
  const failing = checks.filter((c) => c.verdict.toLowerCase() !== "pass").map((c) => c.name)
  if (checks.length === 0) return { tone: "neutral", word: "None run", ratio: "–", failing }
  const ratio = `${formatNumber(checks.length - failing.length)}/${formatNumber(checks.length)}`
  if (failing.length === 0) return { tone: "success", word: checks.length === 1 ? "Passes" : `All ${formatNumber(checks.length)} pass`, ratio, failing }
  return { tone: "danger", word: `${formatNumber(failing.length)} failing`, ratio, failing }
}
