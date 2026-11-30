import {
  ArrowCounterClockwise,
  CaretDown,
  CheckCircle,
  ChatCircleDots,
  Desktop,
  DeviceMobile,
  DeviceTablet,
  MapPin,
  PaperPlaneTilt,
  Palette,
  Trash,
  X,
} from "@phosphor-icons/react"
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react"
import { createPortal } from "react-dom"

import type { Form } from "@/api/client"
import type { MockUI, MockUIComment } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Spinner } from "@/components/optics/spinner"
import { Textarea } from "@/components/optics/textarea"
import { mockDesigns, useMockDesign, type MockDesign } from "@/components/mock/designs"
import { isTyping, wrapTab, wrapTabFromFrame, useModalFocus } from "@/lib/modal-focus"
import { formatTime } from "@/lib/format"
import { cn } from "@/lib/utils"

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

const devices: { id: Device; label: string; icon: typeof Desktop; w: number; h: number; pad: number; top: number }[] = [
  { id: "desktop", label: "Desktop", icon: Desktop, w: 1280, h: 800, pad: 0, top: 36 },
  { id: "tablet", label: "Tablet", icon: DeviceTablet, w: 820, h: 1100, pad: 14, top: 0 },
  { id: "mobile", label: "Mobile", icon: DeviceMobile, w: 390, h: 780, pad: 12, top: 0 },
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

function DeviceFrame({ device, box, children }: { device: (typeof devices)[number]; box: { w: number; h: number }; children: React.ReactNode }) {
  const outerW = device.w + device.pad * 2
  const outerH = device.h + device.pad * 2 + device.top
  const scale = Math.max(0.1, Math.min(1, (box.w - 32) / outerW, (box.h - 32) / outerH))
  return (
    <div className="mx-auto shrink-0" style={{ width: outerW * scale, height: outerH * scale }}>
      <div
        className={cn(
          "origin-top-left overflow-hidden bg-muted-foreground shadow-2xl ring-1 ring-black/20",
          device.id === "desktop" && "rounded-xl",
          device.id === "tablet" && "rounded-[2rem]",
          device.id === "mobile" && "rounded-[2.6rem]",
        )}
        style={{ width: outerW, height: outerH, transform: `scale(${scale})` }}
      >
        {device.id === "desktop" && (
          <div className="flex h-9 items-center gap-3 bg-muted-foreground px-4">
            <span className="size-3 rounded-full bg-danger" />
            <span className="size-3 rounded-full bg-warning" />
            <span className="size-3 rounded-full bg-success" />
            <span className="ml-3 h-5 flex-1 rounded-md bg-muted-foreground/80" />
          </div>
        )}
        <div style={{ padding: device.pad }}>
          <div className={cn("overflow-hidden bg-white", device.id === "tablet" && "rounded-[1.4rem]", device.id === "mobile" && "rounded-[2rem]")}>
            {children}
          </div>
        </div>
      </div>
    </div>
  )
}

const Kbd = ({ children }: { children: React.ReactNode }) => (
  <kbd className="bg-muted text-foreground rounded border px-1.5 py-0.5 font-mono text-[0.7rem]">{children}</kbd>
)

export const approvedNotice = "Mock UI approved. Review the plan below to confirm & build."

/** What the person approved, kept with the approval: the template and the palette it was drawn with. */
export function approvalTokens(mockUI: MockUI): string {
  const [background, primary, secondary, accent] = mockUI.palette ?? []
  return JSON.stringify({ template: mockUI.template, background, primary, secondary, accent })
}

const deviceOf = (v: string): Device => (v === "tablet" || v === "mobile" ? v : "desktop")

function commentStatus(c: MockUIComment): { label: string; variant: "outline" | "secondary" | "default" } {
  if (c.resolved) return { label: "Resolved", variant: "secondary" }
  if (c.addressed) return { label: `Redrawn in turn ${c.addressed}`, variant: "default" }
  if (c.submitted) return { label: "Sent to the factory", variant: "secondary" }
  return { label: "Not sent yet", variant: "outline" }
}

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
  const [note, setNote] = useState("")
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
  const unsent = comments.filter((c) => !c.resolved && !c.submitted)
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
    else if (k === "c" || k === "C") setCommentMode((v) => !v)
  }
  useEffect(() => {
    shortcutRef.current = shortcut
  })

  const onKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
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
      <header className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b px-4 py-2.5">
        <div className="min-w-0">
          <h2 className="truncate text-sm font-semibold">{mockUI.brand || mockUI.title}</h2>
          <p className="text-muted-foreground text-xs">
            {mockTemplateLabels[mockUI.template] ?? "Mock UI"} · version {Math.max(1, mockUI.rev)}
          </p>
        </div>

        <div className="relative">
          <label className="sr-only" htmlFor="mock-screen">
            Screen
          </label>
          <select
            id="mock-screen"
            value={activeScreen.id}
            onChange={(e) => switchScreen(e.target.value)}
            className="border-input bg-background h-8 appearance-none rounded-md border py-0 pr-8 pl-3 text-sm"
          >
            {screens.map((s) => (
              <option key={s.id} value={s.id}>
                {s.name}
              </option>
            ))}
          </select>
          <CaretDown className="text-muted-foreground pointer-events-none absolute top-2.5 right-2.5 size-3" aria-hidden />
        </div>

        <div className="flex items-center gap-1 rounded-lg border p-0.5" role="group" aria-label="Device size">
          {devices.map((d) => {
            const Icon = d.icon
            return (
              <Button
                key={d.id}
                type="button"
                size="sm"
                variant={device === d.id ? "selected" : "ghost"}
                aria-pressed={device === d.id}
                onClick={() => switchDevice(d.id)}
              >
                <Icon aria-hidden /> {d.label}
              </Button>
            )
          })}
        </div>

        <div className="flex max-w-full items-center gap-1 overflow-x-auto rounded-lg border p-0.5" role="group" aria-label="Design">
          <Palette className="text-muted-foreground ml-1.5 size-4 shrink-0" aria-hidden />
          {mockDesigns.map((d) => (
            <Button
              key={d.id}
              type="button"
              size="sm"
              variant={design === d.id ? "selected" : "ghost"}
              aria-pressed={design === d.id}
              title={d.hint}
              onClick={() => {
                chooseDesign(d.id)
                setDraft(null)
              }}
            >
              {d.label}
            </Button>
          ))}
        </div>

        <Button type="button" size="sm" variant={commentMode ? "selected" : "outline"} aria-pressed={commentMode} onClick={() => setCommentMode((v) => !v)}>
          <MapPin aria-hidden /> Comment mode
        </Button>

        <div className="ml-auto flex items-center gap-2">
          <p className="text-muted-foreground hidden items-center gap-1.5 text-xs 2xl:flex" aria-hidden>
            <Kbd>←</Kbd>
            <Kbd>→</Kbd> screens <Kbd>C</Kbd> comment <Kbd>Esc</Kbd> close
          </p>
          {mockUI.approved ? (
            <Badge className="gap-1">
              <CheckCircle className="size-3" weight="fill" aria-hidden /> Approved
            </Badge>
          ) : (
            canApprove && (
              <Button type="button" size="sm" variant="success" disabled={disabled} onClick={approve}>
                <CheckCircle aria-hidden /> Approve Mock UI
              </Button>
            )
          )}
          <Button ref={closeBtn} type="button" size="icon" variant="ghost" aria-label="Close viewer" onClick={onClose}>
            <X aria-hidden />
          </Button>
        </div>
      </header>

      <div className="flex min-h-0 flex-1 flex-col lg:flex-row">
        <div ref={canvas} className="bg-muted/50 relative min-h-[50vh] min-w-0 flex-1 overflow-auto p-4">
          {commentMode && (
            <p
              role="status"
              className="bg-foreground text-background absolute top-3 left-1/2 z-10 -translate-x-1/2 rounded-full px-3.5 py-1.5 text-xs shadow-lg"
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
                className={cn("block border-0 bg-white", commentMode && "cursor-crosshair")}
                style={{ width: spec.w, height: spec.h }}
              />
              {!loaded && !stalled && (
                <div role="status" className="absolute inset-0 grid place-items-center bg-white text-sm text-slate-500">
                  <span className="flex items-center gap-2">
                    <Spinner size="size-4" aria-hidden /> Drawing the page…
                  </span>
                </div>
              )}
            </div>
          </DeviceFrame>
        </div>

        <aside aria-label="Comments" className="flex max-h-[45vh] w-full shrink-0 flex-col border-t lg:max-h-none lg:w-[22rem] lg:border-t-0 lg:border-l">
          <div className="flex items-center justify-between gap-2 border-b px-4 py-2.5">
            <h3 className="flex items-center gap-2 text-sm font-semibold">
              <ChatCircleDots aria-hidden className="size-4" /> Comments
              <Badge variant="secondary">{comments.length}</Badge>
            </h3>
            <Button
              type="button"
              size="sm"
              disabled={disabled || unsent.length === 0}
              onClick={() => void run(`/api/c/${id}/mock-ui/comments/send`, {}, "Comments sent. The factory is redrawing the mock.")}
            >
              <PaperPlaneTilt aria-hidden /> Send {unsent.length > 0 ? unsent.length : ""} to factory
            </Button>
          </div>

          <div className="min-h-0 flex-1 space-y-3 overflow-y-auto p-4">
            {draft && (
              <form
                aria-label="New comment"
                className="bg-card space-y-2 rounded-lg border-2 border-danger/70 p-3"
                onSubmit={(e) => {
                  e.preventDefault()
                  void addComment()
                }}
              >
                <p className="flex items-center gap-2 text-xs font-medium">
                  <span className="grid size-5 place-items-center rounded-full bg-danger text-[0.65rem] font-bold text-background">+</span>
                  <span className="truncate">{draft.label ? `On “${draft.label}”` : "New pin"}</span>
                </p>
                <Textarea
                  autoFocus
                  value={draftNote}
                  onChange={(e) => setDraftNote(e.target.value)}
                  placeholder="What should change here?"
                  aria-label="Comment"
                  maxLength={1000}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) {
                      e.preventDefault()
                      void addComment()
                    }
                  }}
                />
                <div className="flex justify-end gap-2">
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    onClick={() => {
                      setDraft(null)
                      setDraftNote("")
                    }}
                  >
                    Cancel
                  </Button>
                  <Button type="submit" size="sm" disabled={disabled || !draftNote.trim()}>
                    Add comment
                  </Button>
                </div>
              </form>
            )}

            {comments.length === 0 && !draft && (
              <p className="text-muted-foreground text-sm text-pretty">
                No comments yet. Switch on <strong className="text-foreground">Comment mode</strong>, click the spot you want changed and say what you want.
                Send them to the factory when you are done and it redraws the mock.
              </p>
            )}

            <ul className="space-y-2.5">
              {comments.map((c) => {
                const status = commentStatus(c)
                return (
                  <li
                    key={c.id}
                    id={`mock-comment-${c.id}`}
                    className={cn(
                      "bg-card rounded-lg border p-3 text-sm",
                      activeId === c.id && "ring-foreground ring-2",
                      c.resolved && "opacity-60",
                      c.screen !== activeScreen.id && "border-dashed",
                    )}
                  >
                    <button
                      type="button"
                      className="flex w-full items-start gap-2.5 text-left"
                      onClick={() => focusComment(c)}
                      aria-label={`Show comment ${c.n}`}
                    >
                      <span
                        className={cn(
                          "grid size-6 shrink-0 place-items-center rounded-full text-xs font-bold text-background",
                          c.resolved ? "bg-muted-foreground" : "bg-danger",
                        )}
                      >
                        {c.n}
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="block text-pretty whitespace-pre-wrap break-words">{c.note}</span>
                        <span className="text-muted-foreground mt-1 block text-xs">
                          {screenName(c.screen)} · {c.device} · {c.by.split("@")[0]} · {formatTime(c.at)}
                        </span>
                        {c.label && <span className="text-muted-foreground block truncate text-xs">On “{c.label}”</span>}
                      </span>
                    </button>
                    <div className="mt-2 flex items-center justify-between gap-2">
                      <Badge variant={status.variant}>{status.label}</Badge>
                      <span className="flex items-center gap-1">
                        <Button
                          type="button"
                          size="sm"
                          variant="ghost"
                          disabled={disabled}
                          onClick={() => void run(`/api/c/${id}/mock-ui/comments/${c.id}/resolve`, { resolved: c.resolved ? "0" : "1" })}
                        >
                          {c.resolved ? <ArrowCounterClockwise aria-hidden /> : <CheckCircle aria-hidden />} {c.resolved ? "Reopen" : "Resolve"}
                        </Button>
                        <Button
                          type="button"
                          size="icon-sm"
                          variant="ghost"
                          aria-label={`Delete comment ${c.n}`}
                          disabled={disabled}
                          onClick={() => void run(`/api/c/${id}/mock-ui/comments/${c.id}/delete`)}
                        >
                          <Trash aria-hidden />
                        </Button>
                      </span>
                    </div>
                  </li>
                )
              })}
            </ul>
          </div>

          <form
            className="flex items-center gap-2 border-t p-3"
            onSubmit={(e) => {
              e.preventDefault()
              if (!note.trim() || disabled) return
              onSendFeedback(note.trim())
              setNote("")
            }}
          >
            <Input
              value={note}
              onChange={(e) => setNote(e.target.value)}
              disabled={disabled}
              placeholder="Or describe a change for the whole mock…"
              aria-label="Change for the whole mock"
              className="h-8 flex-1 text-xs"
            />
            <Button type="submit" size="sm" variant="outline" disabled={disabled || !note.trim()}>
              Send
            </Button>
          </form>
        </aside>
      </div>
    </div>,
    document.body,
  )
}
