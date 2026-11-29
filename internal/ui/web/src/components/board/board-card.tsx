import { DotsSixVertical, GithubLogo } from "@phosphor-icons/react"
import type { KeyboardEvent, PointerEvent } from "react"

import type { BoardAssignee, BoardCard } from "@/api/types"
import { AssigneeAvatar } from "@/components/board/assignee-avatar"
import { ConfidenceMeter } from "@/components/board/confidence-meter"
import { Badge } from "@/components/optics/badge"
import { formatAgo } from "@/lib/format"
import { safeGitHubURL } from "@/lib/board"
import { cn } from "@/lib/utils"

export type CardMode = "idle" | "placeholder" | "lifted"

type Props = {
  card: BoardCard
  assignees: BoardAssignee[]
  mode: CardMode
  draggable: boolean
  onOpen: (card: BoardCard) => void
  onPointerDown: (card: BoardCard, e: PointerEvent<HTMLElement>) => void
  onKeyDown: (card: BoardCard, e: KeyboardEvent<HTMLElement>) => void
  consumeClick: () => boolean
}

export function BoardCardItem({ card, assignees, mode, draggable, onOpen, onPointerDown, onKeyDown, consumeClick }: Props) {
  const github = card.github ? safeGitHubURL(card.github.url) : undefined
  return (
    <li
      data-board-card={card.id}
      onPointerDown={(e) => onPointerDown(card, e)}
      className={cn(
        "bg-card group/card relative rounded-lg border p-2.5 shadow-xs transition-shadow select-none",
        draggable && "cursor-grab",
        mode === "placeholder" && "border-foreground/30 bg-transparent opacity-50 shadow-none [&>*]:invisible",
        mode === "lifted" && "ring-ring shadow-lg ring-2",
        mode === "idle" && "hover:shadow-sm",
      )}
    >
      <div className="text-muted-foreground flex items-center gap-1.5 text-xs">
        {card.github && github ? (
          <a
            data-no-drag
            href={github}
            target="_blank"
            rel="noreferrer"
            aria-label={`Open GitHub issue #${card.github.number}`}
            title={`GitHub #${card.github.number}`}
            className="hover:text-foreground focus-visible:ring-ring/50 -m-0.5 rounded p-0.5 outline-none focus-visible:ring-2"
          >
            <GithubLogo className="size-3.5" weight="fill" aria-hidden />
          </a>
        ) : null}
        <span className="tabular-nums">#{card.number}</span>
        <span aria-hidden>·</span>
        <span title={new Date(card.createdAt * 1000).toLocaleString()}>{formatAgo(card.createdAt)}</span>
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
        className="focus-visible:ring-ring/60 mt-1 block w-full rounded text-left text-sm leading-snug font-medium text-pretty outline-none focus-visible:ring-2"
      >
        {card.title}
      </button>
      {card.labels.length > 0 && (
        <ul className="mt-1.5 flex flex-wrap gap-1" aria-label="Labels">
          {card.labels.slice(0, 3).map((l) => (
            <li key={l}>
              <Badge variant="secondary" className="h-4 px-1.5 text-[0.65rem]">
                {l}
              </Badge>
            </li>
          ))}
          {card.labels.length > 3 && (
            <li>
              <Badge variant="outline" className="h-4 px-1.5 text-[0.65rem]">
                +{card.labels.length - 3}
              </Badge>
            </li>
          )}
        </ul>
      )}
      {card.syncError && <p className="text-danger mt-1.5 text-[0.7rem]">GitHub has not taken the latest change.</p>}
      <div className="mt-2.5 flex items-center justify-between gap-2">
        <ConfidenceMeter value={card.confidence} />
        <AssigneeAvatar id={card.assignee} assignees={assignees} />
      </div>
    </li>
  )
}
