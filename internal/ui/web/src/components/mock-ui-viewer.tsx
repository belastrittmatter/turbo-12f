import { ArrowCounterClockwise, CheckCircle, Desktop, DeviceMobile, DeviceTablet, MapPin, X } from "@phosphor-icons/react"
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react"
import { createPortal } from "react-dom"

import type { Form } from "@/api/client"
import type { MockUI, MockUIComment } from "@/api/types"
import { CommentsPanel } from "@/components/mock/comments-panel"
import { DesignMenu } from "@/components/mock/design-menu"
import { suggestedDesign, useMockDesign, type MockDesign } from "@/components/mock/designs"
import { ScreenSwitcher } from "@/components/mock/screen-switcher"
import { Shortcuts } from "@/components/mock/shortcuts"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Spinner } from "@/components/optics/spinner"
import { isTyping, useModalFocus, wrapTab, wrapTabFromFrame } from "@/lib/modal-focus"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

/** How long a page may take to say it is drawn before the viewer admits it is not answering. */
const FRAME_PATIENCE_MS = 6000

export type Device = "desktop" | "tablet" | "mobile"

export const mockFrameUrl = (id: string, screen: string, device: Device, rev: number, design: MockDesign = "auto") =>
  `/api/c/${id}/mock-ui/frame?screen=${encodeURIComponent(screen)}&device=${device}&rev=${rev}${design === "auto" ? "" : `&design=${design}`}`

export const mockTemplateLabels: Record<string, string> = {
  countdown: "Event countdown",
  landing: "Landing page",
  "mobile-app": "Mobile app",
  game: "Game",
  portfolio: "Portfolio",
  blog: "Blog",
  ecommerce: "Shop",
  dashboard: "App",
}

const devices: { id: Device; label: string; icon: typeof Desktop; w: number; h: number }[] = [
  { id: "desktop", label: "Desktop", icon: Desktop, w: 1280, h: 800 },
  { id: "tablet", label: "Tablet", icon: DeviceTablet, w: 820, h: 1100 },
  { id: "mobile", label: "Mobile", icon: DeviceMobile, w: 390, h: 780 },
]

type Pin = {
  selector: string
  label: string
  x: number
  y: number
  pageX: number
  pageY: number
  viewW: number
  viewH: number
}

type FrameMessage =
  | { type: "screen"; id: string }
  | { type: "focus"; id: string }
  | { type: "pin"; pin: Pin }
  | { type: "ready" }
  | { type: "key"; key: string }
  | { type: "tab"; shift: boolean }

const num = (v: unknown): number | null => (typeof v === "number" && Number.isFinite(v) ? v : null)

function parseFrameMessage(data: unknown): FrameMessage | null {
  if (typeof data !== "object" || data === null) return null
  const m = data as Record<string, unknown>
  if (m.t12 !== 1) return null
  if (m.type === "ready") return { type: "ready" }
  if (m.type === "key" && typeof m.key === "string") return { type: "key", key: m.key }
  if (m.type === "tab") return { type: "tab", shift: m.shift === true }
  if ((m.type === "screen" || m.type === "focus") && typeof m.id === "string") return { type: m.type, id: m.id }
  if (m.type === "pin" && typeof m.selector === "string") {
    const [x, y, pageX, pageY, viewW, viewH] = [num(m.x), num(m.y), num(m.pageX), num(m.pageY), num(m.viewW), num(m.viewH)]
    if (x === null || y === null || pageX === null || pageY === null || viewW === null || viewH === null) return null
    return { type: "pin", pin: { selector: m.selector, label: typeof m.label === "string" ? m.label : "", x, y, pageX, pageY, viewW, viewH } }
  }
  return null
}

function useBox<T extends HTMLElement>() {
  const ref = useRef<T | null>(null)
  const [box, setBox] = useState({ w: 1000, h: 700 })
  useLayoutEffect(() => {
    const el = ref.current
    if (!el || typeof ResizeObserver === "undefined") return
    const measure = () => setBox({ w: el.clientWidth, h: el.clientHeight })
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])
  return [ref, box] as const
}

/** The page at its device's size, scaled to the room there is, in a thin rounded frame. */
function DeviceFrame({ device, box, children }: { device: (typeof devices)[number]; box: { w: number; h: number }; children: React.ReactNode }) {
  const scale = Math.max(0.1, Math.min(1, (box.w - 32) / device.w, (box.h - 32) / device.h))
  return (
    <div className="mx-auto shrink-0" style={{ width: device.w * scale, height: device.h * scale }}>
      <div
        className={cn("ring-border origin-top-left overflow-hidden bg-white shadow-sm ring-1", device.id === "mobile" ? "rounded-[1.75rem]" : "rounded-xl")}
        style={{ width: device.w, height: device.h, transform: `scale(${scale})` }}
      >
        {children}
      </div>
    </div>
  )
}

export const approvedNotice = "Mock UI approved. Review the plan below to confirm & build."

/** What the person approved, kept with the approval: the template and the palette it was drawn with. */
export function approvalTokens(mockUI: MockUI): string {
  const [background, primary, secondary, accent] = mockUI.palette ?? []
  return JSON.stringify({ template: mockUI.template, background, primary, secondary, accent })
}

const deviceOf = (v: string): Device => (v === "tablet" || v === "mobile" ? v : "desktop")

export function MockUIViewer({
  id,
  mockUI,
  disabled,
  canApprove,
  run,
  onSendFeedback,
  onClose,
}: {
  id: string
  mockUI: MockUI
  disabled: boolean
  canApprove: boolean
  run: (path: string, form?: Form, notice?: string) => Promise<boolean>
  onSendFeedback: (text: string) => void
  onClose: () => void
}) {
  const screens = mockUI.screens.length > 0 ? mockUI.screens : [{ id: "home", name: "Home" }]
  const [screenId, setScreenId] = useState(screens[0]!.id)
  const [device, setDevice] = useState<Device>("desktop")
  const [commentMode, setCommentMode] = useState(false)
  const [draft, setDraft] = useState<Pin | null>(null)
  const [draftNote, setDraftNote] = useState("")
  const [activeId, setActiveId] = useState("")
  const [panelHidden, setPanelHidden] = useState(false)
  const [loadedKey, setLoadedKey] = useState("")
  const [stalledKey, setStalledKey] = useState("")
  const [reloads, setReloads] = useState(0)
  const [focusTick, setFocusTick] = useState(0)
  const frame = useRef<HTMLIFrameElement | null>(null)
  const scrolledTick = useRef(0)
  const closeBtn = useRef<HTMLButtonElement | null>(null)
  const dialog = useRef<HTMLDivElement | null>(null)
  const shortcutRef = useRef<(key: string) => void>(() => {})
  const [design, chooseDesign] = useMockDesign(id)
  const suggested = suggestedDesign(mockUI.template)
  const activeDesign = design === "auto" ? suggested : design
  const [canvas, box] = useBox<HTMLDivElement>()

  const activeScreen = screens.find((s) => s.id === screenId) ?? screens[0]!
  const key = `${mockUI.rev}-${activeScreen.id}-${device}-${design}-${reloads}`
  const loaded = loadedKey === key
  const stalled = stalledKey === key && !loaded
  const loadedNow = useRef(loadedKey)
  useEffect(() => {
    loadedNow.current = loadedKey
  })
  useEffect(() => {
    const t = window.setTimeout(() => {
      if (loadedNow.current !== key) setStalledKey(key)
    }, FRAME_PATIENCE_MS)
    return () => window.clearTimeout(t)
  }, [key])
  const spec = devices.find((d) => d.id === device)!
  const comments = mockUI.comments
  const here = useMemo(() => comments.filter((c) => c.screen === activeScreen.id), [comments, activeScreen.id])
  const panelOpen = draft !== null || (!panelHidden && (commentMode || comments.length > 0))
  const screenName = (sid: string) => screens.find((s) => s.id === sid)?.name ?? sid

  const send = useCallback((msg: Record<string, unknown>) => {
    frame.current?.contentWindow?.postMessage({ t12: 1, ...msg }, "*")
  }, [])

  useEffect(() => {
    if (!loaded) return
    send({ type: "mode", comment: commentMode })
  }, [loaded, commentMode, send])

  useEffect(() => {
    if (!loaded) return
    const pins: { id: string; n: number | string; selector: string; x: number; y: number; pageX: number; pageY: number; resolved: boolean }[] = here.map(
      (c) => ({
        id: c.id,
        n: c.n,
        selector: c.selector,
        x: c.x,
        y: c.y,
        pageX: c.pageX,
        pageY: c.pageY,
        resolved: Boolean(c.resolved),
      }),
    )
    if (draft) {
      pins.push({ id: "draft", n: "+", selector: draft.selector, x: draft.x, y: draft.y, pageX: draft.pageX, pageY: draft.pageY, resolved: false })
    }
    const scroll = focusTick !== scrolledTick.current && !draft
    scrolledTick.current = focusTick
    send({ type: "pins", pins, active: draft ? "draft" : activeId, scroll })
  }, [loaded, here, draft, activeId, focusTick, send])

  const focusComment = useCallback(
    (c: MockUIComment) => {
      setActiveId(c.id)
      setDraft(null)
      setFocusTick((n) => n + 1)
      if (c.screen !== screenId && screens.some((s) => s.id === c.screen)) {
        setScreenId(c.screen)
        setDevice(deviceOf(c.device))
      }
    },
    [screenId, screens],
  )

  useEffect(() => {
    const onMessage = (e: MessageEvent) => {
      if (!frame.current || e.source !== frame.current.contentWindow) return
      const m = parseFrameMessage(e.data)
      if (!m) return
      if (m.type === "ready") setLoadedKey(key)
      else if (m.type === "key") shortcutRef.current(m.key)
      else if (m.type === "tab") {
        if (dialog.current) wrapTabFromFrame(dialog.current, m.shift, frame.current)
      } else if (m.type === "screen") {
        if (screens.some((s) => s.id === m.id) && m.id !== screenId) {
          setScreenId(m.id)
          setDraft(null)
        }
      } else if (m.type === "pin") {
        setActiveId("")
        setDraft(m.pin)
      } else if (m.type === "focus") {
        const c = comments.find((x) => x.id === m.id)
        if (c) {
          setActiveId(c.id)
          document.getElementById(`mock-comment-${c.id}`)?.scrollIntoView({ block: "nearest" })
        }
      }
    }
    window.addEventListener("message", onMessage)
    return () => window.removeEventListener("message", onMessage)
  }, [comments, key, screenId, screens])

  useModalFocus(dialog, closeBtn)
  useEffect(() => {
    const prev = document.body.style.overflow
    document.body.style.overflow = "hidden"
    return () => {
      document.body.style.overflow = prev
    }
  }, [])

  const switchScreen = (sid: string) => {
    if (sid === screenId) return
    setScreenId(sid)
    setDraft(null)
  }
  const switchDevice = (d: Device) => {
    if (d === device) return
    setDevice(d)
    setDraft(null)
  }

  const addComment = async () => {
    if (!draft || !draftNote.trim()) return
    const form: Form = {
      screen: activeScreen.id,
      device,
      selector: draft.selector,
      label: draft.label,
      x: String(draft.x),
      y: String(draft.y),
      page_x: String(draft.pageX),
      page_y: String(draft.pageY),
      view_w: String(draft.viewW),
      view_h: String(Math.round(draft.viewH)),
      note: draftNote.trim(),
    }
    if (await run(`/api/c/${id}/mock-ui/comments`, form, "Comment added to the mock.")) {
      setDraft(null)
      setDraftNote("")
    }
  }

  const approve = () => void run(`/api/c/${id}/mock-ui/approve`, { tokens: approvalTokens(mockUI) }, approvedNotice)

  const stepScreen = (delta: number) => {
    const at = screens.findIndex((s) => s.id === activeScreen.id)
    const next = screens[at + delta]
    if (next) switchScreen(next.id)
  }

  const toggleCommentMode = () => {
    setCommentMode((on) => !on)
    setPanelHidden(false)
  }

  /** The keys the viewer answers, whether they were pressed in the viewer or inside the mock page. */
  const shortcut = (k: string) => {
    if (k === "Escape") {
      if (draft) {
        setDraft(null)
        setDraftNote("")
      } else if (commentMode) setCommentMode(false)
      else onClose()
    } else if (k === "ArrowLeft") stepScreen(-1)
    else if (k === "ArrowRight") stepScreen(1)
    else if (k === "c" || k === "C") toggleCommentMode()
  }
  useEffect(() => {
    shortcutRef.current = shortcut
  })

  const onKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    // Menus and popovers are portaled out of the viewer: their keys are theirs.
    if (e.defaultPrevented || !e.currentTarget.contains(e.target as Node)) return
    if (e.key === "Tab") {
      if (wrapTab(e.currentTarget, e.shiftKey, document.activeElement)) e.preventDefault()
      return
    }
    if (e.key === "Escape") {
      e.stopPropagation()
      e.preventDefault()
      shortcut("Escape")
      return
    }
    if (e.ctrlKey || e.metaKey || e.altKey || isTyping(e.target)) return
    if (e.key === "ArrowLeft" || e.key === "ArrowRight" || e.key === "c" || e.key === "C") {
      e.preventDefault()
      shortcut(e.key)
    }
  }

  const unsent = comments.filter((c) => !c.resolved && !c.submitted).length

  return createPortal(
    <div
      ref={dialog}
      role="dialog"
      aria-modal="true"
      aria-label="Mock UI viewer"
      aria-keyshortcuts="Escape ArrowLeft ArrowRight c"
      onKeyDown={onKeyDown}
      className="bg-background fixed inset-0 z-50 flex flex-col"
    >
      <header className="flex min-h-12 flex-wrap items-center gap-x-3 gap-y-2 border-b px-3 py-1.5 md:grid md:grid-cols-[1fr_auto_1fr] md:py-0">
        <div className="flex min-w-0 items-center gap-3">
          <Tip label={`Version ${Math.max(1, mockUI.rev)}`}>
            <h2 className="max-w-48 truncate text-sm font-medium">{mockUI.brand || mockUI.title}</h2>
          </Tip>
          <ScreenSwitcher screens={screens} activeId={activeScreen.id} onChoose={switchScreen} />
        </div>

        <div className="flex items-center gap-0.5 rounded-lg border p-0.5" role="group" aria-label="Device size">
          {devices.map((d) => {
            const Icon = d.icon
            return (
              <Tip key={d.id} label={d.label}>
                <Button
                  type="button"
                  size="icon"
                  variant={device === d.id ? "selected" : "ghost"}
                  className="size-7"
                  aria-label={d.label}
                  aria-pressed={device === d.id}
                  onClick={() => switchDevice(d.id)}
                >
                  <Icon aria-hidden />
                </Button>
              </Tip>
            )
          })}
        </div>

        <div className="ml-auto flex items-center justify-end gap-1.5 md:ml-0">
          <DesignMenu
            active={activeDesign}
            suggested={suggested}
            palette={mockUI.palette}
            onChoose={(d) => {
              chooseDesign(d === suggested ? "auto" : d)
              setDraft(null)
            }}
          />
          <Button
            type="button"
            size="sm"
            variant={commentMode ? "selected" : "ghost"}
            aria-pressed={commentMode}
            aria-label={comments.length > 0 ? `Comment mode, ${comments.length} ${comments.length === 1 ? "comment" : "comments"}` : "Comment mode"}
            onClick={toggleCommentMode}
          >
            <MapPin aria-hidden /> Comment
            {comments.length > 0 && <Badge variant="secondary">{comments.length}</Badge>}
          </Button>
          <Shortcuts />
          {mockUI.approved ? (
            <Badge className="gap-1">
              <CheckCircle className="size-3" weight="fill" aria-hidden /> Approved
            </Badge>
          ) : canApprove ? (
            <Button type="button" size="sm" disabled={disabled} onClick={approve}>
              Approve Mock UI
            </Button>
          ) : (
            <Tip label="Approval opens once the plan is drafted, for the person who asked for the project">
              <Badge variant="outline">Not approved yet</Badge>
            </Tip>
          )}
          <Button ref={closeBtn} type="button" size="icon" variant="ghost" aria-label="Close viewer" onClick={onClose}>
            <X aria-hidden />
          </Button>
        </div>
      </header>

      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <div ref={canvas} className="bg-muted/40 relative min-h-[50vh] min-w-0 flex-1 overflow-auto p-4">
          {commentMode && (
            <p
              role="status"
              className="bg-foreground text-background absolute bottom-3 left-1/2 z-10 -translate-x-1/2 rounded-full px-3.5 py-1.5 text-xs shadow-lg"
            >
              Click anywhere on the page to drop a pin
            </p>
          )}
          {stalled && (
            <div
              role="alert"
              className="bg-card absolute bottom-3 left-1/2 z-10 flex w-[min(32rem,calc(100%-2rem))] -translate-x-1/2 flex-wrap items-center gap-x-3 gap-y-2 rounded-xl border p-3 text-sm shadow-lg"
            >
              <p className="min-w-0 flex-1 text-pretty">This page has not answered, so comments cannot be placed on it yet.</p>
              <Button type="button" size="sm" variant="outline" onClick={() => setReloads((n) => n + 1)}>
                <ArrowCounterClockwise aria-hidden /> Reload
              </Button>
              <Button
                size="sm"
                variant="ghost"
                render={<a href={mockFrameUrl(id, activeScreen.id, device, mockUI.rev, design)} target="_blank" rel="noopener noreferrer" />}
                nativeButton={false}
              >
                Open on its own
              </Button>
            </div>
          )}
          <DeviceFrame device={spec} box={box}>
            <div className="relative">
              <iframe
                key={key}
                ref={frame}
                title={`${mockUI.brand || mockUI.title}: ${activeScreen.name} (${device})`}
                src={mockFrameUrl(id, activeScreen.id, device, mockUI.rev, design)}
                sandbox="allow-scripts"
                referrerPolicy="no-referrer"
                onLoad={() => setLoadedKey(key)}
                className={cn("bg-background block border-0", commentMode && "cursor-crosshair")}
                style={{ width: spec.w, height: spec.h }}
              />
              {!loaded && !stalled && (
                <div role="status" className="bg-background text-muted-foreground absolute inset-0 grid place-items-center text-sm">
                  <span className="flex items-center gap-2">
                    <Spinner size="size-4" aria-hidden /> Drawing the page…
                  </span>
                </div>
              )}
            </div>
          </DeviceFrame>
        </div>

        {panelOpen && (
          <CommentsPanel
            id={id}
            comments={comments}
            activeScreenId={activeScreen.id}
            activeId={activeId}
            screenName={screenName}
            draft={draft}
            draftNote={draftNote}
            disabled={disabled}
            run={run}
            onDraftNote={setDraftNote}
            onAddDraft={() => void addComment()}
            onCancelDraft={() => {
              setDraft(null)
              setDraftNote("")
            }}
            onFocus={focusComment}
            onSendFeedback={onSendFeedback}
            onHide={() => setPanelHidden(true)}
          />
        )}
      </div>
    </div>,
    document.body,
  )
}
