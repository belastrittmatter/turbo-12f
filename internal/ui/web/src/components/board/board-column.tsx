import { ChatCircleText, DotsThree, GearSix, GitMerge, GithubLogo, Lightbulb, Plus, Robot, ShieldCheck, type Icon } from "@phosphor-icons/react"
import type { KeyboardEvent, PointerEvent } from "react"

import type { BoardAssignee, BoardAutomation, BoardCard, BoardColumn, BoardColumnId } from "@/api/types"
import { BoardCardItem, type CardMode } from "@/components/board/board-card"
import { Badge } from "@/components/optics/badge"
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

const tints: Record<BoardColumnId, { surface: string; dot: string }> = {
  backlog: { surface: "bg-neutral-500/[0.07] dark:bg-neutral-400/[0.08]", dot: "bg-neutral-400" },
  implement: { surface: "bg-slate-500/[0.10] dark:bg-slate-400/[0.10]", dot: "bg-slate-500 dark:bg-slate-400" },
  verify: { surface: "bg-amber-500/[0.10] dark:bg-amber-400/[0.09]", dot: "bg-amber-500" },
  done: { surface: "bg-lime-500/[0.11] dark:bg-lime-400/[0.09]", dot: "bg-lime-600 dark:bg-lime-400" },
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

export function BoardColumnView({ column, assignees, canEdit, modeOf, busyAutomation, filtered, onOpen, onCreate, onSettings, onToggle, onPointerDown, onKeyDown, consumeClick }: Props) {
  const tint = tints[column.id]
  const heading = `board-column-${column.id}`
  return (
    <section data-board-column={column.id} aria-labelledby={heading} className={cn("flex min-w-0 flex-col gap-2 rounded-xl border p-2.5", tint.surface)}>
      <header className="flex items-center gap-2 px-0.5">
        <span aria-hidden className={cn("size-2 rounded-full", tint.dot)} />
        <h2 id={heading} className="text-sm font-semibold tracking-tight">
          {column.name}
        </h2>
        <Badge variant="secondary" className="h-4 min-w-4 px-1 text-[0.65rem] tabular-nums">
          {column.cards.length}
        </Badge>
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
      </header>
      <ul aria-label={`${column.name} automations`} className="divide-foreground/8 divide-y px-0.5">
        {column.automations.map((a) => (
          <AutomationRow key={a.key} automation={a} canEdit={canEdit} busy={busyAutomation === a.key} onToggle={onToggle} />
        ))}
      </ul>
      <ul aria-label={`${column.name} cards`} className="flex min-h-24 flex-1 flex-col gap-2">
        {column.cards.map((card) => (
          <BoardCardItem
            key={card.id}
            card={card}
            assignees={assignees}
            mode={modeOf(card.id)}
            draggable={canEdit}
            onOpen={onOpen}
            onPointerDown={onPointerDown}
            onKeyDown={onKeyDown}
            consumeClick={consumeClick}
          />
        ))}
        {column.cards.length === 0 && (
          <li className="text-muted-foreground grid flex-1 place-items-center rounded-lg border border-dashed px-3 py-6 text-center text-xs text-pretty">
            {filtered ? "No cards match the filters." : column.id === "backlog" ? "No issues yet. Create one, or let GitHub issues arrive." : "Nothing here yet. Drag a card in."}
          </li>
        )}
      </ul>
    </section>
  )
}
