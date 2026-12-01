import { ArrowRight, Check, DotsSixVertical, GithubLogo, HandWaving, Hammer } from "@phosphor-icons/react"
import type { KeyboardEvent, PointerEvent } from "react"
import { Link } from "react-router"

import type { BoardAssignee, BoardCard, BoardNeed } from "@/api/types"
import { AssigneeAvatar } from "@/components/board/assignee-avatar"
import { PersonLink } from "@/components/person/person-link"
import { cardState, type BoardView } from "@/components/board/card-state"
import { ConfidenceMeter } from "@/components/board/confidence-meter"
import { PartPips, RolePips } from "@/components/kanban/pips"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { StatusLine } from "@/components/kanban/status-line"
import { assigneeView, kindOf, safeGitHubURL, visibleLabels } from "@/lib/board"
import { useCan } from "@/components/connect-gate"
import { formatAgo } from "@/lib/format"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

export type CardMode = "idle" | "placeholder" | "lifted"

type Props = {
  card: BoardCard
  assignees: BoardAssignee[]
  view: BoardView
  mode: CardMode
  draggable: boolean
  /** An Editor of the project: the card offers to start its run. */
  canEdit: boolean
  detailed?: boolean
  /** An action on this card is on its way. */
  busy?: boolean
  onOpen: (card: BoardCard) => void
  onStart: (card: BoardCard) => void
  onAct: (card: BoardCard, need: BoardNeed) => void
  /** Hand the card to the factory (true) or take it back (false). */
  onReady: (card: BoardCard, ready: boolean) => void
  onPointerDown: (card: BoardCard, e: PointerEvent<HTMLElement>) => void
  onKeyDown: (card: BoardCard, e: KeyboardEvent<HTMLElement>) => void
  consumeClick: () => boolean
}

const asks: Record<BoardNeed, { text: string; action: string }> = {
  reply: { text: "Needs your answer", action: "Answer" },
  ok: { text: "Needs your OK", action: "Review" },
  build: { text: "Ready to build", action: "Build it" },
  retry: { text: "Stopped, needs a restart", action: "Try again" },
  signoff: { text: "Needs your sign-off", action: "Review and sign off" },
}

const quiet = "text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 rounded underline-offset-2 outline-none hover:underline focus-visible:ring-2"

/**
 * One ticket on the track: what it is, how far its run has got (the slanted pips), plain words for where it stands,
 * and, when the run needs the viewer, a kerb edge with the button that settles it.
 */
export function KanbanCard({ card, assignees, view, mode, draggable, canEdit, detailed = false, busy = false, onOpen, onStart, onAct, onReady, onPointerDown, onKeyDown, consumeClick }: Props) {
  const github = card.github ? safeGitHubURL(card.github.url) : undefined
  const pr = card.prUrl ? safeGitHubURL(card.prUrl) : undefined
  const state = cardState(card, view)
  const who = assigneeView(card.assignee, assignees)
  const run = card.run
  const need = run?.needs
  const can = useCan().startConversation
  const kind = kindOf(card.labels)
  const labels = visibleLabels(card.labels)
  const blocked = card.labels.includes("status:blocked")
  const stuck = run?.stuck === true && !run.running
  const finished = card.column === "done"
  return (
    <li
      data-board-card={card.id}
      data-needs={need ?? undefined}
      onPointerDown={(e) => onPointerDown(card, e)}
      className={cn(
        "bg-card group/card relative overflow-hidden rounded-lg border p-3 shadow-xs transition-shadow select-none",
        draggable && "cursor-grab",
        (need || card.syncError) && "pl-4",
        mode === "placeholder" && "border-foreground/30 bg-transparent opacity-50 shadow-none [&>*]:invisible",
        mode === "lifted" && "ring-ring shadow-lg ring-2",
        mode === "idle" && "hover:shadow-sm",
      )}
    >
      {need ? (
        <span aria-hidden className={cn("absolute inset-y-0 left-0 w-1", stuck ? "kerb-danger" : "kerb")} />
      ) : card.syncError && view === "factory" ? (
        <span aria-hidden className="kerb-danger absolute inset-y-0 left-0 w-1" />
      ) : null}
      {finished && <span aria-hidden className="chequered pointer-events-none absolute top-0 right-0 h-12 w-24 [mask-image:linear-gradient(to_bottom_left,black,transparent)]" />}
      <div className="text-muted-foreground relative flex items-center gap-1.5 text-xs">
        <span className="tabular-nums">#{card.number}</span>
        <span aria-hidden>·</span>
        <Tip label={new Date(card.createdAt * 1000).toLocaleString()}>
          <span>{formatAgo(card.createdAt)}</span>
        </Tip>
        {kind && (
          <Badge variant="outline" className="h-4 px-1.5 text-[0.65rem]">
            {kind}
          </Badge>
        )}
        {card.factory && (
          <Tip label="The factory opened this issue and moves it as it works">
            <Badge variant="outline" className="h-4 px-1.5 text-[0.65rem]">
              {card.lane ? `Factory · ${card.lane}` : "Factory"}
            </Badge>
          </Tip>
        )}
        {card.github && github ? (
          <Tip label={`GitHub #${card.github.number}`}>
            <a
              data-no-drag
              href={github}
              target="_blank"
              rel="noreferrer"
              aria-label={`Open GitHub issue #${card.github.number}`}
              className="hover:text-foreground focus-visible:ring-ring/50 -m-0.5 rounded p-0.5 outline-none focus-visible:ring-2"
            >
              <GithubLogo className="size-3.5" weight="fill" aria-hidden />
            </a>
          </Tip>
        ) : null}
        {draggable && (
          <span data-drag-handle aria-hidden className="ml-auto -mr-1 touch-none rounded p-0.5 opacity-0 transition-opacity group-hover/card:opacity-60 [@media(pointer:coarse)]:opacity-60">
            <DotsSixVertical className="size-4" weight="bold" />
          </span>
        )}
      </div>
      <button
        type="button"
        data-card-open
        aria-roledescription={draggable ? "draggable card" : undefined}
        aria-describedby={draggable ? "board-drag-help" : undefined}
        onClick={() => {
          if (!consumeClick()) onOpen(card)
        }}
        onKeyDown={(e) => onKeyDown(card, e)}
        className="focus-visible:ring-ring/60 relative mt-1 block w-full rounded text-left text-sm leading-snug font-medium text-pretty outline-none focus-visible:ring-2"
      >
        {card.title}
      </button>
      {(labels.length > 0 || blocked) && (
        <ul className="relative mt-2 flex flex-wrap gap-1" aria-label="Labels">
          {blocked && (
            <li>
              <Badge variant="outline" className="h-4 px-1.5 text-[0.65rem]">
                Blocked
              </Badge>
            </li>
          )}
          {labels.slice(0, 3).map((l) => (
            <li key={l}>
              <Badge variant="secondary" className="h-4 px-1.5 text-[0.65rem]">
                {l}
              </Badge>
            </li>
          ))}
          {labels.length > 3 && (
            <li>
              <Badge variant="outline" className="h-4 px-1.5 text-[0.65rem]">
                +{labels.length - 3}
              </Badge>
            </li>
          )}
        </ul>
      )}
      <StatusLine tone={state.tone} className="relative mt-2.5">
        {state.label}
      </StatusLine>
      {run && !finished && (
        <div className="relative mt-2 grid gap-1.5">
          <RolePips run={run} />
          {detailed && <PartPips parts={run.parts} />}
        </div>
      )}
      {detailed && view === "factory" && <ConfidenceMeter value={card.confidence} className="relative mt-2" />}
      {need && (
        <div data-no-drag className="relative mt-2.5 flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5">
          <p className="flex items-center gap-1.5 text-xs leading-snug font-medium">
            <HandWaving className="text-primary size-4 shrink-0" weight="fill" aria-hidden />
            {asks[need].text}
          </p>
          <Tip label={(need === "build" || need === "retry") && !can.allowed ? can.reason : undefined}>
            <Button
              type="button"
              size="sm"
              disabled={busy || ((need === "build" || need === "retry") && !can.allowed)}
              focusableWhenDisabled={(need === "build" || need === "retry") && !can.allowed}
              onClick={() => (need === "build" || need === "retry" ? onAct(card, need) : onOpen(card))}
              aria-label={`${asks[need].action}: ${card.title}`}
            >
              {(need === "build" || need === "retry") && <Hammer aria-hidden />}
              {asks[need].action}
            </Button>
          </Tip>
        </div>
      )}
      {card.column === "backlog" && canEdit && !card.requestId && !card.factory && (
        <div data-no-drag className="relative mt-2.5 flex flex-wrap items-center gap-2">
          <Tip label={can.allowed ? undefined : can.reason}>
            <Button type="button" variant="outline" size="sm" disabled={busy || !can.allowed} focusableWhenDisabled={!can.allowed} onClick={() => onStart(card)} aria-label={`Start work on ${card.title}`}>
              Start <ArrowRight aria-hidden />
            </Button>
          </Tip>
          {card.ready ? (
            <>
              <Badge variant="secondary" className="h-5 px-2 text-[0.7rem]">
                <Check aria-hidden /> Ready for the factory
              </Badge>
              <button type="button" disabled={busy} onClick={() => onReady(card, false)} aria-label={`Take ${card.title} off the factory's list`} className={quiet}>
                Not ready
              </button>
            </>
          ) : (
            <Button type="button" variant="ghost" size="sm" disabled={busy} onClick={() => onReady(card, true)} aria-label={`Mark ${card.title} ready for the factory`}>
              Mark ready
            </Button>
          )}
        </div>
      )}
      <div className="relative mt-2.5 flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 border-t pt-2.5 text-xs">
        {view === "factory" ? (
          <span className="text-muted-foreground flex min-w-0 items-center gap-1.5">
            <AssigneeAvatar id={card.assignee} assignees={assignees} />
            {who.kind === "person" && who.id.includes("@") ? (
              <PersonLink email={who.id} data-no-drag className="truncate">
                {who.name}
              </PersonLink>
            ) : (
              <span className="truncate">{who.name}</span>
            )}
          </span>
        ) : (
          <span className="text-muted-foreground min-w-0 truncate">{card.factory ? "Opened by the factory" : card.mine ? "Filed by you" : card.createdBy ? `Filed by ${card.createdBy}` : "Filed on GitHub"}</span>
        )}
        <span className="flex shrink-0 items-center gap-3">
          {card.requestId && view === "factory" && (
            <Link data-no-drag to={`/c/${card.requestId}`} className="text-primary font-medium underline-offset-2 hover:underline focus-visible:ring-ring/50 rounded outline-none focus-visible:ring-2">
              Open conversation
            </Link>
          )}
          {pr && (
            <a data-no-drag href={pr} target="_blank" rel="noreferrer" className={quiet}>
              Pull request
            </a>
          )}
        </span>
      </div>
    </li>
  )
}
