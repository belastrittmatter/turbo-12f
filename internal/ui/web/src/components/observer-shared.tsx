import {
  CaretRight,
  ChatCircleText,
  Check,
  Hammer,
  HandPalm,
  ListChecks,
  Pause,
  Rocket,
  SealCheck,
  TerminalWindow,
  WarningOctagon,
  type Icon,
} from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import type { ObserverEntry, ObserverKind, ObserverResult, ObserverStatus } from "@/api/types"
import { RequestLink } from "@/components/command-approvals"
import { Badge } from "@/components/optics/badge"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/optics/collapsible"
import { toneClasses, type Tone } from "@/components/status"
import { formatAgoAt } from "@/lib/format"
import type { TabSlug } from "@/lib/request-tabs"
import { cn } from "@/lib/utils"

export const observerStatusLook: Record<ObserverStatus, { label: string; tone: Tone; idle: string }> = {
  off: { label: "Off", tone: "neutral", idle: "The factory waits for people to give each OK." },
  watching: { label: "Watching", tone: "success", idle: "Watching selected projects and conversations." },
  deciding: { label: "Deciding", tone: "info", idle: "Working out what to do." },
}

export const observerKinds: Record<ObserverKind, { label: string; icon: Icon; tab: TabSlug }> = {
  answer: { label: "Chat answer", icon: ChatCircleText, tab: "" },
  confirm: { label: "Plan confirmation", icon: ListChecks, tab: "" },
  build: { label: "Build", icon: Hammer, tab: "" },
  "approve-part": { label: "Part approval", icon: HandPalm, tab: "" },
  command: { label: "Command", icon: TerminalWindow, tab: "" },
  stuck: { label: "Stuck part", icon: WarningOctagon, tab: "progress" },
  signoff: { label: "Sign-off", icon: SealCheck, tab: "release" },
  hold: { label: "Hold", icon: Pause, tab: "release" },
  release: { label: "Release to everyone", icon: Rocket, tab: "release" },
}

export const observerResults: Record<ObserverResult, { label: string; tone: Tone }> = {
  done: { label: "Done", tone: "success" },
  failed: { label: "Failed", tone: "danger" },
  skipped: { label: "Skipped", tone: "neutral" },
}

export function ObserverStatusDot({ status, className }: { status: ObserverStatus; className?: string }) {
  return (
    <span aria-hidden className={cn("relative inline-flex size-2.5 shrink-0", className)}>
      {status === "deciding" && (
        <span className={cn("absolute inset-0 animate-ping rounded-full opacity-60 motion-reduce:hidden", toneClasses.info.dot)} />
      )}
      <span className={cn("relative inline-flex size-full rounded-full", toneClasses[observerStatusLook[status].tone].dot)} />
    </span>
  )
}

export function ObserverProductBadge({ product }: { product?: string }) {
  if (!product) return null
  return (
    <Badge
      variant="outline"
      className="px-1.5 py-0 font-mono text-[0.625rem]"
      render={<Link to={`/p/${encodeURIComponent(product)}`} />}
    >
      {product}
    </Badge>
  )
}

export function ObserverConsidered({ entry }: { entry: ObserverEntry }) {
  const [open, setOpen] = useState(false)
  const options = entry.options ?? []
  const evidence = entry.evidence ?? []
  if (options.length === 0 && evidence.length === 0) return null
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 inline-flex items-center gap-1 rounded text-xs outline-none focus-visible:ring-2">
        <CaretRight className={cn("size-3 transition-transform", open && "rotate-90")} aria-hidden />
        Options and evidence
      </CollapsibleTrigger>
      <CollapsibleContent>
        <div className="bg-muted/35 mt-2 grid gap-2 rounded-lg border p-2.5 text-xs">
          {options.length > 0 && (
            <div className="grid gap-1">
              <p className="text-muted-foreground font-medium">Options it weighed</p>
              <ul className="grid gap-1">
                {options.map((o, i) => (
                  <li key={`${i}-${o}`} className={cn("flex items-start gap-1.5", o !== entry.chosen && "text-muted-foreground")}>
                    {o === entry.chosen ? (
                      <Check className="mt-0.5 size-3 shrink-0" weight="bold" aria-label="Chosen" />
                    ) : (
                      <span aria-hidden className="size-3 shrink-0" />
                    )}
                    <span className="text-pretty break-words">{o}</span>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {evidence.length > 0 && (
            <div className="grid gap-1">
              <p className="text-muted-foreground font-medium">Evidence</p>
              <ul className="grid list-disc gap-1 pl-4">
                {evidence.map((e, i) => (
                  <li key={`${i}-${e}`} className="text-pretty break-words">
                    {e}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      </CollapsibleContent>
    </Collapsible>
  )
}

export function ObserverEntryCard({ entry }: { entry: ObserverEntry }) {
  const kind = observerKinds[entry.kind]
  const result = observerResults[entry.result]
  return (
    <li className="grid gap-2">
      <div className="flex min-w-0 items-center gap-1.5 text-xs">
        <span className="bg-muted text-muted-foreground grid size-5 shrink-0 place-items-center rounded">
          <kind.icon className="size-3.5" aria-hidden />
        </span>
        <span className="shrink-0 font-medium">{kind.label}</span>
        <span className="text-muted-foreground shrink-0">in</span>
        <RequestLink id={entry.request} tab={kind.tab} className="min-w-0 truncate font-normal" />
        <ObserverProductBadge product={entry.product} />
        <time dateTime={entry.at} className="text-muted-foreground ml-auto shrink-0 tabular-nums">
          {formatAgoAt(entry.at)}
        </time>
      </div>
      {entry.chosen && (
        <p className="text-sm text-pretty break-words">
          <span className="text-muted-foreground">Chose </span>
          <span className="font-medium">{entry.chosen}</span>
        </p>
      )}
      {entry.text && (
        <p className="bg-muted/50 line-clamp-4 rounded-md border px-2.5 py-2 text-xs whitespace-pre-wrap break-words">
          {entry.text}
        </p>
      )}
      {entry.reason && <p className="text-muted-foreground text-xs text-pretty break-words">{entry.reason}</p>}
      {entry.result !== "done" && (
        <p className={cn("w-fit rounded-full px-2 py-0.5 text-xs font-medium", toneClasses[result.tone].chip)}>
          {result.label}
          {entry.error && `: ${entry.error}`}
        </p>
      )}
      <ObserverConsidered entry={entry} />
    </li>
  )
}
