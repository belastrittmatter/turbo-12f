import { CheckCircle, FlagCheckered, HandPalm, Hourglass, Pause, Rocket, SealCheck, type Icon } from "@phosphor-icons/react"
import type { ReactNode } from "react"

import type { ReleasePage } from "@/api/types"
import { Confirm } from "@/components/confirm"
import { Button } from "@/components/optics/button"
import { toneClasses } from "@/components/status"
import { cn } from "@/lib/utils"
import type { RunAction } from "@/lib/use-actions"
import type { Verdict, VerdictKind } from "./verdict"

const icons: Record<VerdictKind, Icon> = {
  released: FlagCheckered,
  ready: Rocket,
  signed: SealCheck,
  held: Pause,
  "your-signoff": HandPalm,
  waiting: Hourglass,
  idle: Hourglass,
}

/** Sign off, release and hold: whichever of them this person may do. The sign-off page and the overview both show it. */
export function ReleaseButtons({ d, id, pending, run, size = "lg" }: { d: Pick<ReleasePage, "canSignOff" | "canRelease" | "canHold">; id: string; pending: boolean; run: RunAction; size?: "lg" | "default" | "sm" }) {
  if (!d.canSignOff && !d.canRelease && !d.canHold) return null
  return (
    <div className="flex flex-wrap items-center gap-2 pt-1">
      {d.canSignOff && (
        <Button size={size} disabled={pending} onClick={() => void run(`/api/c/${id}/signoff`, {}, "Signed off.")}>
          <CheckCircle aria-hidden /> Sign off
        </Button>
      )}
      {d.canRelease && (
        <Confirm
          trigger={
            <Button variant="success" size={size} disabled={pending}>
              <Rocket aria-hidden /> Release to everyone
            </Button>
          }
          title="Release to everyone?"
          description="This puts the conversation on the live site for everyone. It cannot be undone from this page."
          confirmLabel="Release to everyone"
          destructive
          onConfirm={() => run(`/api/c/${id}/merge`, {}, "Released.")}
        />
      )}
      {d.canHold && (
        <Confirm
          trigger={
            <Button variant={d.canSignOff || d.canRelease ? "ghost" : "outline"} size={size} disabled={pending}>
              <Pause aria-hidden /> Hold back
            </Button>
          }
          title="Hold this conversation back?"
          description="It stays out of the release until it is looked at again."
          confirmLabel="Hold back"
          destructive
          field={{ label: "Hold it back because", hint: "The reason is saved with the conversation." }}
          onConfirm={(why) => run(`/api/c/${id}/hold`, { why }, "Held back.")}
        />
      )}
    </div>
  )
}

/**
 * The one answer this page gives: can this be released, and if not, what is missing.
 * Its left edge says who is next: the kerb when a person has to act, the danger kerb when a release check failed,
 * and a chequered ground once it is released.
 */
export function VerdictCard({ verdict, d, id, pending, run, children }: { verdict: Verdict; d: ReleasePage; id: string; pending: boolean; run: RunAction; children?: ReactNode }) {
  const Glyph = icons[verdict.kind]
  const tone = toneClasses[verdict.tone]
  const edge = verdict.failedCheck && verdict.needsYou ? "kerb-danger" : verdict.needsYou ? "kerb" : ""
  return (
    <section
      aria-labelledby="verdict-title"
      className={cn("bg-card relative overflow-hidden rounded-xl border p-5 shadow-xs sm:pl-7", verdict.finished && "chequered", verdict.failedCheck && "border-danger/40")}
    >
      {edge && <span aria-hidden className={cn("absolute inset-y-0 left-0 w-1", edge)} />}
      <div className="flex items-start gap-4">
        <span className={cn("grid size-10 shrink-0 place-items-center rounded-full", tone.chip)}>
          <Glyph className="size-5" weight="fill" aria-hidden />
        </span>
        <div className="min-w-0 flex-1 space-y-3">
          <div>
            <h2 id="verdict-title" className="text-2xl leading-tight font-semibold tracking-tight text-balance md:text-3xl">
              {verdict.headline}
            </h2>
            {verdict.support && <p className="text-muted-foreground mt-1.5 max-w-prose text-sm text-pretty">{verdict.support}</p>}
          </div>
          {verdict.reasons.length > 0 && (
            <ul className="space-y-1.5 text-sm" aria-label="Still missing">
              {verdict.reasons.map((r) => (
                <li key={r} className="flex items-start gap-2.5">
                  <span aria-hidden className={cn("mt-2 size-1.5 shrink-0 rounded-full", verdict.failedCheck ? "bg-danger" : "bg-warning")} />
                  <span className="min-w-0 text-pretty">{r}</span>
                </li>
              ))}
            </ul>
          )}
          <ReleaseButtons d={d} id={id} pending={pending} run={run} />
          {children}
        </div>
      </div>
    </section>
  )
}
