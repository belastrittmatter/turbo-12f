import { ArrowLeft, ArrowRight, ArrowsHorizontal, MagnifyingGlassMinus, MagnifyingGlassPlus, MapPin, X } from "@phosphor-icons/react"
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from "react"
import { createPortal } from "react-dom"

import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { isTyping, useModalFocus, wrapTab } from "@/lib/modal-focus"
import { cn } from "@/lib/utils"
import { Layer, Pane, PaneLabel, PinMarkers, type Gesture } from "./compare-pane"
import { evidenceUrl, findingOf, pairAlt, pairKey, pairTitle, type Pair, type Side } from "./pairs"
import { PinPanel, type Draft } from "./pin-panel"
import type { Pin, Pins } from "./pins"
import { useShot } from "./shot"
import { fitView, keepInPane, panBy, percent, toImage, ZOOM_STEP, zoomAt, type Size, type View } from "./view"
import { FindingNote, ViewerShortcuts } from "./viewer-shortcuts"

type Mode = "before" | "after" | "side" | "slide"
const modes: { value: Mode; label: string }[] = [
  { value: "before", label: "Before" },
  { value: "after", label: "After" },
  { value: "side", label: "Side by side" },
  { value: "slide", label: "Slider" },
]

const PAN_STEP = 48

function useSize(el: HTMLElement | null): Size {
  const [size, setSize] = useState<Size>({ w: 1000, h: 700 })
  useLayoutEffect(() => {
    if (!el || typeof ResizeObserver === "undefined") return
    const measure = () => setSize({ w: el.clientWidth, h: el.clientHeight })
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [el])
  return size
}

type Placed = Draft & { key: string }

/**
 * The before and after of one screen, nearly full screen. Both screenshots share one view, so panning or zooming one
 * moves the other; comments are pins in the screenshot's own pixels, and ticked ones become an issue in the project.
 */
export function CompareViewer({
  id,
  project,
  pairs,
  index,
  pins,
  onIndex,
  onClose,
}: {
  id: string
  project: string
  pairs: Pair[]
  index: number
  pins: Pins
  onIndex: (i: number) => void
  onClose: () => void
}) {
  const pair = pairs[index]!
  const pk = pairKey(pair)
  const title = pairTitle(pair)
  const finding = findingOf(pair)
  const [mode, setMode] = useState<Mode>("side")
  const [slide, setSlide] = useState(50)
  const [commentMode, setCommentMode] = useState(false)
  const [placed, setPlaced] = useState<Placed | null>(null)
  const [draftNote, setDraftNote] = useState("")
  const [activeId, setActiveId] = useState("")
  const [panelHidden, setPanelHidden] = useState(false)
  const [viewState, setViewState] = useState<{ key: string; view: View | null }>({ key: pk, view: null })
  const [paneEl, setPaneEl] = useState<HTMLDivElement | null>(null)
  const dialog = useRef<HTMLDivElement | null>(null)
  const closeBtn = useRef<HTMLButtonElement | null>(null)
  const stage = useRef<HTMLDivElement | null>(null)

  const box = useSize(paneEl)
  const before = useShot(evidenceUrl(id, pair.before))
  const after = useShot(evidenceUrl(id, pair.after))
  const content: Size = { w: Math.max(before.size?.w ?? 0, after.size?.w ?? 0), h: Math.max(before.size?.h ?? 0, after.size?.h ?? 0) }
  const free = viewState.key === pk ? viewState.view : null
  const view = free ?? fitView(box, content)
  const here = pins.of(pair)
  const draft = placed?.key === pk ? placed : null
  const panelOpen = draft !== null || (!panelHidden && (commentMode || here.length > 0))
  const sliderBroken = mode === "slide" && (before.failed || after.failed)
  const shown: Mode = sliderBroken ? "side" : mode

  const now = useRef({ view, box, content, pk })
  useEffect(() => {
    now.current = { view, box, content, pk }
  })

  /** Moves the shared view. It reads the freshest view, so a burst of wheel events adds up. */
  const update = useCallback((fn: (v: View, n: typeof now.current) => View) => {
    setViewState((prev) => {
      const n = now.current
      const cur = prev.key === n.pk && prev.view ? prev.view : fitView(n.box, n.content)
      return { key: n.pk, view: keepInPane(fn(cur, n), n.box, n.content) }
    })
  }, [])
  const zoomBy = (f: number) => update((v, n) => zoomAt(v, v.s * f, n.box.w / 2, n.box.h / 2))
  const fit = () => setViewState({ key: pk, view: null })
  const actualSize = () => update((v, n) => zoomAt(v, 1, n.box.w / 2, n.box.h / 2))

  const closeDraft = () => {
    setPlaced(null)
    setDraftNote("")
    stage.current?.focus()
  }
  const drop = (side: Side, px: number, py: number) => {
    if (!commentMode) return
    const shot = side === "before" ? before : after
    if (!shot.size) return
    const at = toImage(now.current.view, px, py)
    if (at.x < 0 || at.y < 0 || at.x > shot.size.w || at.y > shot.size.h) return
    setPlaced({ key: pk, side, x: Math.round(at.x), y: Math.round(at.y) })
    setDraftNote("")
    setActiveId("")
    setPanelHidden(false)
  }
  const addDraft = () => {
    if (!draft || !draftNote.trim()) return
    pins.add(pair, { side: draft.side, x: draft.x, y: draft.y, note: draftNote.trim() })
    closeDraft()
  }
  const focusPin = (c: Pin) => {
    setActiveId(c.id)
    setPlaced(null)
    setPanelHidden(false)
    if ((mode === "before" || mode === "after") && mode !== c.side) setMode(c.side)
    update((v, n) => ({ ...v, x: n.box.w / 2 - c.x * v.s, y: n.box.h / 2 - c.y * v.s }))
    requestAnimationFrame(() => document.getElementById(`pin-row-${c.id}`)?.scrollIntoView({ block: "nearest" }))
  }
  const toggleComments = () => {
    setCommentMode((on) => !on)
    setPanelHidden(false)
  }
  const step = (delta: number) => {
    const next = index + delta
    if (next >= 0 && next < pairs.length) onIndex(next)
  }

  const gestureFor = (side: Side | null): Gesture => ({
    pan: (dx, dy) => update((v) => panBy(v, dx, dy)),
    zoom: (factor, cx, cy) => update((v) => zoomAt(v, v.s * factor, cx, cy)),
    click: (px, py, w) => drop(side ?? ((px / w) * 100 < slide ? "before" : "after"), px, py),
  })

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    // Menus and popovers are portaled out of the viewer: their keys are theirs.
    if (e.defaultPrevented || !e.currentTarget.contains(e.target as Node)) return
    if (e.key === "Tab") {
      if (wrapTab(e.currentTarget, e.shiftKey, document.activeElement)) e.preventDefault()
      return
    }
    if (e.key === "Escape") {
      e.stopPropagation()
      e.preventDefault()
      if (draft) closeDraft()
      else if (commentMode) setCommentMode(false)
      else onClose()
      return
    }
    if (e.ctrlKey || e.metaKey || e.altKey || isTyping(e.target)) return
    const far = e.shiftKey ? 4 : 1
    const moves: Record<string, () => void> = {
      "+": () => zoomBy(ZOOM_STEP),
      "=": () => zoomBy(ZOOM_STEP),
      "-": () => zoomBy(1 / ZOOM_STEP),
      _: () => zoomBy(1 / ZOOM_STEP),
      "0": fit,
      "1": actualSize,
      ArrowLeft: () => update((v) => panBy(v, PAN_STEP * far, 0)),
      ArrowRight: () => update((v) => panBy(v, -PAN_STEP * far, 0)),
      ArrowUp: () => update((v) => panBy(v, 0, PAN_STEP * far)),
      ArrowDown: () => update((v) => panBy(v, 0, -PAN_STEP * far)),
      "[": () => step(-1),
      "]": () => step(1),
      c: toggleComments,
      C: toggleComments,
    }
    const move = moves[e.key]
    if (!move) return
    e.preventDefault()
    move()
  }

  useModalFocus(dialog, closeBtn)
  useEffect(() => {
    const prev = document.body.style.overflow
    document.body.style.overflow = "hidden"
    return () => {
      document.body.style.overflow = prev
    }
  }, [])

  const dragSlider = (e: PointerEvent<HTMLElement>) => {
    if (!e.currentTarget.hasPointerCapture(e.pointerId) || !paneEl) return
    const r = paneEl.getBoundingClientRect()
    setSlide(Math.round(Math.min(100, Math.max(0, ((e.clientX - r.left) / r.width) * 100))))
  }
  const sliderKey = (e: KeyboardEvent<HTMLElement>) => {
    const by = e.shiftKey ? 10 : 2
    const next = e.key === "ArrowLeft" ? slide - by : e.key === "ArrowRight" ? slide + by : e.key === "Home" ? 0 : e.key === "End" ? 100 : null
    if (next === null) return
    e.preventDefault()
    setSlide(Math.min(100, Math.max(0, next)))
  }

  const sidePins = (sides: Side[]) => here.filter((c) => sides.includes(c.side))
  const markers = (sides: Side[]) => <PinMarkers pins={sidePins(sides)} view={view} activeId={activeId} draft={draft && sides.includes(draft.side) ? draft : null} onPick={focusPin} />
  const cursor = commentMode ? "crosshair" : "grab"

  const single = (side: Side) => {
    const shot = side === "before" ? before : after
    return (
      <Pane paneRef={setPaneEl} className="flex-1" gesture={gestureFor(side)} cursor={cursor} label={<PaneLabel>{side === "before" ? "Before" : "After"}</PaneLabel>} overlay={markers([side])}>
        <Layer shot={shot} alt={pairAlt(pair, side)} view={view} />
      </Pane>
    )
  }

  return createPortal(
    <div
      ref={dialog}
      role="dialog"
      aria-modal="true"
      aria-label={`Compare before and after: ${title}`}
      aria-keyshortcuts="Escape + - 0 1 ArrowLeft ArrowRight ArrowUp ArrowDown [ ] c"
      onKeyDown={onKeyDown}
      className="bg-background fixed inset-0 z-50 flex flex-col"
    >
      <header className="flex min-h-12 flex-wrap items-center gap-x-3 gap-y-2 border-b px-3 py-1.5">
        <div className="flex min-w-0 items-center gap-1">
          <h2 className="max-w-[min(26rem,40vw)] truncate text-sm font-medium">{title}</h2>
          {finding && <FindingNote finding={finding} />}
        </div>
        <div className="flex items-center gap-1">
          <Button type="button" variant="outline" size="icon-sm" aria-label="Previous screen" disabled={index === 0} onClick={() => step(-1)}>
            <ArrowLeft aria-hidden />
          </Button>
          <span className="text-muted-foreground px-1 text-xs tabular-nums">
            {index + 1} / {pairs.length}
          </span>
          <Button type="button" variant="outline" size="icon-sm" aria-label="Next screen" disabled={index === pairs.length - 1} onClick={() => step(1)}>
            <ArrowRight aria-hidden />
          </Button>
        </div>

        <div className="flex items-center gap-0.5 rounded-lg border p-0.5" role="group" aria-label="View">
          {modes.map((m) => (
            <Button key={m.value} type="button" size="sm" variant={mode === m.value ? "selected" : "ghost"} aria-pressed={mode === m.value} onClick={() => setMode(m.value)}>
              {m.label}
            </Button>
          ))}
        </div>

        <div className="ml-auto flex flex-wrap items-center justify-end gap-1.5">
          <div className="flex items-center gap-0.5 rounded-lg border p-0.5" role="group" aria-label="Zoom">
            <Button type="button" size="icon" variant="ghost" className="size-7" aria-label="Zoom out" onClick={() => zoomBy(1 / ZOOM_STEP)}>
              <MagnifyingGlassMinus aria-hidden />
            </Button>
            <span className="w-11 text-center text-xs tabular-nums" role="status" aria-label="Zoom level">
              {percent(view.s)}
            </span>
            <Button type="button" size="icon" variant="ghost" className="size-7" aria-label="Zoom in" onClick={() => zoomBy(ZOOM_STEP)}>
              <MagnifyingGlassPlus aria-hidden />
            </Button>
            <Button type="button" size="sm" variant={free === null ? "selected" : "ghost"} aria-pressed={free === null} onClick={fit}>
              Fit
            </Button>
            <Button type="button" size="sm" variant={free !== null && Math.abs(view.s - 1) < 0.005 ? "selected" : "ghost"} aria-pressed={free !== null && Math.abs(view.s - 1) < 0.005} onClick={actualSize}>
              100%
            </Button>
          </div>
          <Button
            type="button"
            size="sm"
            variant={commentMode ? "selected" : "ghost"}
            aria-pressed={commentMode}
            aria-label={here.length > 0 ? `Comment mode, ${here.length} ${here.length === 1 ? "comment" : "comments"}` : "Comment mode"}
            onClick={toggleComments}
          >
            <MapPin aria-hidden /> Comment
            {here.length > 0 && <Badge variant="secondary">{here.length}</Badge>}
          </Button>
          <ViewerShortcuts />
          <Button ref={closeBtn} type="button" size="icon" variant="ghost" aria-label="Close viewer" onClick={onClose}>
            <X aria-hidden />
          </Button>
        </div>
      </header>

      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <div
          ref={stage}
          tabIndex={0}
          role="group"
          aria-label="Screenshots. Arrow keys move them, plus and minus zoom, 0 fits the window."
          className="focus-visible:ring-ring/50 relative flex min-h-[40vh] min-w-0 flex-1 outline-none focus-visible:ring-2 focus-visible:ring-inset"
        >
          <div className="pointer-events-none absolute bottom-3 left-1/2 z-20 flex -translate-x-1/2 flex-col items-center gap-2">
            {sliderBroken && (
              <p role="status" className="bg-card rounded-full border px-3.5 py-1.5 text-xs shadow-lg">
                The slider needs both screenshots.
              </p>
            )}
            {commentMode && (
              <p role="status" className="bg-foreground text-background rounded-full px-3.5 py-1.5 text-xs shadow-lg">
                Click a screenshot to drop a pin
              </p>
            )}
          </div>
          {shown === "side" ? (
            <div className="bg-border grid min-w-0 flex-1 grid-cols-1 grid-rows-2 gap-px md:grid-cols-2 md:grid-rows-1">
              <Pane paneRef={setPaneEl} gesture={gestureFor("before")} cursor={cursor} label={<PaneLabel>Before</PaneLabel>} overlay={markers(["before"])}>
                <Layer shot={before} alt={pairAlt(pair, "before")} view={view} />
              </Pane>
              <Pane gesture={gestureFor("after")} cursor={cursor} label={<PaneLabel>After</PaneLabel>} overlay={markers(["after"])}>
                <Layer shot={after} alt={pairAlt(pair, "after")} view={view} />
              </Pane>
            </div>
          ) : shown === "slide" ? (
            <Pane
              paneRef={setPaneEl}
              className="flex-1"
              gesture={gestureFor(null)}
              cursor={cursor}
              label={
                <>
                  <PaneLabel>Before</PaneLabel>
                  <PaneLabel className="right-2">After</PaneLabel>
                </>
              }
              overlay={
                <>
                  {markers(["before", "after"])}
                  <div className="absolute inset-y-0 z-10 w-0" style={{ left: `${slide}%` }}>
                    <div aria-hidden className="bg-foreground/70 absolute inset-y-0 -left-px w-0.5" />
                    <div
                      role="slider"
                      tabIndex={0}
                      aria-label="Reveal before and after"
                      aria-orientation="horizontal"
                      aria-valuemin={0}
                      aria-valuemax={100}
                      aria-valuenow={slide}
                      aria-valuetext={`${slide}% before, ${100 - slide}% after`}
                      onPointerDown={(e) => {
                        e.stopPropagation()
                        e.currentTarget.setPointerCapture(e.pointerId)
                      }}
                      onPointerMove={dragSlider}
                      onKeyDown={sliderKey}
                      className={cn("bg-background text-foreground focus-visible:ring-ring/50 absolute top-1/2 grid size-8 -translate-x-1/2 -translate-y-1/2 cursor-ew-resize touch-none place-items-center rounded-full border shadow-md outline-none focus-visible:ring-2")}
                    >
                      <ArrowsHorizontal aria-hidden />
                    </div>
                  </div>
                </>
              }
            >
              <Layer shot={after} alt={pairAlt(pair, "after")} view={view} />
              <div className="absolute inset-0" style={{ clipPath: `inset(0 ${100 - slide}% 0 0)` }}>
                <Layer shot={before} alt={pairAlt(pair, "before")} view={view} />
              </div>
            </Pane>
          ) : (
            single(shown)
          )}
        </div>

        {panelOpen && (
          <PinPanel
            key={pk}
            id={id}
            project={project}
            pair={pair}
            pins={here}
            activeId={activeId}
            draft={draft}
            draftNote={draftNote}
            onDraftNote={setDraftNote}
            onAddDraft={addDraft}
            onCancelDraft={closeDraft}
            onFocus={focusPin}
            onDelete={(c) => {
              pins.remove(pair, c.id)
              if (activeId === c.id) setActiveId("")
            }}
            onFiled={(ids, issue) => pins.filed(pair, ids, issue)}
            onHide={() => setPanelHidden(true)}
          />
        )}
      </div>
    </div>,
    document.body,
  )
}
