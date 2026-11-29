import { useCallback, useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent, type RefObject } from "react"

import type { BoardCard, BoardColumn, BoardColumnId } from "@/api/types"
import { beforeOf, columnName, columnOrder, findCard, sameSpot, startDrop, stepDrop, withDrop, type DropStep, type DropTarget } from "@/lib/board"

export type Ghost = { card: BoardCard; x: number; y: number; width: number; offsetX: number; offsetY: number }

export type DragState = { drop: DropTarget; mode: "pointer" | "keyboard"; ghost?: Ghost }

type Options = {
  columns: BoardColumn[]
  enabled: boolean
  boardRef: RefObject<HTMLElement | null>
  onMove: (id: string, column: BoardColumnId, before: string) => void
}

const threshold = 5

const keySteps: Record<string, DropStep> = { ArrowLeft: "left", ArrowRight: "right", ArrowUp: "up", ArrowDown: "down" }

export function dropAt(board: HTMLElement, x: number, y: number, id: string): { column: BoardColumnId; index: number } | null {
  const cols = Array.from(board.querySelectorAll<HTMLElement>("[data-board-column]"))
  if (cols.length === 0) return null
  let best: HTMLElement | null = null
  let bestGap = Infinity
  for (const el of cols) {
    const r = el.getBoundingClientRect()
    const gap = x < r.left ? r.left - x : x > r.right ? x - r.right : 0
    if (gap < bestGap) {
      best = el
      bestGap = gap
    }
  }
  const column = best?.dataset.boardColumn
  if (!best || !column || !columnOrder.includes(column as BoardColumnId)) return null
  const cards = Array.from(best.querySelectorAll<HTMLElement>("[data-board-card]")).filter((el) => el.dataset.boardCard !== id)
  let index = 0
  for (const el of cards) {
    const r = el.getBoundingClientRect()
    if (y > r.top + r.height / 2) index++
  }
  return { column: column as BoardColumnId, index }
}

export function useBoardDnd({ columns, enabled, boardRef, onMove }: Options) {
  const [drag, setDrag] = useState<DragState | null>(null)
  const [announcement, setAnnouncement] = useState("")
  const columnsRef = useRef(columns)
  const onMoveRef = useRef(onMove)
  useEffect(() => {
    columnsRef.current = columns
    onMoveRef.current = onMove
  })
  const dragRef = useRef<DragState | null>(null)
  const justDragged = useRef(false)
  const detach = useRef<(() => void) | null>(null)
  const pending = useRef<{ id: string; x: number; y: number; card: BoardCard; rect: DOMRect } | null>(null)

  const update = useCallback((next: DragState | null) => {
    dragRef.current = next
    setDrag(next)
  }, [])

  const finish = useCallback(
    (commit: boolean) => {
      const cur = dragRef.current
      pending.current = null
      detach.current?.()
      update(null)
      if (!cur) return
      justDragged.current = true
      setTimeout(() => (justDragged.current = false), cur.mode === "pointer" ? 0 : 300)
      const cols = columnsRef.current
      if (!commit) {
        setAnnouncement("Move cancelled.")
        return
      }
      if (sameSpot(cols, cur.drop)) {
        setAnnouncement("Dropped where it was.")
        return
      }
      setAnnouncement(`Moved to ${columnName(cols, cur.drop.column)}, position ${cur.drop.index + 1}.`)
      onMoveRef.current(cur.drop.id, cur.drop.column, beforeOf(cols, cur.drop))
    },
    [update],
  )

  const keyboardActive = drag?.mode === "keyboard"
  useEffect(() => {
    if (!keyboardActive) return
    const onKey = (e: KeyboardEvent) => {
      const cur = dragRef.current
      if (!cur) return
      const step = keySteps[e.key]
      if (step) {
        e.preventDefault()
        e.stopPropagation()
        const next = stepDrop(columnsRef.current, cur.drop, step)
        update({ ...cur, drop: next })
        setAnnouncement(`${columnName(columnsRef.current, next.column)}, position ${next.index + 1}.`)
      } else if (e.key === " " || e.key === "Enter") {
        e.preventDefault()
        e.stopPropagation()
        finish(true)
      } else if (e.key === "Escape") {
        e.preventDefault()
        e.stopPropagation()
        finish(false)
      }
    }
    window.addEventListener("keydown", onKey, true)
    return () => window.removeEventListener("keydown", onKey, true)
  }, [keyboardActive, finish, update])

  const focusId = keyboardActive ? drag.drop.id : null
  const focusSpot = keyboardActive ? `${drag.drop.column}:${drag.drop.index}` : ""
  useEffect(() => {
    if (!focusId) return
    const card = Array.from(boardRef.current?.querySelectorAll<HTMLElement>("[data-board-card]") ?? []).find((el) => el.dataset.boardCard === focusId)
    card?.querySelector<HTMLElement>("[data-card-open]")?.focus()
  }, [focusId, focusSpot, boardRef])

  const onCardPointerDown = useCallback(
    (card: BoardCard, e: ReactPointerEvent<HTMLElement>) => {
      if (!enabled || e.button !== 0 || dragRef.current) return
      const target = e.target as HTMLElement
      if (target.closest("[data-no-drag]")) return
      if (e.pointerType === "touch" && !target.closest("[data-drag-handle]")) return
      const rect = e.currentTarget.getBoundingClientRect()
      pending.current = { id: card.id, x: e.clientX, y: e.clientY, card, rect }
      const move = (ev: PointerEvent) => {
        const p = pending.current
        const board = boardRef.current
        if (!p || !board) return
        const cur = dragRef.current
        if (!cur) {
          if (Math.hypot(ev.clientX - p.x, ev.clientY - p.y) < threshold) return
          const at = findCard(columnsRef.current, p.id)
          if (!at) return
          update({
            mode: "pointer",
            drop: { id: p.id, column: at.column, index: at.index },
            ghost: { card: p.card, x: ev.clientX, y: ev.clientY, width: p.rect.width, offsetX: p.x - p.rect.left, offsetY: p.y - p.rect.top },
          })
          return
        }
        const spot = dropAt(board, ev.clientX, ev.clientY, cur.drop.id)
        update({ ...cur, drop: spot ? { id: cur.drop.id, ...spot } : cur.drop, ghost: cur.ghost ? { ...cur.ghost, x: ev.clientX, y: ev.clientY } : cur.ghost })
      }
      const up = () => {
        if (dragRef.current) finish(true)
        else {
          pending.current = null
          detach.current?.()
        }
      }
      const cancel = () => finish(false)
      const key = (ev: KeyboardEvent) => {
        if (ev.key === "Escape") finish(false)
      }
      window.addEventListener("pointermove", move)
      window.addEventListener("pointerup", up)
      window.addEventListener("pointercancel", cancel)
      window.addEventListener("keydown", key)
      detach.current = () => {
        window.removeEventListener("pointermove", move)
        window.removeEventListener("pointerup", up)
        window.removeEventListener("pointercancel", cancel)
        window.removeEventListener("keydown", key)
        detach.current = null
      }
    },
    [enabled, update, boardRef, finish],
  )

  const onCardKeyDown = useCallback(
    (card: BoardCard, e: ReactKeyboardEvent<HTMLElement>) => {
      if (!enabled || e.key !== " " || dragRef.current) return
      e.preventDefault()
      const cols = columnsRef.current
      const drop = startDrop(cols, card.id)
      if (!drop) return
      justDragged.current = true
      setTimeout(() => (justDragged.current = false), 300)
      update({ mode: "keyboard", drop })
      setAnnouncement(`Picked up ${card.title}, ${columnName(cols, drop.column)}, position ${drop.index + 1}. Arrow keys move it, Space drops it, Escape cancels.`)
    },
    [enabled, update],
  )

  useEffect(() => () => detach.current?.(), [])

  const consumeClick = useCallback(() => {
    if (!justDragged.current) return false
    justDragged.current = false
    return true
  }, [])

  const shown = drag ? withDrop(columns, drag.drop) : columns

  return { drag, shown, announcement, onCardPointerDown, onCardKeyDown, consumeClick }
}
