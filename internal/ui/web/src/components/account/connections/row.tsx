import { CheckCircle, CircleDashed, GithubLogo, Spinner, TerminalWindow, WarningCircle, XCircle, Sparkle, type Icon } from "@phosphor-icons/react"
import type { ReactNode } from "react"

import type { ConnectionKind, ConnectionTestResult, ConnectionView } from "@/api/types"
import { ago, copy, when } from "@/components/account/connections/model"
import { Row } from "@/components/evidence/frame"
import { cn } from "@/lib/utils"

const glyph: Record<ConnectionKind, Icon> = { github: GithubLogo, agy: Sparkle, omp: TerminalWindow }

type Tone = "connected" | "attention" | "idle"

function toneOf(c: ConnectionView): Tone {
  if (c.reconnect) return "attention"
  return c.connected ? "connected" : "idle"
}

const status: Record<Tone, { icon: Icon; text: string; word: string; weight: "fill" | "regular" }> = {
  connected: { icon: CheckCircle, text: "text-success", word: "Connected", weight: "fill" },
  attention: { icon: WarningCircle, text: "text-danger", word: "Sign in again", weight: "fill" },
  idle: { icon: CircleDashed, text: "text-muted-foreground", word: "Not connected", weight: "regular" },
}

/** Colour, icon and word: a connection is never only a colour. */
function Status({ tone }: { tone: Tone }) {
  const { icon: Glyph, text, word, weight } = status[tone]
  return (
    <span className={cn("inline-flex items-center gap-1 text-xs font-medium", text)}>
      <Glyph className="size-3.5" weight={weight} aria-hidden />
      {word}
    </span>
  )
}

/** The outcome of "Test connection", one line per thing the connection holds. */
export function TestOutcome({ results, testing }: { results?: ConnectionTestResult[]; testing: boolean }) {
  if (testing) {
    return (
      <p role="status" className="text-muted-foreground mt-2 flex items-center gap-1.5 text-xs">
        <Spinner className="size-3.5 motion-safe:animate-spin" aria-hidden /> Asking the provider…
      </p>
    )
  }
  if (!results) return null
  return (
    <ul aria-label="Test results" className="mt-2 grid gap-1 text-xs">
      {results.map((r) => (
        <li key={r.field} className={cn("flex items-start gap-1.5", r.ok ? "text-success" : "text-danger")}>
          {r.ok ? <CheckCircle className="mt-0.5 size-3.5 shrink-0" weight="fill" aria-hidden /> : <XCircle className="mt-0.5 size-3.5 shrink-0" weight="fill" aria-hidden />}
          <span className="text-foreground text-pretty">
            <span className="font-medium">{r.title}:</span> {r.message}
          </span>
        </li>
      ))}
    </ul>
  )
}

/** One of the person's own connections: what it holds, when a run last used it, and the actions that change or check it. */
export function ConnectionRow({
  connection,
  summary,
  detailed,
  action,
  outcome,
}: {
  connection: ConnectionView
  summary: string
  detailed: boolean
  action: ReactNode
  outcome?: ReactNode
}) {
  const tone = toneOf(connection)
  const Glyph = glyph[connection.kind]
  const held = (connection.provides ?? []).map((p) => p.title)
  const used = connection.connected ? (connection.lastUsedAt ? `Last used ${ago(connection.lastUsedAt)}` : "Not used by a run yet") : ""
  const rows: { label: string; value: string }[] = [
    { label: "Used for", value: copy[connection.kind].usedFor },
    ...(connection.connected && connection.label ? [{ label: "Connected as", value: `@${connection.label}` }] : []),
    ...(connection.connected && connection.licence ? [{ label: "Licence", value: connection.licence }] : []),
    ...(held.length > 0 && connection.kind !== "github" ? [{ label: "Holds", value: held.join(", ") }] : []),
    ...(connection.connected ? [{ label: "Added or changed", value: when(connection.updatedAt) }] : []),
    ...(connection.lastUsedAt ? [{ label: "Last used by a run", value: when(connection.lastUsedAt) }] : []),
    ...(connection.expiresAt ? [{ label: "Token renews", value: `${when(connection.expiresAt)}, automatically` }] : []),
    { label: "Stored", value: "Sealed on the server, never shown again" },
  ]
  return (
    <Row edge={tone === "attention" ? "failed" : undefined} icon={<Glyph className="size-5" aria-hidden />} trailing={action}>
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5">
        <h3 className="text-sm font-medium">{connection.name}</h3>
        <Status tone={tone} />
        {used && <span className="text-muted-foreground text-xs">{used}</span>}
      </div>
      <p className="text-muted-foreground mt-0.5 text-sm text-pretty">{summary}</p>
      {held.length > 0 && connection.kind !== "github" && <p className="mt-1 text-xs">{held.join(" · ")}</p>}
      {outcome}
      {detailed && (
        <dl className="mt-3 grid gap-x-10 text-xs sm:grid-cols-2">
          {rows.map((r) => (
            <div key={r.label} className="flex min-w-0 items-baseline justify-between gap-4 border-b py-1.5">
              <dt className="text-muted-foreground shrink-0">{r.label}</dt>
              <dd className="min-w-0 text-right text-pretty">{r.value}</dd>
            </div>
          ))}
        </dl>
      )}
    </Row>
  )
}
