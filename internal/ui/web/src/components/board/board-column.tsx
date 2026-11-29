import { ChatCircleText, DotsThree, FlagCheckered, GearSix, GitMerge, GithubLogo, Lightbulb, Plus, Robot, ShieldCheck, type Icon } from "@phosphor-icons/react"
import type { KeyboardEvent, PointerEvent } from "react"

import type { BoardAssignee, BoardAutomation, BoardCard, BoardColumn, BoardColumnId } from "@/api/types"
import { BoardCardItem, type CardMode } from "@/components/board/board-card"
import { Button } from "@/components/optics/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/optics/dropdown-menu"
import { Switch } from "@/components/optics/switch"
import { formatAgo } from "@/lib/format"
import { cn } from "@/lib/utils"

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
  assignees: BoardAssignee[]
  canEdit: boolean
  modeOf: (id: string) => CardMode
  busyAutomation: string
  filtered: boolean
  onOpen: (card: BoardCard) => void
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

export function BoardColumnView({ column, index, furthest, last, detailed, assignees, canEdit, modeOf, busyAutomation, filtered, onOpen, onCreate, onSettings, onToggle, onPointerDown, onKeyDown, consumeClick }: Props) {
  const heading = `board-column-${column.id}`
  const running = column.automations.filter((a) => a.enabled && a.available)
  return (
    <section data-board-column={column.id} aria-labelledby={heading} className="flex min-w-0 flex-col gap-2">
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
            {column.id === "backlog" && canEdit && (
              <Button type="button" variant="ghost" size="icon-sm" aria-label="Create issue" title="Create issue" onClick={onCreate}>
                <Plus weight="bold" aria-hidden />
              </Button>
            )}
            <DropdownMenu>
              <DropdownMenuTrigger render={<Button type="button" variant="ghost" size="icon-sm" aria-label={`${column.name} column menu`} title="More" />}>
                <DotsThree weight="bold" aria-hidden />
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end" className="min-w-44">
                {column.id === "backlog" && canEdit && (
                  <DropdownMenuItem onClick={onCreate}>
                    <Plus aria-hidden /> Create issue
                  </DropdownMenuItem>
                )}
                <DropdownMenuItem onClick={onSettings}>
                  <GearSix aria-hidden /> Automation settings
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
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
      {detailed && (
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
            <BoardCardItem
              key={card.id}
              card={card}
              assignees={assignees}
              mode={modeOf(card.id)}
              draggable={canEdit}
              detailed={detailed}
              onOpen={onOpen}
              onPointerDown={onPointerDown}
              onKeyDown={onKeyDown}
              consumeClick={consumeClick}
            />
          ))}
          {column.cards.length === 0 && (
            <li className="text-muted-foreground flex flex-1 flex-col items-center justify-center gap-2 px-3 py-6 text-center text-sm text-pretty">
              {filtered ? "No cards match the filters." : column.id === "backlog" ? "No issues yet. Create one, or let GitHub issues arrive." : "Nothing here yet. Drag a card in."}
              {!filtered && column.id === "backlog" && canEdit && (
                <Button type="button" variant="outline" size="sm" onClick={onCreate}>
                  <Plus aria-hidden /> Create the first issue
                </Button>
              )}
            </li>
          )}
        </ul>
      </div>
    </section>
  )
}
