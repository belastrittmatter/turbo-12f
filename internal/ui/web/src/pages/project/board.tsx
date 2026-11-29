import { GearSix, Plus } from "@phosphor-icons/react"
import { useMemo, useRef, useState } from "react"
import { useSearchParams } from "react-router"

import { api, ApiError } from "@/api/client"
import type { BoardAutomation, BoardColumnId } from "@/api/types"
import { BoardCardItem } from "@/components/board/board-card"
import { BoardColumnView } from "@/components/board/board-column"
import { BoardSettings } from "@/components/board/board-settings"
import { BoardToolbar } from "@/components/board/board-toolbar"
import { CreateIssueDialog } from "@/components/board/create-issue-dialog"
import { IssueDrawer } from "@/components/board/issue-drawer"
import { useBoardDnd } from "@/components/board/use-board-dnd"
import { Button } from "@/components/optics/button"
import { toast } from "@/components/optics/sonner"
import { Loaded, PageBody, PageSkeleton } from "@/components/page"
import { ViewSwitch, useDetailed } from "@/components/view-switch"
import { applyMove, filterColumns, noFilters, type BoardFilters, type BoardMutation, type BoardScope } from "@/lib/board"
import { useBoard } from "@/lib/use-board"
import { ProjectPageFrame, projectApi, useProjectName } from "@/pages/project/shared"

function announce(result: BoardMutation) {
  for (const note of result.notes) toast.success(note)
  for (const warning of result.warnings) toast.error(warning)
}

export function ProjectBoardPage() {
  const project = useProjectName()
  const board = useBoard(project)
  const [params, setParams] = useSearchParams()
  const [filters, setFilters] = useState<BoardFilters>(noFilters)
  const [creating, setCreating] = useState(false)
  const [settings, setSettings] = useState(false)
  const [busyAutomation, setBusyAutomation] = useState("")
  const boardRef = useRef<HTMLDivElement>(null)
  const openId = params.get("issue")
  const detailed = useDetailed()

  const data = board.data
  const viewer = data?.viewer ?? ""
  const visible = useMemo(() => (data ? filterColumns(data.columns, filters, viewer) : []), [data, filters, viewer])
  const filtered = filters.query.trim() !== "" || filters.scope !== "all" || filters.labels.length > 0 || filters.assignee !== "" || filters.minConfidence > 0

  const counts = useMemo<Record<BoardScope, number>>(() => {
    const cards = data?.columns.flatMap((c) => c.cards) ?? []
    return { all: cards.length, mine: cards.filter((c) => c.assignee === viewer).length, unassigned: cards.filter((c) => c.assignee === "").length }
  }, [data, viewer])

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

  const dnd = useBoardDnd({ columns: visible, enabled: data?.canEdit === true, boardRef, onMove: (id, column, before) => void move(id, column, before) })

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
    const changed = result.imported + result.updated + result.pushed + result.moved
    if (result.skipped) return
    toast.success(changed > 0 ? `Synced: ${result.imported} imported, ${result.updated} updated, ${result.pushed} sent to GitHub.` : "Already up to date.")
    for (const w of result.warnings) toast.error(w)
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

  return (
    <PageBody>
      <Loaded page={{ data, error: board.error, loading: data === null && board.error === null, refetch: () => void board.load() }} skeleton={<PageSkeleton rows={2} />}>
        {(d) => (
          <ProjectPageFrame
            project={project}
            title="Board"
            description="Issues move from Backlog to Done as the factory plans, builds and checks them."
            actions={
              <>
                <Button type="button" variant="outline" size="sm" onClick={() => setSettings(true)}>
                  <GearSix aria-hidden /> Settings
                </Button>
                {d.canEdit && (
                  <Button type="button" size="sm" onClick={() => setCreating(true)}>
                    <Plus weight="bold" aria-hidden /> New issue
                  </Button>
                )}
                <ViewSwitch className="max-sm:order-first max-sm:w-full" />
              </>
            }
          >
            <BoardToolbar
              filters={filters}
              onChange={setFilters}
              labels={knownLabels}
              assignees={assignees}
              counts={counts}
              lastSyncedAt={d.sync.lastSyncedAt}
              syncError={d.sync.error}
              retryAfter={d.sync.retryAfter}
              syncing={board.syncing}
              showSync={d.repository !== ""}
              onSync={() => void syncNow()}
            />
            <p id="board-drag-help" className="sr-only">
              Press Space on a card to pick it up, use the arrow keys to move it between and within columns, press Space to drop it, or Escape to cancel. Press Enter to open it.
            </p>
            <div aria-live="assertive" className="sr-only">
              {dnd.announcement}
            </div>
            <div
              ref={boardRef}
              className="grid auto-cols-[minmax(17rem,82%)] grid-flow-col gap-3 overflow-x-auto pr-3 pb-4 sm:auto-cols-[minmax(17rem,46%)] lg:auto-cols-auto lg:grid-flow-row lg:grid-cols-4 lg:overflow-visible"
            >
              {dnd.shown.map((c, index) => (
                <BoardColumnView
                  key={c.id}
                  column={c}
                  index={index}
                  furthest={furthest}
                  last={index === dnd.shown.length - 1}
                  detailed={detailed}
                  assignees={assignees}
                  canEdit={d.canEdit}
                  filtered={filtered}
                  busyAutomation={busyAutomation}
                  modeOf={(id) => (id !== draggingId ? "idle" : dragMode === "pointer" ? "placeholder" : "lifted")}
                  onOpen={(card) => setIssue(card.id)}
                  onCreate={() => setCreating(true)}
                  onSettings={() => setSettings(true)}
                  onToggle={(key, on) => void toggle(key, on)}
                  onPointerDown={dnd.onCardPointerDown}
                  onKeyDown={dnd.onCardKeyDown}
                  consumeClick={dnd.consumeClick}
                />
              ))}
            </div>
            {dnd.drag?.ghost && (
              <ul className="pointer-events-none fixed top-0 left-0 z-50 rotate-1" style={{ width: dnd.drag.ghost.width, transform: `translate(${dnd.drag.ghost.x - dnd.drag.ghost.offsetX}px, ${dnd.drag.ghost.y - dnd.drag.ghost.offsetY}px)` }}>
                <BoardCardItem card={dnd.drag.ghost.card} assignees={assignees} mode="lifted" draggable={false} detailed={detailed} onOpen={() => undefined} onPointerDown={() => undefined} onKeyDown={() => undefined} consumeClick={() => false} />
              </ul>
            )}
            <CreateIssueDialog
              open={creating}
              onOpenChange={setCreating}
              project={project}
              repository={d.repository}
              assignees={assignees}
              knownLabels={knownLabels}
              onCreated={(result) => {
                announce(result)
                toast.success(result.issue.github ? `Created #${result.issue.number} and GitHub issue #${result.issue.github.number}.` : `Created #${result.issue.number}.`)
                void board.load()
              }}
            />
            <BoardSettings open={settings} onOpenChange={setSettings} page={d} busyKey={busyAutomation} syncing={board.syncing} onToggle={(key, on) => void toggle(key, on)} onSync={() => void syncNow()} />
            <IssueDrawer
              project={project}
              issueId={openId}
              assignees={assignees}
              knownLabels={knownLabels}
              canEdit={d.canEdit}
              repository={d.repository}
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
