import { ArrowRight } from "@phosphor-icons/react"
import { useState, type ReactNode } from "react"
import { Link } from "react-router"

import type { ApiError } from "@/api/client"
import { setObserver } from "@/api/observer"
import type { Approval, ObserverPage } from "@/api/types"
import { CommandApprovals, RequestLink } from "@/components/command-approvals"
import { ObserverEntryCard, ObserverProjectBadge, ObserverStatusDot, observerKinds, observerStatusLook } from "@/components/observer-shared"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"

const DECISIONS_SHOWN = 3

/** Start or stop watching the conversation or project the person is looking at. Everything wider is on the Observer page. */
function WatchHere({ observer, project, conversation }: { observer: ObserverPage; project: string; conversation: string }) {
  const [saving, setSaving] = useState(false)
  const watchedProjects = observer.projects ?? []
  const watchedConvs = observer.conversations ?? []
  const conv = conversation ? (observer.availableConversations ?? []).find((c) => c.id === conversation) : undefined
  const isProject = !conv && project !== "" && (observer.availableProjects ?? []).includes(project)
  if (!conv && !isProject) return null

  const watching = observer.on && (conv ? watchedConvs.includes(conversation) : watchedProjects.includes(project))
  const label = conv ? "this conversation" : "this project"

  const toggle = async () => {
    const list = conv ? watchedConvs : watchedProjects
    const id = conv ? conversation : project
    const next = watching ? list.filter((x) => x !== id) : [...new Set([...list, id])]
    const scope = conv ? { projects: watchedProjects, conversations: next } : { projects: next, conversations: watchedConvs }
    setSaving(true)
    try {
      if (scope.projects.length === 0 && scope.conversations.length === 0) await setObserver(false)
      else await setObserver(true, scope)
      toast.success(watching ? `Stopped watching ${label}.` : `Watching ${label}.`)
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "The Observer was not switched.")
    } finally {
      setSaving(false)
    }
  }

  return (
    <Button type="button" size="sm" variant={watching ? "outline" : "default"} disabled={saving} onClick={() => void toggle()} className="w-fit">
      {watching ? "Stop watching" : `Watch ${label}`}
    </Button>
  )
}

/** What it is doing now, in one sentence, with the one switch that matters here. */
function DoingNow({ observer, operator, project, conversation }: { observer: ObserverPage; operator: boolean; project: string; conversation: string }) {
  const look = observerStatusLook[observer.status]
  const current = observer.current
  const here = conversation !== "" && (observer.availableConversations ?? []).some((c) => c.id === conversation)
  const watchingHere = observer.on && (observer.conversations ?? []).includes(conversation)
  return (
    <section aria-label="What it is doing now" className="grid gap-2">
      <div className="flex items-center gap-2">
        <ObserverStatusDot status={observer.status} />
        <span className="text-sm font-medium">{look.label}</span>
      </div>
      {current ? (
        <p className="flex flex-wrap items-center gap-1.5 text-sm text-pretty">
          <span>
            {observerKinds[current.kind].label}
            {current.request !== conversation && (
              <>
                {" in "}
                <RequestLink id={current.request} tab={observerKinds[current.kind].tab} />
              </>
            )}
          </span>
          {current.request !== conversation && <ObserverProjectBadge project={current.project} />}
        </p>
      ) : (
        <p className="text-muted-foreground text-sm text-pretty">
          {here ? (watchingHere ? "Watching this conversation. Nothing to decide right now." : "Not watching this conversation.") : look.idle}
        </p>
      )}
      {operator ? (
        <WatchHere observer={observer} project={project} conversation={conversation} />
      ) : (
        <p className="text-muted-foreground text-xs">Only an Operator can switch it on or off.</p>
      )}
    </section>
  )
}

function Block({ title, count, children }: { title: string; count?: number; children: ReactNode }) {
  return (
    <section className="grid gap-3 border-t pt-4">
      <h3 className="text-sm font-medium">
        {title}
        {count !== undefined && <span className="text-muted-foreground ml-2 font-normal tabular-nums">{count}</span>}
      </h3>
      {children}
    </section>
  )
}

/**
 * The Observer's essentials, in the drawer beside a conversation and in the sheet elsewhere:
 * what waits for a person (with its actions), what it is doing now, and its last few decisions.
 * Everything else is on the Observer page, one "Details" link away.
 */
export function ObserverPanel({
  observer,
  error,
  pending,
  operator,
  activeProject,
  activeConversation,
  heading,
  headerActions,
  onNavigate,
}: {
  observer: ObserverPage | null
  error: ApiError | null
  pending: Approval[]
  operator: boolean
  activeProject: string
  activeConversation: string
  heading: ReactNode
  headerActions?: ReactNode
  onNavigate?: () => void
}) {
  const waiting = activeConversation ? pending.filter((a) => a.request === activeConversation) : pending
  const elsewhere = pending.length - waiting.length
  const allLog = observer?.log ?? []
  const log = activeConversation ? allLog.filter((e) => e.request === activeConversation) : activeProject ? allLog.filter((e) => e.project === activeProject) : allLog
  const scopeName = activeConversation ? "this conversation" : activeProject ? "this project" : ""

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center justify-between gap-2 border-b px-4 py-3">
        {heading}
        <div className="flex items-center gap-2">
          <Link to="/observer" onClick={onNavigate} className="text-primary focus-visible:ring-ring/50 inline-flex items-center gap-1 rounded text-xs font-medium outline-none hover:underline focus-visible:ring-2">
            Details <ArrowRight className="size-3" aria-hidden />
          </Link>
          {headerActions}
        </div>
      </div>
      <div className="grid min-h-0 flex-1 content-start gap-5 overflow-y-auto overscroll-contain p-4">
        {!observer ? (
          <p className="text-muted-foreground text-sm">{error ? `The Observer did not load: ${error.message}` : "Loading the Observer."}</p>
        ) : (
          <>
            {waiting.length > 0 && (
              <section aria-label="Waiting for your OK" className="grid gap-3">
                <h3 className="text-sm font-medium">
                  Waiting for your OK<span className="text-muted-foreground ml-2 font-normal tabular-nums">{waiting.length}</span>
                </h3>
                <CommandApprovals items={waiting} showRequest={!activeConversation} edge compact />
              </section>
            )}
            {elsewhere > 0 && (
              <p className="text-muted-foreground text-sm">
                {elsewhere === 1 ? "1 more command waits" : `${elsewhere} more commands wait`} in other conversations.{" "}
                <Link to="/observer" onClick={onNavigate} className="text-foreground font-medium underline underline-offset-4">
                  Review them
                </Link>
              </p>
            )}
            <DoingNow observer={observer} operator={operator} project={activeProject} conversation={activeConversation} />
            <Block title="Recent decisions">
              {log.length === 0 ? (
                <p className="text-muted-foreground text-sm text-pretty">
                  {scopeName ? `No decisions in ${scopeName} yet.` : "No decisions yet. Each one shows here with its reason once the Observer acts."}
                </p>
              ) : (
                <>
                  <ul className="grid gap-4 divide-y [&>li]:pt-4 [&>li:first-child]:pt-0">
                    {log.slice(0, DECISIONS_SHOWN).map((e, i) => (
                      <ObserverEntryCard key={`${e.at}-${e.kind}-${e.item}-${i}`} entry={e} showRequest={!activeConversation} />
                    ))}
                  </ul>
                  {log.length > DECISIONS_SHOWN && <p className="text-muted-foreground text-xs">Latest {DECISIONS_SHOWN} of {log.length}.</p>}
                </>
              )}
            </Block>
          </>
        )}
      </div>
    </div>
  )
}
