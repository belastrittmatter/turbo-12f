import { ArrowsInSimple, ArrowsOutSimple, Crosshair, FrameCorners, Minus, Plus } from "@phosphor-icons/react"
import { memo, useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { createPortal } from "react-dom"

import type { FlowGraphPage, NodeStatus } from "@/api/types"
import { DiagramInspector, NodeGlyph, statusMeta, type ResolvedSelection, type SelectedNode } from "@/components/diagram-inspector"
import { cellSentence } from "@/components/lane-grid"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Skeleton } from "@/components/optics/skeleton"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { CellIcon, StateChip, toneClasses } from "@/components/status"
import { useModalFocus, wrapTab } from "@/lib/modal-focus"
import { FLOW_LAYOUT, computeFocusBox, layoutFlowGraph, type DisplayStep, type EdgeKind, type LayoutResult } from "@/lib/flow-layout"
import { formatAgo, formatDuration } from "@/lib/format"
import { ownerOf, ownerOrder, owners, type Owner } from "@/lib/owners"
import { stepInfo } from "@/lib/steps"
import { useDiagramCamera } from "@/lib/use-diagram-camera"
import { useFlowStream, type StreamConnection } from "@/lib/use-flow-stream"
import { cn } from "@/lib/utils"

const edgeStroke: Record<NodeStatus, string> = {
  done: "stroke-success/70",
  running: "stroke-info",
  "sent-back": "stroke-warning",
  parked: "stroke-warning/80",
  stopped: "stroke-danger",
  pending: "stroke-border",
}

const markerIdByStatus: Record<NodeStatus, string> = {
  done: "flow-arrow-done",
  running: "flow-arrow-running",
  "sent-back": "flow-arrow-warn",
  parked: "flow-arrow-warn",
  stopped: "flow-arrow-danger",
  pending: "flow-arrow-muted",
}

function connectionPill(connection: StreamConnection, data: FlowGraphPage | null, updatedAt: number | null, now: number): { label: string; dot: string; chip: string } {
  if (data?.stopped) return { label: "Stopped", dot: toneClasses.danger.dot, chip: toneClasses.danger.chip }
  if (data?.paused) return { label: "Paused", dot: toneClasses.warn.dot, chip: toneClasses.warn.chip }
  if (connection === "live") return { label: "Live", dot: toneClasses.success.dot, chip: toneClasses.success.chip }
  if (updatedAt === null) return { label: "Connecting", dot: toneClasses.neutral.dot, chip: toneClasses.neutral.chip }
  return { label: `Updated ${formatAgo(updatedAt / 1000, now / 1000)}`, dot: toneClasses.neutral.dot, chip: toneClasses.neutral.chip }
}

function edgeDash(kind: EdgeKind): string | undefined {
  if (kind === "dependency" || kind === "split") return "5 4"
  return undefined
}

/** The fullscreen pipeline is a dialog: the rest of the page is out of reach, Tab stays inside and focus starts on Exit. */
function FullscreenFrame({ title, subtitle, onExit, children }: { title: string; subtitle: string; onExit: () => void; children: ReactNode }) {
  const root = useRef<HTMLDivElement>(null)
  const exit = useRef<HTMLButtonElement>(null)
  useModalFocus(root, exit)
  return createPortal(
    <div
      ref={root}
      role="dialog"
      aria-modal="true"
      aria-label="Live pipeline"
      onKeyDown={(e) => {
        if (e.key === "Tab" && wrapTab(e.currentTarget, e.shiftKey, document.activeElement)) e.preventDefault()
      }}
      className="bg-background fixed inset-0 z-40 flex flex-col gap-3 p-4"
    >
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0">
          <h2 className="truncate text-base font-medium">{title}</h2>
          <p className="text-muted-foreground truncate text-xs">{subtitle}</p>
        </div>
        <Button ref={exit} type="button" variant="outline" size="sm" onClick={onExit}>
          <ArrowsInSimple aria-hidden /> Exit fullscreen
        </Button>
      </div>
      {children}
    </div>,
    document.body,
  )
}

export function FactoryDiagram({
  id,
  detailed,
  variant = "full",
  onSeqAdvance,
  refreshKey,
}: {
  id: string
  detailed: boolean
  variant?: "full" | "preview"
  onSeqAdvance?: () => void
  /** Change it when the page learns that work started or stopped: the map reads again at once instead of waiting for a poll that only runs while it works. */
  refreshKey?: string | number
}) {
  const mode = variant === "preview" ? "simple" : detailed ? "detailed" : "simple"
  const { data, error, loading, connection, updatedAt, refetch } = useFlowStream(id, mode === "detailed", onSeqAdvance, refreshKey)
  const layout = useMemo(() => (data ? layoutFlowGraph(data, mode) : null), [data, mode])
  const flowSteps = data?.steps
  const team = useMemo(() => ownerOrder.filter((o) => flowSteps?.some((s) => ownerOf(s).id === o)).map((o) => owners[o]), [flowSteps])
  const focus = useMemo(() => (layout ? computeFocusBox(layout, mode) : null), [layout, mode])

  const viewportRef = useRef<HTMLDivElement>(null)
  const [fullscreen, setFullscreen] = useState(false)
  const fullscreenToggle = useRef<HTMLButtonElement>(null)
  const wasFullscreen = useRef(false)
  const [selected, setSelected] = useState<SelectedNode>(null)

  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (connection === "live") return
    const timer = setInterval(() => setNow(Date.now()), 15000)
    return () => clearInterval(timer)
  }, [connection])

  const camera = useDiagramCamera({ id, mode, fullscreen, layout, focus, viewportRef })

  useEffect(() => {
    if (wasFullscreen.current && !fullscreen) fullscreenToggle.current?.focus()
    wasFullscreen.current = fullscreen
  }, [fullscreen])

  useEffect(() => {
    if (!fullscreen) return
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !selected && !e.defaultPrevented) {
        setFullscreen(false)
      }
    }
    window.addEventListener("keydown", onKeyDown)
    return () => window.removeEventListener("keydown", onKeyDown)
  }, [fullscreen, selected])

  const resolvedSelection = useMemo((): ResolvedSelection => {
    if (!selected || !layout) return null
    if (selected.kind === "stage") {
      const hit = layout.stages.find((s) => s.stage.id === selected.id)
      return hit ? { kind: "stage", stage: hit.stage } : null
    }
    const lane = layout.lanes.find((l) => l.lane.id === selected.laneId)
    const step = lane?.steps.find((s) => s.key === selected.stepKey)
    return lane && step ? { kind: "step", lane, step } : null
  }, [layout, selected])

  if (loading) {
    return <Skeleton className={cn("w-full rounded-xl", variant === "preview" ? "h-64" : "h-[30rem]")} aria-label="Loading live pipeline" />
  }

  if (error && !layout) {
    return (
      <div className="bg-muted/30 flex h-56 flex-col items-center justify-center gap-3 rounded-xl border p-6 text-center">
        <p className="text-muted-foreground text-sm">{error}</p>
        <Button variant="outline" size="sm" onClick={refetch}>
          Retry
        </Button>
      </div>
    )
  }

  if (!layout) return null

  const pill = connectionPill(connection, data, updatedAt, now)
  const compact = variant === "preview" && !fullscreen

  const canvas = (
    <div
      ref={viewportRef}
      role="region"
      aria-label="Live factory pipeline diagram"
      onPointerDown={camera.onPointerDown}
      onPointerMove={camera.onPointerMove}
      onPointerUp={camera.endDrag}
      onPointerCancel={camera.endDrag}
      onClickCapture={(e) => {
        if (camera.consumeSuppressedClick()) {
          e.stopPropagation()
          e.preventDefault()
        }
      }}
      className={cn(
        "flow-grid bg-background/80 relative overflow-hidden rounded-xl border select-none touch-none",
        camera.dragging ? "cursor-grabbing" : "cursor-grab",
        fullscreen ? "min-h-0 flex-1" : compact ? "h-64 min-h-56 w-full" : "h-[32rem] min-h-[26rem] w-full",
      )}
    >
      <div data-flow-toolbar className="absolute top-3 left-3 z-10 flex items-center gap-2">
        <span className={cn("inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium", pill.chip)}>
          <span aria-hidden className={cn("size-2 rounded-full", pill.dot)} />
          {pill.label}
        </span>
      </div>

      <div
        data-flow-toolbar
        className="bg-background/90 absolute top-3 right-3 z-10 flex items-center gap-1 rounded-lg border p-1 shadow-xs"
      >
        {!compact && (
          <>
            <Button type="button" variant="ghost" size="icon-sm" aria-label="Zoom out" onClick={() => camera.zoomBy(0.85)}>
              <Minus aria-hidden />
            </Button>
            <span className="text-muted-foreground min-w-11 text-center text-xs font-medium tabular-nums">
              {Math.round(camera.transform.scale * 100)}%
            </span>
            <Button type="button" variant="ghost" size="icon-sm" aria-label="Zoom in" onClick={() => camera.zoomBy(1.18)}>
              <Plus aria-hidden />
            </Button>
          </>
        )}
        {focus && focus.kind !== "all" && (
          <Button
            type="button"
            variant={!camera.isManual ? "secondary" : "ghost"}
            size="sm"
            onClick={camera.focusOnWork}
            aria-label="Focus active"
          >
            <Crosshair aria-hidden />
            <span className="hidden sm:inline">Focus</span>
          </Button>
        )}
        <Button type="button" variant="ghost" size="sm" onClick={camera.fitToView} aria-label="Fit diagram">
          <FrameCorners aria-hidden />
          <span className="hidden sm:inline">Fit</span>
        </Button>
        {!fullscreen && (
          <Button ref={fullscreenToggle} type="button" variant="ghost" size="sm" aria-label="Fullscreen" onClick={() => setFullscreen(true)}>
            <ArrowsOutSimple aria-hidden />
            <span className="hidden sm:inline">Fullscreen</span>
          </Button>
        )}
      </div>

      <div
        className={cn(
          "absolute top-0 left-0 will-change-transform",
          !camera.dragging && "transition-transform duration-300 ease-out motion-reduce:transition-none",
        )}
        style={{
          width: layout.width,
          height: layout.height,
          transform: `translate(${camera.transform.x}px, ${camera.transform.y}px) scale(${camera.transform.scale})`,
          transformOrigin: "0 0",
        }}
      >
        <DiagramScene layout={layout} selected={selected} onSelect={setSelected} />
      </div>

      <div
        data-flow-toolbar
        className="bg-background/85 text-muted-foreground pointer-events-none absolute bottom-3 left-3 z-10 hidden max-w-[calc(100%-1.5rem)] flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border px-2.5 py-1.5 text-[0.6875rem] sm:flex"
      >
        {team.map((o) => (
          <span key={o.id} className="inline-flex items-center gap-1">
            <span aria-hidden className={cn("size-2 rounded-[2px]", o.bg)} /> {o.name}
          </span>
        ))}
        {!compact && (
          <>
            <span aria-hidden className="bg-border h-3 w-px" />
            <span className="inline-flex items-center gap-1">
              <span aria-hidden className={cn("size-2 rounded-full", toneClasses.success.dot)} /> Done
            </span>
            <span className="inline-flex items-center gap-1">
              <span aria-hidden className={cn("size-2 rounded-full", toneClasses.info.dot)} /> Working
            </span>
            <span className="inline-flex items-center gap-1">
              <span aria-hidden className={cn("size-2 rounded-full", toneClasses.warn.dot)} /> Needs you / Sent back
            </span>
            <span className="inline-flex items-center gap-1">
              <span aria-hidden className={cn("size-2 rounded-full", toneClasses.danger.dot)} /> Stopped
            </span>
            <span className="opacity-75">{fullscreen ? "Drag to pan · Scroll to zoom" : "Drag to pan · Ctrl+scroll to zoom"}</span>
          </>
        )}
      </div>
    </div>
  )

  const drawer = (
    <DiagramInspector id={id} detailed={detailed} open={selected !== null} selection={resolvedSelection} onClose={() => setSelected(null)} />
  )

  if (fullscreen) {
    return (
      <FullscreenFrame title="Live pipeline" subtitle={data?.title || id} onExit={() => setFullscreen(false)}>
        {canvas}
        {drawer}
      </FullscreenFrame>
    )
  }

  return (
    <>
      {canvas}
      {drawer}
    </>
  )
}

/** How long a running step has been going, read when its tooltip opens. */
function RunningFor({ started }: { started: number }) {
  const [now] = useState(() => Date.now())
  if (started <= 0) return null
  return <> · for {formatDuration(Math.max(0, now / 1000 - started))}</>
}

/** "Build: done after 3 attempts, sent back twice by Tests", as Parts by step says it; a step waiting on a person has no cell there, so it says what it waits for. */
function stepSentence(st: DisplayStep): string {
  if (st.status === "parked") return `${st.label}: waiting for your OK`
  return cellSentence(st.key, st.cell, { attempts: st.attempts, sentBack: st.sentBack, sentBackBy: st.sentBackBy })
}

const frameLook: Record<NodeStatus, string> = {
  pending: "opacity-30",
  done: "opacity-60",
  "sent-back": "opacity-60",
  parked: "opacity-60",
  running: "border-2",
  stopped: "",
}

/** The node's outline: 1px in its owner's colour, faint while the step is done or waiting, 2px at full strength while an agent works on it. Red only for a stopped step. */
function NodeFrame({ owner, status }: { owner: Owner; status: NodeStatus }) {
  return <span aria-hidden className={cn("pointer-events-none absolute inset-0 rounded-[inherit] border", status === "stopped" ? "border-danger" : owner.border, frameLook[status])} />
}

/** One step of a part: the state icon Parts by step draws inside a frame in its owner's colour, its name under it. The tooltip says the rest. */
function StepBlock({ st, selected, onSelect }: { st: DisplayStep; selected: boolean; onSelect: () => void }) {
  const owner = owners[st.owner]
  const sentence = stepSentence(st)
  const { GLYPH_W } = FLOW_LAYOUT.simple
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            type="button"
            aria-label={sentence}
            onClick={onSelect}
            style={{ left: st.x, top: st.y, width: st.width, height: st.height }}
            className="focus-visible:ring-ring/50 absolute flex flex-col items-center gap-1 rounded-md outline-none focus-visible:ring-2"
          />
        }
      >
        <span className={cn("relative rounded-lg", selected && "ring-ring ring-2")} style={{ width: GLYPH_W, height: GLYPH_W }}>
          <span className={cn("grid size-full place-items-center rounded-lg p-[2px]", st.cue)}>
            <span className="bg-card relative grid size-full place-items-center rounded-md">
              <NodeFrame owner={owner} status={st.status} />
              <CellIcon cell={st.cell} />
            </span>
          </span>
          {st.attempts > 1 && (
            <span aria-hidden className={cn("bg-card absolute -top-1 -right-1.5 rounded px-0.5 text-[0.625rem] leading-tight font-medium tabular-nums", st.sentBack > 0 ? "text-warning" : "text-muted-foreground")}>
              ×{st.attempts}
            </span>
          )}
        </span>
        <span aria-hidden className={cn("w-full truncate text-center text-[0.625rem] leading-none", st.status === "running" ? "text-foreground font-medium" : "text-muted-foreground")}>
          {st.label}
        </span>
      </TooltipTrigger>
      <TooltipContent className="max-w-64 text-pretty">
        {sentence}
        <span className="block opacity-80">
          {owner.name}
          {st.status === "running" && <RunningFor started={st.started} />}
        </span>
      </TooltipContent>
    </Tooltip>
  )
}

/** The nodes and edges. Memoized so that panning (a new camera transform every pointer move) moves the wrapper only and never re-renders them. */
const DiagramScene = memo(function DiagramScene({ layout, selected, onSelect }: { layout: LayoutResult; selected: SelectedNode; onSelect: (next: SelectedNode) => void }) {
  return (
    <>
        {layout.lanes.map((pl) => (
          <div
            key={pl.lane.id}
            style={{ left: pl.x, top: pl.y, width: pl.width, height: pl.height }}
            className={cn(
              "bg-card/80 absolute rounded-xl border shadow-xs",
              pl.isSplit && "border-dashed opacity-85",
            )}
          >
            <div className="flex h-[42px] items-center justify-between gap-2 border-b px-3">
              <div className="flex min-w-0 items-center gap-2">
                <span className="font-mono text-xs font-medium text-muted-foreground">{pl.lane.id}</span>
                <span className="truncate text-sm font-medium" title={pl.lane.title}>
                  {pl.lane.title}
                </span>
                {pl.lane.type && (
                  <Badge variant="outline" className="h-4 px-1.5 text-[0.625rem] capitalize">
                    {pl.lane.type}
                  </Badge>
                )}
              </div>
              <div className="flex shrink-0 items-center gap-1.5">
                {pl.isSplit ? (
                  <Badge variant="secondary" className="h-5 px-2 text-[0.6875rem]">
                    Split
                  </Badge>
                ) : (
                  <StateChip state={pl.lane.state} className="px-2 py-0 text-[0.6875rem]" />
                )}
              </div>
            </div>
          </div>
        ))}

        <svg
          width={layout.width}
          height={layout.height}
          className="pointer-events-none absolute top-0 left-0 overflow-visible"
          aria-hidden="true"
        >
          <defs>
            {[
              { id: "flow-arrow-muted", cls: "fill-border" },
              { id: "flow-arrow-done", cls: "fill-success/80" },
              { id: "flow-arrow-running", cls: "fill-info" },
              { id: "flow-arrow-warn", cls: "fill-warning" },
              { id: "flow-arrow-danger", cls: "fill-danger" },
            ].map((m) => (
              <marker
                key={m.id}
                id={m.id}
                viewBox="0 0 10 10"
                refX="8"
                refY="5"
                markerWidth="6"
                markerHeight="6"
                orient="auto-start-reverse"
              >
                <path d="M 0 1.5 L 9 5 L 0 8.5 z" className={m.cls} />
              </marker>
            ))}
          </defs>
          {layout.edges.map((edge) => (
            <path
              key={edge.id}
              d={edge.path}
              fill="none"
              strokeWidth={edge.kind === "rework" ? 1.75 : 1.5}
              strokeDasharray={edgeDash(edge.kind)}
              markerEnd={`url(#${markerIdByStatus[edge.status]})`}
              className={cn(edgeStroke[edge.status], edge.status === "running" && "flow-edge-active")}
            />
          ))}
        </svg>

        {layout.edges.map((edge) =>
          edge.label && edge.labelX !== undefined && edge.labelY !== undefined ? (
            <span
              key={`${edge.id}:label`}
              style={{ left: edge.labelX, top: edge.labelY }}
              className="bg-background/95 pointer-events-none absolute -translate-x-1/2 -translate-y-1/2 rounded-full border border-warning/40 px-1.5 py-0.5 text-[0.625rem] font-medium whitespace-nowrap text-warning shadow-xs dark:text-warning"
            >
              {edge.label}
            </span>
          ) : null,
        )}

        {layout.stages.map((ps) => {
          const s = ps.stage
          const info = stepInfo(s.role || s.id)
          const meta = statusMeta[s.status]
          const isSel = selected?.kind === "stage" && selected.id === s.id
          return (
            <button
              key={`${ps.zone}:${s.id}`}
              type="button"
              onClick={() => onSelect({ kind: "stage", id: s.id })}
              style={{ left: ps.x, top: ps.y, width: ps.width, height: ps.height }}
              className={cn(
                "bg-card hover:bg-accent/60 focus-visible:ring-ring/50 absolute flex flex-col justify-between rounded-xl px-3 py-2 text-left shadow-xs outline-none transition-colors focus-visible:ring-2",
                s.status === "running" && "shadow-sm",
                isSel && "ring-ring ring-2",
              )}
            >
              <NodeFrame owner={ownerOf(s.role || s.id)} status={s.status} />
              <div className="flex items-center justify-between gap-1.5">
                <span className="flex min-w-0 items-center gap-1.5 text-xs font-medium">
                  <info.icon className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
                  <span className="truncate">{s.label}</span>
                </span>
                <NodeGlyph status={s.status} />
              </div>
              <div className="flex items-center justify-between gap-1.5 text-[0.6875rem]">
                <span className="text-muted-foreground truncate">{s.detail || meta.label}</span>
                {s.seconds > 0 && <span className="text-muted-foreground shrink-0 tabular-nums">{formatDuration(s.seconds)}</span>}
              </div>
            </button>
          )
        })}

        {layout.lanes.flatMap((pl) =>
          pl.steps.map((st) => {
            const isSel = selected?.kind === "step" && selected.laneId === pl.lane.id && selected.stepKey === st.key
            const select = () => onSelect({ kind: "step", laneId: pl.lane.id, stepKey: st.key })
            if (layout.mode === "simple") return <StepBlock key={`${pl.lane.id}:${st.key}`} st={st} selected={isSel} onSelect={select} />
            const info = stepInfo(st.key)
            const meta = statusMeta[st.status]
            return (
              <button
                key={`${pl.lane.id}:${st.key}`}
                type="button"
                onClick={select}
                style={{ left: st.x, top: st.y, width: st.width, height: st.height }}
                className={cn(
                  "bg-background hover:bg-accent/60 focus-visible:ring-ring/50 absolute flex flex-col justify-between rounded-lg px-2.5 py-2 text-left outline-none transition-colors focus-visible:ring-2",
                  st.status === "running" && "shadow-sm",
                  isSel && "ring-ring ring-2",
                )}
              >
                <NodeFrame owner={owners[st.owner]} status={st.status} />
                <div className="flex items-center justify-between gap-1">
                  <span className="flex min-w-0 items-center gap-1 text-xs font-medium">
                    <info.icon className="text-muted-foreground size-3.5 shrink-0" aria-hidden />
                    <span className="truncate">{st.label}</span>
                  </span>
                  <NodeGlyph status={st.status} className="size-3.5" />
                </div>
                <div className="flex items-center justify-between gap-1 text-[0.6875rem]">
                  <span className="text-muted-foreground truncate">{st.detail}</span>
                  {st.findingCount > 0 ? (
                    <Badge variant="outline" className="h-4 px-1 text-[0.625rem] tabular-nums">
                      {st.findingCount}
                    </Badge>
                  ) : st.seconds > 0 ? (
                    <span className="text-muted-foreground shrink-0 tabular-nums">{formatDuration(st.seconds)}</span>
                  ) : null}
                </div>
              </button>
            )
          }),
        )}
    </>
  )
})
