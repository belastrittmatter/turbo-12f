import { ChatCircleText, DotsThree, FlagCheckered, GearSix, GitMerge, GithubLogo, Lightbulb, Plus, Robot, ShieldCheck, type Icon } from "@phosphor-icons/react"
import type { KeyboardEvent, PointerEvent } from "react"

import type { BoardAssignee, BoardAutomation, BoardCard, BoardColumn, BoardNeed } from "@/api/types"
import type { BoardView } from "@/components/board/card-state"
import { KanbanCard, type CardMode } from "@/components/kanban/card"
import { Button } from "@/components/optics/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { Switch } from "@/components/optics/switch"
import { formatAgo } from "@/lib/format"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

export const automationIcons: Record<string, Icon> = {
  github: GithubLogo,
  plan: Lightbulb,
  agent: Robot,
  comments: ChatCircleText,
  checks: ShieldCheck,
  merge: GitMerge,
}

export function AutomationRow({ automation, canEdit, busy, onToggle }: { automation: BoardAutomation; canEdit: boolean; busy: boolean; onToggle: (key: string, on: boolean) => void }) {
  const Glyph = automationIcons[automation.icon] ?? Robot
  const detail = !automation.available ? automation.reason : automation.lastNote
  return (
    <li className="flex items-start gap-2 py-1">
      <Glyph className={cn("mt-0.5 size-4 shrink-0", automation.enabled ? "text-foreground" : "text-muted-foreground")} aria-hidden />
      <div className="min-w-0 flex-1">
        <p className={cn("text-xs leading-snug", automation.enabled ? "text-foreground" : "text-muted-foreground")}>{automation.label}</p>
        {detail && (
          <p className="text-muted-foreground mt-0.5 text-[0.7rem] leading-snug text-pretty">
            {detail}
            {automation.available && automation.lastRun ? ` · ${formatAgo(automation.lastRun)}` : ""}
          </p>
        )}
      </div>
      <span className="text-muted-foreground mt-0.5 w-5 text-right text-[0.65rem]" aria-hidden>
        {automation.enabled ? "On" : "Off"}
      </span>
      <Switch
        size="sm"
        checked={automation.enabled}
        disabled={!canEdit || !automation.available || busy}
        onCheckedChange={(on) => onToggle(automation.key, on)}
        aria-label={`${automation.label}: ${automation.enabled ? "on" : "off"}`}
        data-no-drag
      />
    </li>
  )
}

type Props = {
  column: BoardColumn
  /** Where this lane sits on the track, and how far along the track the work has got. */
  index: number
  furthest: number
  last: boolean
  detailed: boolean
  view: BoardView
  assignees: BoardAssignee[]
  canEdit: boolean
  /** Files tickets: an Editor or a client. */
  canCreate: boolean
  modeOf: (id: string) => CardMode
  busyAutomation: string
  /** The card an action is on its way for. */
  busyCard: string
  filtered: boolean
  onOpen: (card: BoardCard) => void
  onStart: (card: BoardCard) => void
  onAct: (card: BoardCard, need: BoardNeed) => void
  onReady: (card: BoardCard, ready: boolean) => void
  onCreate: () => void
  onSettings: () => void
  onToggle: (key: string, on: boolean) => void
  onPointerDown: (card: BoardCard, e: PointerEvent<HTMLElement>) => void
  onKeyDown: (card: BoardCard, e: KeyboardEvent<HTMLElement>) => void
  consumeClick: () => boolean
}

/** The stretch of track above a lane: driven (racing line) up to the furthest lane with work, dotted beyond it, a flag at the end. */
function LaneTrack({ index, furthest, last }: { index: number; furthest: number; last: boolean }) {
  const reached = index <= furthest
  const driven = index < furthest
  return (
    <div aria-hidden className="relative h-4">
      {!last && <span className={cn("absolute top-1/2 left-0 -right-3 h-[3px] -translate-y-1/2", driven ? "racing-line" : "track-dots h-1")} />}
      {last ? (
        <FlagCheckered className={cn("absolute top-1/2 left-0 size-4 -translate-y-1/2", reached ? "text-foreground" : "text-muted-foreground/60")} weight={reached ? "fill" : "regular"} />
      ) : (
        <span className={cn("ring-background absolute top-1/2 left-0 size-3 -translate-y-1/2 rounded-full ring-4", reached ? "bg-primary" : "bg-border")} />
      )}
    </div>
  )
}

export function BoardColumnView({ column, index, furthest, last, detailed, view, assignees, canEdit, canCreate, modeOf, busyAutomation, busyCard, filtered, onOpen, onStart, onAct, onReady, onCreate, onSettings, onToggle, onPointerDown, onKeyDown, consumeClick }: Props) {
  const heading = `board-column-${column.id}`
  const client = view === "client"
  const running = client ? [] : column.automations.filter((a) => a.enabled && a.available)
  return (
    <section data-board-column={column.id} aria-labelledby={heading} className="flex min-w-0 snap-start flex-col gap-2">
      <header className="space-y-1.5">
        <LaneTrack index={index} furthest={furthest} last={last} />
        <div className="flex items-center gap-2">
          <h2 id={heading} className="text-base font-semibold">
            {column.name}
          </h2>
          <span className="text-muted-foreground text-sm tabular-nums">
            {column.cards.length}
            <span className="sr-only"> cards</span>
          </span>
          <div className="ml-auto flex items-center gap-0.5">
            {column.id === "backlog" && canCreate && (
              <Tip label="New ticket (N)">
                <Button type="button" variant="ghost" size="icon-sm" aria-label="New ticket in Backlog" onClick={onCreate}>
                  <Plus weight="bold" aria-hidden />
                </Button>
              </Tip>
            )}
            {!client && (
              <DropdownMenu>
                <Tip label="More">
                  <DropdownMenuTrigger render={<Button type="button" variant="ghost" size="icon-sm" aria-label={`${column.name} column menu`} />}>
                    <DotsThree weight="bold" aria-hidden />
                  </DropdownMenuTrigger>
                </Tip>
                <DropdownMenuContent align="end" className="min-w-44">
                  {column.id === "backlog" && canCreate && (
                    <DropdownMenuItem onClick={onCreate}>
                      <Plus aria-hidden /> New ticket
                    </DropdownMenuItem>
                  )}
                  <DropdownMenuItem onClick={onSettings}>
                    <GearSix aria-hidden /> Automation settings
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            )}
          </div>
        </div>
        {!detailed && running.length > 0 && (
          <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
            <Robot className="size-3.5 shrink-0" aria-hidden />
            <span className="truncate">{running[0]!.label}</span>
            {running.length > 1 && <span className="shrink-0">+{running.length - 1}</span>}
          </p>
        )}
      </header>
      {detailed && !client && (
        <ul aria-label={`${column.name} automations`} className="divide-foreground/8 divide-y">
          {column.automations.map((a) => (
            <AutomationRow key={a.key} automation={a} canEdit={canEdit} busy={busyAutomation === a.key} onToggle={onToggle} />
          ))}
        </ul>
      )}
      <div className="bg-muted/40 relative flex min-h-24 flex-1 flex-col overflow-hidden rounded-xl p-2">
        {last && <span aria-hidden className="chequered pointer-events-none absolute inset-x-0 top-0 h-24 [mask-image:linear-gradient(to_bottom,black,transparent)]" />}
        <ul aria-label={`${column.name} cards`} className="relative flex flex-1 flex-col gap-2">
          {column.cards.map((card) => (
            <KanbanCard
              key={card.id}
              card={card}
              assignees={assignees}
              view={view}
              mode={modeOf(card.id)}
              draggable={canEdit}
              canEdit={canEdit}
              detailed={detailed}
              busy={busyCard === card.id}
              onOpen={onOpen}
              onStart={onStart}
              onAct={onAct}
              onReady={onReady}
              onPointerDown={onPointerDown}
              onKeyDown={onKeyDown}
              consumeClick={consumeClick}
            />
          ))}
          {column.cards.length === 0 && (
            <li className="text-muted-foreground flex flex-1 flex-col items-center justify-center gap-2 px-3 py-6 text-center text-sm text-pretty">
              {filtered
                ? "No cards match the filters."
                : column.id === "backlog"
                  ? client
                    ? "Nothing filed yet. Send the team your first ticket."
                    : "No tickets yet. Create one, or let GitHub issues arrive."
                  : canEdit
                    ? "Nothing here yet. Drag a card in."
                    : "Nothing here yet."}
              {!filtered && column.id === "backlog" && canCreate && (
                <Button type="button" variant="outline" size="sm" onClick={onCreate}>
                  <Plus aria-hidden /> {client ? "New ticket" : "Create the first ticket"}
                </Button>
              )}
            </li>
          )}
        </ul>
      </div>
    </section>
  )
}
