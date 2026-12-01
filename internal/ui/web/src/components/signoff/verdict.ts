import type { GateInfo, ReleasePage } from "@/api/types"
import type { Tone } from "@/components/status"

export type VerdictKind = "released" | "ready" | "signed" | "held" | "your-signoff" | "waiting" | "idle"

export type Verdict = {
  kind: VerdictKind
  headline: string
  support: string
  /** What still stands in the way, in plain words. Empty when nothing does. */
  reasons: string[]
  tone: Tone
  /** A person has to act now: the verdict wears the kerb. */
  needsYou: boolean
  /** A release check failed and a person has to deal with it. */
  failedCheck: boolean
  /** The work reached the live site: the verdict wears the chequered ground. */
  finished: boolean
}

const capital = (s: string) => (s === "" ? s : s.charAt(0).toUpperCase() + s.slice(1))

/** The gate's own words, with ids and hashes the person cannot use turned into plain language. */
export function plainReason(text: string, id: string): string {
  const own = text.split(`request ${id}`).join("this conversation").split(id).join("this conversation")
  if (/^the release checks have not run on staging tree \S+$/.test(own)) return "The final release checks have not run yet."
  if (/^this conversation is held back: only a later sign-off clears it$/.test(own)) return "This conversation is held back until it is signed off again."
  return capital(own.replace(/\s*on staging tree [0-9a-f]{7,}/g, ""))
}

/** What the live site said when the release went out: "promoted" is the only clean answer. */
function releasedAs(delivered: string): Pick<Verdict, "headline" | "tone" | "finished"> {
  const outcome = /\(production: ([^)]+)\)/.exec(delivered)?.[1]
  if (outcome === undefined || outcome === "promoted") return { headline: "Released.", tone: "success", finished: true }
  if (outcome === "refused") return { headline: "Released, but production refused it.", tone: "warn", finished: false }
  return { headline: `Released (production: ${outcome}).`, tone: "warn", finished: false }
}

const aboutOwnStanding = (reason: string, id: string) => reason === `${id} is not signed off` || reason.startsWith(`${id} is held back`)

/** The release gate's reasons in plain words, without the ones that only say this conversation lacks the person's
 * sign-off: the sign-off word or button already says so. The sign-off page and the overview both show them. */
export function plainReasons(reasons: string[], id: string): string[] {
  return reasons.filter((r) => !aboutOwnStanding(r, id)).map((r) => plainReason(r, id))
}

export function verdictOf(d: ReleasePage, g: GateInfo): Verdict {
  const reasons = plainReasons(g.reasons, d.id)
  const failedCheck = g.checks.some((c) => c.verdict.toLowerCase() !== "pass")
  const signedOff = d.standing.startsWith("signed off")
  const base = { reasons, failedCheck, needsYou: false, finished: false }

  if (d.delivered) return { ...base, ...releasedAs(d.delivered), kind: "released", support: d.delivered, reasons: [], failedCheck: false }
  if (d.canRelease) return { ...base, kind: "ready", headline: "Ready to release.", support: "Everything passes and you have signed off.", tone: "success", needsYou: true }
  if (d.standing === "held back")
    return {
      ...base,
      kind: "held",
      headline: "Held back.",
      support: d.canSignOff ? "It stays out of the release until you sign it off again." : "It stays out of the release until someone signs it off again.",
      reasons: [],
      tone: "warn",
      needsYou: d.canSignOff,
    }
  if (d.canSignOff) return { ...base, kind: "your-signoff", headline: "Waiting for your sign-off.", support: "Try it on the test site first. Signing off says you did.", tone: "warn", needsYou: true }
  if (d.inRelease && !signedOff) return { ...base, kind: "waiting", headline: "Waiting for sign-off.", support: "Someone who can accept this work has to try it and sign off.", tone: "neutral" }
  if (signedOff && g.green) return { ...base, kind: "signed", headline: "Signed off and ready.", support: "The person who signed off last can release it.", reasons: [], tone: "success" }
  if (signedOff) return { ...base, kind: "signed", headline: "Signed off, not ready to release yet.", support: "", tone: "warn" }
  return { ...base, kind: "idle", headline: g.green ? "Nothing waits for release." : "Not ready to release yet.", support: d.now, tone: "neutral" }
}
