import { CheckCircle, CloudArrowUp, GithubLogo, Spinner, TerminalWindow, Triangle, XCircle, Sparkle, type Icon } from "@phosphor-icons/react"
import type { ReactNode } from "react"

import type { ConnectionKind, ConnectionTestResult, ConnectionView } from "@/api/types"
import { ago, usedFor, when } from "@/components/account/connections/model"
import { Row } from "@/components/evidence/frame"
import { Tip } from "@/components/optics/tooltip"
import { StatusDot, type Tone } from "@/components/status"
import { cn } from "@/lib/utils"

const glyph: Record<ConnectionKind, Icon> = { github: GithubLogo, agy: Sparkle, omp: TerminalWindow, cloudflare: CloudArrowUp, vercel: Triangle }

type State = "connected" | "expired" | "idle" | "unavailable"

function stateOf(c: ConnectionView, unavailable: boolean): State {
  if (c.reconnect) return "expired"
  if (c.connected) return "connected"
  return unavailable ? "unavailable" : "idle"
}

/** A missing setup is amber; an expired sign-in blocks runs, so it is the one red. */
const status: Record<State, { tone: Tone; word: string }> = {
  connected: { tone: "success", word: "Connected" },
  expired: { tone: "danger", word: "Expired" },
  idle: { tone: "neutral", word: "Not connected" },
  unavailable: { tone: "warn", word: "Not set up" },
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

/** One of the person's own connections: its name (what it is used for in a tooltip), its state and the actions that change or check it. */
export function ConnectionRow({
  connection,
  unavailable = false,
  detailed,
  action,
  outcome,
}: {
  connection: ConnectionView
  /** GitHub sign-in is not configured on this factory, so there is nothing to connect. */
  unavailable?: boolean
  detailed: boolean
  action: ReactNode
  outcome?: ReactNode
}) {
  const state = stateOf(connection, unavailable)
  const Glyph = glyph[connection.kind]
  const held = connection.connected && connection.kind !== "github" ? (connection.provides ?? []).map((p) => p.title) : []
  const facts: ReactNode[] = []
  if (connection.connected && connection.kind === "github" && connection.label) facts.push(<span key="as">@{connection.label}</span>)
  if (connection.connected && connection.licence) facts.push(<span key="licence">Licence: {connection.licence}</span>)
  if (held.length > 0) facts.push(<span key="held">{held.join(" · ")}</span>)
  if (connection.connected && connection.lastUsedAt) facts.push(<span key="used">Last used {ago(connection.lastUsedAt)}</span>)
  const dates: { label: string; value: string }[] = connection.connected
    ? [
        { label: "Added or changed", value: when(connection.updatedAt) },
        ...(connection.lastUsedAt ? [{ label: "Last used by a run", value: when(connection.lastUsedAt) }] : []),
        ...(connection.expiresAt ? [{ label: "Token renews", value: when(connection.expiresAt) }] : []),
      ]
    : []
  const { tone, word } = status[state]
  const label = (
    <span tabIndex={state === "unavailable" ? 0 : undefined} className={cn("inline-flex items-center gap-1.5 text-xs", state === "expired" ? "text-danger font-medium" : "text-muted-foreground")}>
      <StatusDot tone={tone} />
      {word}
    </span>
  )
  return (
    <Row edge={state === "expired" ? "failed" : undefined} icon={<Glyph className="size-5" aria-hidden />}>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-3">
        <div className="min-w-0 flex-1 basis-72">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
            <Tip label={usedFor[connection.kind]}>
              <h3 tabIndex={0} className="focus-visible:ring-ring/50 rounded text-sm font-medium outline-none focus-visible:ring-2">
                {connection.name}
              </h3>
            </Tip>
            {state === "unavailable" ? <Tip label="Ask the Operator to set up GitHub sign-in.">{label}</Tip> : label}
          </div>
          {facts.length > 0 && <p className="text-muted-foreground mt-0.5 flex flex-wrap gap-x-3 text-xs">{facts}</p>}
          {outcome}
          {detailed && dates.length > 0 && (
            <dl className="mt-3 grid gap-x-10 text-xs @4xl/main:grid-cols-2">
              {dates.map((r) => (
                <div key={r.label} className="flex min-w-0 items-baseline justify-between gap-4 border-b py-1.5">
                  <dt className="text-muted-foreground shrink-0">{r.label}</dt>
                  <dd className="min-w-0 text-right text-pretty">{r.value}</dd>
                </div>
              ))}
            </dl>
          )}
        </div>
        {action && <div className="flex shrink-0 flex-wrap items-center gap-2">{action}</div>}
      </div>
    </Row>
  )
}
