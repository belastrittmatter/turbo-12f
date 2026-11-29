import { ArrowClockwise, ArrowSquareOut, CaretDown, CaretRight, CheckCircle, CircleDashed, CircleNotch, WarningCircle, type Icon } from "@phosphor-icons/react"
import { useState } from "react"

import { CommandCopyBar } from "@/components/account/connections/flow"
import type { CardTone, ConnectionModel, DetailRow } from "@/components/account/connections/model"
import { rowEdge } from "@/components/account/connections/model"
import { Row } from "@/components/evidence/frame"
import { Button } from "@/components/optics/button"
import { CopyButton } from "@/components/ui-kit"
import { cn } from "@/lib/utils"

const look: Record<CardTone, { icon: Icon; text: string; weight: "fill" | "regular"; spin?: boolean }> = {
  connected: { icon: CheckCircle, text: "text-success", weight: "fill" },
  attention: { icon: WarningCircle, text: "text-danger", weight: "fill" },
  waiting: { icon: CircleNotch, text: "text-info", weight: "regular", spin: true },
  checking: { icon: CircleNotch, text: "text-info", weight: "regular", spin: true },
  idle: { icon: CircleDashed, text: "text-muted-foreground", weight: "regular" },
}

/** Colour, icon and word: a connection is never only a colour. */
export function ConnectionStatus({ tone, label }: { tone: CardTone; label: string }) {
  const { icon: Glyph, text, weight, spin } = look[tone]
  return (
    <span className={cn("inline-flex items-center gap-1 text-xs font-medium", text)}>
      <Glyph className={cn("size-3.5", spin && "motion-safe:animate-spin")} weight={weight} aria-hidden />
      {label}
    </span>
  )
}

function Details({ id, rows }: { id: string; rows: DetailRow[] }) {
  return (
    <dl id={id} className="mt-3 grid gap-x-10 text-xs sm:grid-cols-2">
      {rows.map((row) => (
        <div key={row.label} className="flex min-w-0 items-baseline justify-between gap-4 border-b py-1.5">
          <dt className="text-muted-foreground shrink-0">{row.label}</dt>
          <dd className={cn("min-w-0 truncate text-right", row.mono && "font-mono text-[0.6875rem]")} title={row.title ?? (typeof row.value === "string" ? row.value : undefined)}>
            {row.value}
          </dd>
        </div>
      ))}
    </dl>
  )
}

/** The code a person types on the sign-in page. It sits on the row: it is the thing they came here for. */
function SignIn({ model }: { model: ConnectionModel }) {
  const flow = model.signIn
  if (flow?.state !== "pending" || (!flow.userCode && !flow.command)) return null
  return (
    <div className="mt-3 grid max-w-md gap-2">
      {flow.userCode && (
        <div className="bg-muted/60 flex items-center justify-between gap-2 rounded-lg border px-3 py-2">
          <span className="font-mono text-base font-semibold tracking-widest">{flow.userCode}</span>
          <CopyButton text={flow.userCode} label={`Copy ${model.name} sign-in code`} />
        </div>
      )}
      <CommandCopyBar command={flow.command} className="bg-muted/40" />
    </div>
  )
}

export function ConnectionRow({ model, detailed, onOptions }: { model: ConnectionModel; detailed: boolean; onOptions: () => void }) {
  const [open, setOpen] = useState(false)
  const { primary } = model
  const shown = detailed || open
  const detailsId = `connection-details-${model.key}`
  return (
    <Row edge={rowEdge(model.tone)} icon={<span className="text-foreground [&_svg]:size-5">{model.icon}</span>}>
      <article aria-label={model.name}>
        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
          <div className="min-w-0 flex-1 basis-60">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-0.5">
              <h3 className="text-sm font-semibold">{model.name}</h3>
              <ConnectionStatus tone={model.tone} label={model.statusLabel} />
            </div>
            <p className="text-muted-foreground mt-0.5 text-sm text-pretty">{model.summary}</p>
          </div>
          <div className="flex items-center gap-2">
            {primary.href ? (
              <Button render={<a href={primary.href} target="_blank" rel="noopener noreferrer" />}>
                {primary.label}
                <ArrowSquareOut aria-hidden />
              </Button>
            ) : (
              <Button type="button" variant={primary.isTest || !(model.required || model.tone === "attention" || model.tone === "waiting") ? "outline" : "default"} disabled={primary.disabled} aria-label={primary.ariaLabel} onClick={primary.onClick}>
                {primary.isTest && <ArrowClockwise className={cn(primary.testing && "motion-safe:animate-spin")} aria-hidden />}
                {primary.label}
              </Button>
            )}
            {model.optionsLabel !== null && (
              <Button type="button" variant="ghost" aria-label={`${model.optionsLabel ?? "Options"} for ${model.name}`} onClick={onOptions} className="text-muted-foreground">
                {model.optionsLabel ?? "Options"}
              </Button>
            )}
          </div>
        </div>
        <SignIn model={model} />
        {model.details.length > 0 && !detailed && (
          <button
            type="button"
            aria-expanded={open}
            aria-controls={detailsId}
            onClick={() => setOpen((v) => !v)}
            className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 mt-2 inline-flex items-center gap-0.5 rounded text-xs font-medium outline-none focus-visible:ring-2"
          >
            {open ? <CaretDown className="size-3" aria-hidden /> : <CaretRight className="size-3" aria-hidden />}
            {open ? "Hide details" : "Show details"}
          </button>
        )}
        {shown && model.details.length > 0 && <Details id={detailsId} rows={model.details} />}
      </article>
    </Row>
  )
}
