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
import { useState, type ReactNode } from "react"
import { Link } from "react-router"

import type { ObserverEntry, ObserverKind, ObserverResult, ObserverStatus } from "@/api/types"
import { RequestLink } from "@/components/command-approvals"
import { Badge } from "@/components/optics/badge"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/optics/collapsible"
import { toneClasses, type Tone } from "@/components/status"
import { formatAgoAt } from "@/lib/format"
import type { TabSlug } from "@/lib/request-tabs"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

export const observerStatusLook: Record<ObserverStatus, { label: string; tone: Tone }> = {
  off: { label: "Off", tone: "neutral" },
  watching: { label: "Watching", tone: "success" },
  deciding: { label: "Deciding", tone: "info" },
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

const resultLabels: Record<Exclude<ObserverResult, "done">, string> = { failed: "Failed", skipped: "Skipped" }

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

export function ObserverProjectBadge({ project }: { project?: string }) {
  if (!project) return null
  return (
    <Badge
      variant="outline"
      className="px-1.5 py-0 font-mono text-[0.625rem]"
      render={<Link to={`/p/${encodeURIComponent(project)}`} />}
    >
      {project}
    </Badge>
  )
}

/** Characters of a reason that fit on its one visible line; a longer one continues in the fold. */
const REASON_PREVIEW = 100

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div className="grid gap-1">
      <p className="text-muted-foreground font-medium">{title}</p>
      {children}
    </div>
  )
}

/** Everything past the one-line preview: the full reason, what it sent, the options it weighed and the evidence. */
function Considered({ entry }: { entry: ObserverEntry }) {
  const [open, setOpen] = useState(false)
  const options = entry.options ?? []
  const evidence = entry.evidence ?? []
  const longReason = entry.reason.length > REASON_PREVIEW
  const weighed = options.length > 0 || evidence.length > 0
  if (!weighed && !longReason && !entry.text) return null
  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <CollapsibleTrigger className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 inline-flex items-center gap-1 rounded text-xs outline-none focus-visible:ring-2">
        <CaretRight className={cn("size-3 transition-transform", open && "rotate-90")} aria-hidden />
        {weighed ? "Options and evidence" : "Details"}
      </CollapsibleTrigger>
      <CollapsibleContent>
        <div className="bg-muted/35 mt-2 grid gap-2 rounded-lg border p-2.5 text-xs">
          {longReason && (
            <Part title="Why">
              <p className="text-pretty break-words whitespace-pre-wrap">{entry.reason}</p>
            </Part>
          )}
          {entry.text && (
            <Part title="Sent">
              <p className="text-pretty break-words whitespace-pre-wrap">{entry.text}</p>
            </Part>
          )}
          {options.length > 0 && (
            <Part title="Options it weighed">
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
            </Part>
          )}
          {evidence.length > 0 && (
            <Part title="Evidence">
              <ul className="grid list-disc gap-1 pl-4">
                {evidence.map((e, i) => (
                  <li key={`${i}-${e}`} className="text-pretty break-words">
                    {e}
                  </li>
                ))}
              </ul>
            </Part>
          )}
        </div>
      </CollapsibleContent>
    </Collapsible>
  )
}

/** A decision that did not complete is history, not an alert: a muted dot and one word, the error on hover. */
function ResultMark({ entry }: { entry: ObserverEntry }) {
  if (entry.result === "done") return null
  return (
    <Tip label={entry.error || undefined}>
      <span tabIndex={entry.error ? 0 : undefined} className="text-muted-foreground focus-visible:ring-ring/50 inline-flex items-center gap-1.5 rounded text-xs outline-none focus-visible:ring-2">
        <span aria-hidden className="bg-muted-foreground/60 size-2 rounded-full" />
        {resultLabels[entry.result]}
      </span>
    </Tip>
  )
}

/**
 * One decision in two quiet lines: what it was and what it chose, with the conversation, project and time on the muted
 * side; then a one-line reason. The request shows only where the list is not already about one conversation, the
 * project only where the list mixes projects. The rest waits in the fold.
 */
export function ObserverEntryCard({ entry, showRequest = true, showProject = true }: { entry: ObserverEntry; showRequest?: boolean; showProject?: boolean }) {
  const kind = observerKinds[entry.kind]
  return (
    <li className="grid gap-1">
      <div className="flex min-w-0 flex-wrap items-center gap-x-1.5 gap-y-0.5 text-sm">
        <kind.icon className="text-muted-foreground size-4 shrink-0" aria-hidden />
        <span className="min-w-0 truncate">
          <span className="font-medium">{kind.label}</span>
          {entry.chosen && (
            <>
              <span className="text-muted-foreground"> · chose </span>
              <span className="font-medium">{entry.chosen}</span>
            </>
          )}
        </span>
        <span className="text-muted-foreground flex min-w-0 basis-full items-center gap-2 pl-[1.375rem] text-xs @xl/main:ml-auto @xl/main:max-w-[60%] @xl/main:basis-auto @xl/main:pl-0">
          <ResultMark entry={entry} />
          {showRequest && <RequestLink id={entry.request} tab={kind.tab} className="text-muted-foreground hover:text-foreground min-w-0 truncate font-normal" />}
          {showRequest && showProject && entry.project && <span className="shrink-0 font-mono">{entry.project}</span>}
          <time dateTime={entry.at} className="shrink-0 tabular-nums">
            {formatAgoAt(entry.at)}
          </time>
        </span>
      </div>
      <div className="grid gap-1 pl-[1.375rem]">
        {entry.reason && <p className="text-muted-foreground line-clamp-1 text-xs break-words">{entry.reason}</p>}
        <Considered entry={entry} />
      </div>
    </li>
  )
}

