import { GearSix, Plus } from "@phosphor-icons/react"
import { useCallback, useEffect, useMemo, useRef, useState, type KeyboardEvent } from "react"
import { createPortal } from "react-dom"
import { useSearchParams } from "react-router"

import { ConnectGate, useCan } from "@/components/connect-gate"
import { api, ApiError } from "@/api/client"
import type { BoardAutomation, BoardCard, BoardColumnId, BoardNeed } from "@/api/types"
import { BoardColumnView } from "@/components/board/board-column"
import { BoardRepository } from "@/components/board/board-repository"
import { BoardSettings } from "@/components/board/board-settings"
import { BoardToolbar } from "@/components/board/board-toolbar"
import { useBoardDnd } from "@/components/board/use-board-dnd"
import { KanbanCard } from "@/components/kanban/card"
import { TicketDialog } from "@/components/kanban/ticket-dialog"
import { TicketSheet } from "@/components/kanban/ticket-sheet"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { useDetailed, useTopBarViewSwitch } from "@/components/view-switch"
import { applyMove, columnOrder, filterColumns, githubUnreadable, neighbour, noFilters, type BoardFilters, type BoardMutation, type BoardScope } from "@/lib/board"
import { isTyping } from "@/lib/modal-focus"
import { useActions } from "@/lib/use-actions"
import { useBoard } from "@/lib/use-board"
import { ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"

function announce(result: BoardMutation) {
  for (const note of result.notes) toast.success(note)
  for (const warning of result.warnings) toast.error(warning)
}

export function ProjectBoardPage() {
  useTopBarViewSwitch()
  const project = useProjectName()
  const board = useBoard(project)
  const [params, setParams] = useSearchParams()
  const [filters, setFilters] = useState<BoardFilters>(noFilters)
  const [creating, setCreating] = useState(false)
  const [settings, setSettings] = useState(false)
  const [busyAutomation, setBusyAutomation] = useState("")
  const [busyCard, setBusyCard] = useState("")
  const boardRef = useRef<HTMLDivElement>(null)
  const openId = params.get("issue")
  const detailed = useDetailed()
  const { run } = useActions(() => void board.load())

  const data = board.data
  const viewer = data?.viewer ?? ""
  const view = data?.view ?? "factory"
  const canCreate = data?.canCreate ?? false
  const visible = useMemo(() => (data ? filterColumns(data.columns, filters, viewer) : []), [data, filters, viewer])
  const filtered = filters.query.trim() !== "" || filters.scope !== "all" || filters.labels.length > 0 || filters.assignee !== "" || filters.minConfidence > 0

  const counts = useMemo<Record<BoardScope, number>>(() => {
    const cards = data?.columns.flatMap((c) => c.cards) ?? []
    return {
      all: cards.length,
      mine: cards.filter((c) => c.mine === true || c.assignee === viewer).length,
      needs: cards.filter((c) => c.run?.needs).length,
      unassigned: cards.filter((c) => c.assignee === "").length,
    }
  }, [data, viewer])

  const focusCard = useCallback((id: string) => {
    requestAnimationFrame(() => {
      const el = Array.from(boardRef.current?.querySelectorAll<HTMLElement>("[data-board-card]") ?? []).find((c) => c.dataset.boardCard === id)
      el?.querySelector<HTMLElement>("[data-card-open]")?.focus()
    })
  }, [])

  const move = async (id: string, column: BoardColumnId, before: string) => {
    board.setData((d) => (d ? { ...d, columns: applyMove(d.columns, id, column, before) } : d))
    try {
      const result = await api.post<BoardMutation>(projectApi(project, `board/issues/${encodeURIComponent(id)}`), { action: "move", column, before })
      announce(result)
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : "The card was not moved. Try again.")
    }
    await board.load()
  }

  const startGate = useCan().startConversation

  /** The Start button: the card goes to Implement, which starts the factory's conversation for it. */
  const start = async (card: BoardCard) => {
    setBusyCard(card.id)
    try {
      await move(card.id, "implement", "")
    } finally {
      setBusyCard("")
    }
  }

  /** Hand a Backlog card to the factory, or take it back: the card shows the mark at once and the factory collects it on its next pass. */
  const markReady = async (card: BoardCard, ready: boolean) => {
    setBusyCard(card.id)
    try {
      const result = await api.post<BoardMutation>(projectApi(project, `board/issues/${encodeURIComponent(card.id)}`), { action: "ready", ready: ready ? "1" : "0" })
      const { issue } = result
      board.setData((d) =>
        d ? { ...d, columns: d.columns.map((c) => ({ ...c, cards: c.cards.map((x) => (x.id === card.id ? { ...x, labels: issue.labels, ready: issue.ready === true, requestId: issue.requestId ?? x.requestId } : x)) })) } : d,
      )
      announce(result)
      if (ready && issue.ready) toast.success(`Marked #${card.number} ready. The factory picks it up on its next pass.`)
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : "The card was not handed over. Try again.")
    } finally {
      setBusyCard("")
    }
    await board.load()
  }

  /** A run that only waits for a press: build it, or try the stopped part again. */
  const act = async (card: BoardCard, need: BoardNeed) => {
    if (!card.requestId) return
    setBusyCard(card.id)
    try {
      await run(`/api/c/${card.requestId}/build`, {}, need === "retry" ? "The factory is trying again." : "The build has started.")
    } finally {
      setBusyCard("")
    }
  }

  const dnd = useBoardDnd({ columns: visible, enabled: data?.canEdit === true, boardRef, onMove: (id, column, before) => void move(id, column, before) })

  const arrows: Record<string, "left" | "right" | "up" | "down"> = { ArrowLeft: "left", ArrowRight: "right", ArrowUp: "up", ArrowDown: "down" }
  /** Arrows walk the board, Shift with left or right moves the card to the next lane, Space picks it up. */
  const onCardKey = (card: BoardCard, e: KeyboardEvent<HTMLElement>) => {
    const step = arrows[e.key]
    if (!step || dnd.drag || e.altKey || e.ctrlKey || e.metaKey) {
      dnd.onCardKeyDown(card, e)
      return
    }
    e.preventDefault()
    if (e.shiftKey) {
      const to = columnOrder[columnOrder.indexOf(card.column) + (step === "left" ? -1 : step === "right" ? 1 : 0)]
      if (data?.canEdit && to && to !== card.column && (step === "left" || step === "right")) {
        void move(card.id, to, "").then(() => focusCard(card.id))
      }
      return
    }
    const next = neighbour(visible, card.id, step)
    if (next) focusCard(next)
  }

  useEffect(() => {
    if (!canCreate) return
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key.toLowerCase() !== "n" || e.metaKey || e.ctrlKey || e.altKey || e.shiftKey || e.repeat || e.defaultPrevented || isTyping(e.target)) return
      if (document.querySelector('[role="dialog"],[role="alertdialog"],[role="menu"],[aria-modal="true"]')) return
      e.preventDefault()
      setCreating(true)
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [canCreate])

  const toggle = async (key: string, on: boolean) => {
    setBusyAutomation(key)
    try {
      const res = await api.post<{ ok: true; automation: BoardAutomation }>(projectApi(project, "board/automations"), { key, enabled: on ? "1" : "0" })
      board.setData((d) => (d ? { ...d, columns: d.columns.map((c) => ({ ...c, automations: c.automations.map((a) => (a.key === key ? res.automation : a)) })) } : d))
      if (key === "listen") await board.load()
    } catch (err) {
      toast.error(err instanceof ApiError ? err.message : "The automation was not changed. Try again.")
    } finally {
      setBusyAutomation("")
    }
  }

  const syncNow = async () => {
    const result = await board.sync()
    if (!result) {
      toast.error("The board could not sync. Try again.")
      return
    }
    if (result.skipped) return
    for (const w of result.warnings) toast.error(w)
    if (result.warnings.length > 0) return
    const changed = result.imported + result.updated + result.pushed + result.moved
    toast.success(changed > 0 ? `Synced: ${result.imported} imported, ${result.updated} updated, ${result.pushed} sent to GitHub.` : "Already up to date.")
  }

  const setIssue = (id: string | null) => {
    const next = new URLSearchParams(params)
    if (id) next.set("issue", id)
    else next.delete("issue")
    setParams(next, { replace: true })
  }

  const knownLabels = data?.labels ?? []
  const assignees = data?.assignees ?? []
  const furthest = dnd.shown.reduce((at, c, i) => (c.cards.length > 0 ? i : at), -1)
  const draggingId = dnd.drag?.drop.id
  const dragMode = dnd.drag?.mode

  const client = view === "client"
  const openCard = openId ? (data?.columns.flatMap((c) => c.cards).find((c) => c.id === openId) ?? null) : null

  return (
    <PageBody>
      <Loaded page={{ data, error: board.error, loading: data === null && board.error === null, refetch: () => void board.load() }} skeleton={<PageSkeleton rows={2} />}>
        {(d) => (
          <ProjectPageFrame
            project={project}
            title="Board"
            actions={
              <>
                {!client && (
                  <Button type="button" variant="outline" size="sm" onClick={() => setSettings(true)}>
                    <GearSix aria-hidden /> Settings
                  </Button>
                )}
                {canCreate && (
                  <Button type="button" size="sm" onClick={() => setCreating(true)} aria-keyshortcuts="N">
                    <Plus weight="bold" aria-hidden /> New ticket
                  </Button>
                )}
              </>
            }
          >
            {!client && <BoardRepository repository={d.repository} url={d.repositoryUrl} />}
            <BoardToolbar
              view={view}
              live={board.live}
              filters={filters}
              onChange={setFilters}
              labels={knownLabels}
              assignees={assignees}
              counts={counts}
              lastSyncedAt={d.sync.lastSyncedAt}
              syncError={d.sync.error}
              retryAfter={d.sync.retryAfter}
              warnings={board.lastSync.warnings}
              failure={board.lastSync.failure}
              syncing={board.syncing}
              showSync={d.repository !== ""}
              onSync={() => void syncNow()}
            />
            <p id="board-drag-help" className="sr-only">
              {d.canEdit
                ? "Arrow keys move between cards and lanes. Press Enter to open a card, Shift with the left or right arrow to move it to the next lane, or Space to pick it up, move it with the arrow keys, and Space again to drop it. Escape cancels."
                : "Arrow keys move between cards and lanes. Press Enter to open a card."}
              {canCreate ? " Press N for a new ticket." : ""}
            </p>
            <div aria-live="assertive" className="sr-only">
              {dnd.announcement}
            </div>
            {d.canEdit && !startGate.allowed && <ConnectGate reason={startGate.reason ?? "Connect agy or omp under Your connections to start a conversation."} action="Connect an AI" className="mb-3" />}
            <div
              ref={boardRef}
              className="grid auto-cols-[minmax(17rem,82%)] snap-x snap-mandatory scroll-px-1 grid-flow-col gap-3 overflow-x-auto pr-3 pb-4 sm:auto-cols-[minmax(17rem,46%)] @4xl/main:snap-none @4xl/main:auto-cols-auto @4xl/main:grid-flow-row @4xl/main:grid-cols-4 @4xl/main:overflow-visible"
            >
              {dnd.shown.map((c, index) => (
                <BoardColumnView
                  key={c.id}
                  column={c}
                  index={index}
                  furthest={furthest}
                  last={index === dnd.shown.length - 1}
                  detailed={detailed}
                  view={view}
                  assignees={assignees}
                  canEdit={d.canEdit}
                  canCreate={canCreate}
                  filtered={filtered}
                  githubUnread={githubUnreadable(board.lastSync.warnings)}
                  busyAutomation={busyAutomation}
                  busyCard={busyCard}
                  modeOf={(id) => (id !== draggingId ? "idle" : dragMode === "pointer" ? "placeholder" : "lifted")}
                  onOpen={(card) => setIssue(card.id)}
                  onStart={(card) => void start(card)}
                  onAct={(card, need) => void act(card, need)}
                  onReady={(card, ready) => void markReady(card, ready)}
                  onCreate={() => setCreating(true)}
                  onSettings={() => setSettings(true)}
                  onToggle={(key, on) => void toggle(key, on)}
                  onPointerDown={dnd.onCardPointerDown}
                  onKeyDown={onCardKey}
                  consumeClick={dnd.consumeClick}
                />
              ))}
            </div>
            {dnd.drag?.ghost && createPortal(
              <ul className="pointer-events-none fixed top-0 left-0 z-50 rotate-1" style={{ width: dnd.drag.ghost.width, transform: `translate(${dnd.drag.ghost.x - dnd.drag.ghost.offsetX}px, ${dnd.drag.ghost.y - dnd.drag.ghost.offsetY}px)` }}>
                <KanbanCard
                  card={dnd.drag.ghost.card}
                  assignees={assignees}
                  view={view}
                  mode="lifted"
                  draggable={false}
                  canEdit={false}
                  detailed={detailed}
                  onOpen={() => undefined}
                  onStart={() => undefined}
                  onAct={() => undefined}
                  onReady={() => undefined}
                  onPointerDown={() => undefined}
                  onKeyDown={() => undefined}
                  consumeClick={() => false}
                />
              </ul>,
              document.body,
            )}
            <TicketDialog
              open={creating}
              onOpenChange={setCreating}
              project={project}
              repository={d.repository}
              view={view}
              assignees={assignees}
              knownLabels={knownLabels}
              onCreated={(result) => {
                announce(result)
                toast.success(
                  client
                    ? `Ticket #${result.issue.number} sent. The team will pick it up.`
                    : result.issue.github
                      ? `Created #${result.issue.number} and GitHub issue #${result.issue.github.number}.`
                      : `Created #${result.issue.number}.`,
                )
                void board.load()
              }}
            />
            {!client && (
              <BoardSettings
                open={settings}
                onOpenChange={setSettings}
                page={d}
                busyKey={busyAutomation}
                syncing={board.syncing}
                warnings={board.lastSync.warnings}
                failure={board.lastSync.failure}
                onToggle={(key, on) => void toggle(key, on)}
                onSync={() => void syncNow()}
              />
            )}
            <TicketSheet
              project={project}
              issueId={openId}
              summary={openCard}
              view={view}
              detailed={detailed}
              assignees={assignees}
              knownLabels={knownLabels}
              canEdit={d.canEdit}
              canCreate={canCreate}
              repository={d.repository}
              onStart={(card) => void start(card)}
              onClose={() => setIssue(null)}
              onChanged={(result) => {
                if (result) announce(result)
                void board.load()
              }}
            />
          </ProjectPageFrame>
        )}
      </Loaded>
    </PageBody>
  )
}
