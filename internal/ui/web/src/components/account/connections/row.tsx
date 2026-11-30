import { CheckCircle, CircleDashed, GithubLogo, PlugsConnected, Sparkle, TerminalWindow, WarningCircle, type Icon } from "@phosphor-icons/react"
import type { ReactNode } from "react"

import type { ConnectionKind, ConnectionView } from "@/api/types"
import { copy, when } from "@/components/account/connections/model"
import { Row } from "@/components/evidence/frame"
import { cn } from "@/lib/utils"

const glyph: Record<ConnectionKind, Icon> = { github: GithubLogo, agy: Sparkle, omp: TerminalWindow, claude: PlugsConnected }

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

/** One of the person's own connections: what it is for, whether it works, and the one action that changes it. */
export function ConnectionRow({ connection, summary, detailed, action, notes }: { connection: ConnectionView; summary: string; detailed: boolean; action: ReactNode; notes?: ReactNode }) {
  const tone = toneOf(connection)
  const Glyph = glyph[connection.kind]
  const rows: { label: string; value: string }[] = [
    { label: "Used for", value: copy[connection.kind].usedFor },
    ...(connection.connected && connection.label ? [{ label: "Connected as", value: `@${connection.label}` }] : []),
    ...(connection.connected ? [{ label: "Last updated", value: when(connection.updatedAt) }] : []),
    ...(connection.expiresAt ? [{ label: "Token renews", value: `${when(connection.expiresAt)}, automatically` }] : []),
    { label: "Stored", value: "Sealed on the server, never shown again" },
  ]
  return (
    <Row edge={tone === "attention" ? "failed" : undefined} icon={<Glyph className="size-5" aria-hidden />} trailing={action}>
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-0.5">
        <h3 className="text-sm font-medium">{connection.name}</h3>
        <Status tone={tone} />
      </div>
      <p className="text-muted-foreground mt-0.5 text-sm text-pretty">{summary}</p>
      {notes}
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
