import {
  ArrowLeft,
  ArrowRight,
  Check,
  CheckCircle,
  DeviceMobile,
  DeviceTablet,
  Desktop,
  Eye,
  Layout,
  MapPin,
  Palette,
  PencilSimple,
  Plus,
  SlidersHorizontal,
  Sparkle,
  WarningCircle,
} from "@phosphor-icons/react"
import { useState } from "react"

import type { Form } from "@/api/client"
import type { MockUI, MockUIScreen } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Input } from "@/components/optics/input"
import { Switch } from "@/components/optics/switch"
import { cn } from "@/lib/utils"

type ViewMode = "hifi" | "wireframe" | "split"
type Viewport = "desktop" | "tablet" | "mobile"
type SimState = "happy" | "empty" | "loading" | "error"
type SurfaceTone = "light" | "warm" | "dark"
type RadiusStyle = "sharp" | "soft" | "pill"
type FontStyle = "serif" | "sans" | "mono"
type DensityStyle = "compact" | "cozy" | "airy"

type Annotation = {
  id: string
  region: string
  note: string
}

const accentChoices = ["#2563EB", "#059669", "#D97706", "#E11D48", "#7C3AED", "#0F172A"]

function extractAccent(mockUI: MockUI): string {
  if (mockUI.tokens?.accent) return mockUI.tokens.accent
  const text = `${mockUI.design ?? ""} ${mockUI.look ?? ""}`
  const hexes = text.match(/#[0-9a-fA-F]{6}\b/g) ?? []
  const chromatic = hexes.find((h) => !["#ffffff", "#000000", "#111111", "#f8fafc", "#0f172a"].includes(h.toLowerCase()))
  return chromatic ?? "#2563EB"
}

function initialSurface(mockUI: MockUI): SurfaceTone {
  const t = mockUI.tokens?.surface
  if (t === "light" || t === "warm" || t === "dark") return t
  const raw = `${mockUI.design ?? ""} ${mockUI.look ?? ""}`.toLowerCase()
  if (raw.includes("dark") || raw.includes("night") || raw.includes("midnight")) return "dark"
  if (raw.includes("warm") || raw.includes("cream") || raw.includes("sand") || raw.includes("bakery")) return "warm"
  return "light"
}

function PreviewCanvas({
  mockUI,
  screen,
  screens,
  onSelectScreen,
  mode,
  simState,
  accent,
  surface,
  radius,
  font,
  density,
  xray,
  annotate,
  annotations,
  onAddPin,
  repoSlug,
  onInteractivePing,
}: {
  mockUI: MockUI
  screen: MockUIScreen
  screens: MockUIScreen[]
  onSelectScreen: (id: string) => void
  mode: "hifi" | "wireframe"
  simState: SimState
  accent: string
  surface: SurfaceTone
  radius: RadiusStyle
  font: FontStyle
  density: DensityStyle
  xray: boolean
  annotate: boolean
  annotations: Annotation[]
  onAddPin: (region: string) => void
  repoSlug: string
  onInteractivePing: (msg: string) => void
}) {
  const isWire = mode === "wireframe"
  const radiusClass = radius === "sharp" ? "rounded-none" : radius === "pill" ? "rounded-2xl" : "rounded-lg"
  const btnRadiusClass = radius === "sharp" ? "rounded-none" : radius === "pill" ? "rounded-full" : "rounded-md"
  const padClass = density === "compact" ? "p-3 gap-2.5" : density === "airy" ? "p-6 gap-5" : "p-4 gap-3.5"
  const fontClass = font === "serif" ? "font-serif" : font === "mono" ? "font-mono" : "font-sans"

  const surfaceClass = isWire
    ? "bg-slate-50 text-slate-800 dark:bg-slate-950 dark:text-slate-200"
    : surface === "dark"
      ? "bg-zinc-950 text-zinc-100"
      : surface === "warm"
        ? "bg-[#FCF8F2] text-stone-900"
        : "bg-white text-slate-900"

  const cardSurfaceClass = isWire
    ? "border-2 border-dashed border-slate-400/70 bg-transparent"
    : surface === "dark"
      ? "border border-zinc-800 bg-zinc-900/90"
      : surface === "warm"
        ? "border border-stone-200 bg-white/90 shadow-xs"
        : "border border-slate-200 bg-slate-50/70 shadow-xs"

  const reqs = screen.requirements ?? []
  const errorScenarios = (screen.scenarios ?? []).filter((s) => s.error)
  const happyScenarios = (screen.scenarios ?? []).filter((s) => !s.error)
  const displayCards =
    reqs.length > 0
      ? reqs.slice(0, 4).map((r, i) => {
          const [idPart, titlePart] = r.includes(":") ? r.split(/:(.+)/).map((s) => s.trim()) : [`ITEM-${i + 1}`, r]
          return { id: idPart || `ITEM-${i + 1}`, title: titlePart || r, scenario: happyScenarios[i]?.name ?? "Interactive view ready" }
        })
      : [
          { id: "MAIN-01", title: `${screen.name} overview`, scenario: screen.description || "Primary content area" },
          { id: "MAIN-02", title: "Quick action flow", scenario: "Guided action trigger and feedback" },
        ]

  const pinCount = (region: string) => annotations.filter((a) => a.region === region).length
  const [flowOpen, setFlowOpen] = useState(false)
  const [draftInput, setDraftInput] = useState("")
  const [customItems, setCustomItems] = useState<Record<string, { id: string; title: string; done: boolean }[]>>({})
  const [inspectedId, setInspectedId] = useState<string | null>(null)
  const screenCustom = customItems[screen.id] ?? []
  const screenIdx = Math.max(
    0,
    screens.findIndex((s) => s.id === screen.id),
  )
  const prevScreen = screenIdx > 0 ? screens[screenIdx - 1] : null
  const nextScreen = screenIdx + 1 < screens.length ? screens[screenIdx + 1] : null

  return (
    <div className={cn("overflow-hidden border shadow-sm transition-all", radiusClass, surfaceClass, fontClass)}>
      <div className={cn("flex items-center justify-between gap-2 border-b px-3 py-2 text-[0.6875rem]", isWire ? "border-dashed bg-slate-100 dark:bg-slate-900" : surface === "dark" ? "border-zinc-800 bg-zinc-900" : "bg-muted/40")}>
        <div className="flex items-center gap-1.5">
          <span className="size-2 rounded-full bg-rose-400/80" />
          <span className="size-2 rounded-full bg-amber-400/80" />
          <span className="size-2 rounded-full bg-emerald-400/80" />
        </div>
        <span className="truncate font-mono opacity-70">
          {isWire ? `[WIREFRAME · ${screen.id.toUpperCase()}]` : `https://${repoSlug}.app/${screen.id === "home" ? "" : screen.id}`}
        </span>
        <span className="font-mono text-[0.625rem] opacity-60">{mockUI.productType || "web-app"}</span>
      </div>

      <div className={cn("flex flex-col", padClass)}>
        <div
          onClick={annotate ? () => onAddPin("Navigation") : undefined}
          className={cn(
            "flex flex-wrap items-center justify-between gap-2 pb-2",
            cardSurfaceClass,
            "border-0 border-b px-3 py-2",
            radiusClass,
            annotate && "cursor-crosshair ring-1 ring-amber-500/60 hover:ring-2",
          )}
        >
          <div className="flex items-center gap-2">
            <span
              className={cn("grid size-6 place-items-center text-[0.6875rem] font-bold text-white", btnRadiusClass)}
              style={{ backgroundColor: isWire ? "#64748B" : accent }}
            >
              {mockUI.title.slice(0, 1).toUpperCase()}
            </span>
            <span className="text-sm font-semibold">{mockUI.title}</span>
            {xray && <Badge variant="outline" className="text-[0.625rem]">layout</Badge>}
            {pinCount("Navigation") > 0 && <Badge className="text-[0.625rem]">{pinCount("Navigation")} note</Badge>}
          </div>
          <nav aria-label="Mock UI screens" className="flex flex-wrap gap-1">
            {screens.map((s) => {
              const active = s.id === screen.id
              return (
                <button
                  key={s.id}
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation()
                    onSelectScreen(s.id)
                  }}
                  className={cn(
                    "px-2.5 py-1 text-xs font-medium transition-colors",
                    btnRadiusClass,
                    active
                      ? isWire
                        ? "border border-slate-700 bg-slate-200 text-slate-900"
                        : "text-white"
                      : "opacity-75 hover:opacity-100",
                  )}
                  style={active && !isWire ? { backgroundColor: accent } : undefined}
                >
                  {s.name}
                </button>
              )
            })}
          </nav>
        </div>

        <div
          onClick={annotate ? () => onAddPin(`Hero (${screen.name})`) : undefined}
          className={cn("p-4", cardSurfaceClass, radiusClass, annotate && "cursor-crosshair ring-1 ring-amber-500/60 hover:ring-2")}
        >
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-[0.6875rem] font-semibold uppercase tracking-wider opacity-60">
                  {isWire ? `SECTION: HERO · ${screen.name}` : screen.name}
                </span>
                {xray && screen.capability && (
                  <Badge variant="outline" className="font-mono text-[0.625rem]">
                    {screen.capability}
                  </Badge>
                )}
                {pinCount(`Hero (${screen.name})`) > 0 && <Badge className="text-[0.625rem]">{pinCount(`Hero (${screen.name})`)} note</Badge>}
              </div>
              <h4 className="text-lg font-semibold tracking-tight">{screen.description || mockUI.summary || screen.name}</h4>
            </div>
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation()
                setFlowOpen((v) => !v)
                onInteractivePing(`Simulated primary action on "${screen.name}" (${happyScenarios[0]?.name ?? "happy path"}).`)
              }}
              className={cn("px-3.5 py-1.5 text-xs font-medium text-white shadow-xs transition-opacity hover:opacity-90", btnRadiusClass)}
              style={{ backgroundColor: isWire ? "#475569" : accent }}
            >
              {isWire ? "[CTA BUTTON]" : happyScenarios[0]?.when?.[0] ? "Try flow" : "Primary action"}
            </button>
          </div>
          {flowOpen && !isWire && (
            <div className="bg-background/80 mt-3 space-y-2 rounded-lg border p-3 text-xs">
              {happyScenarios[0] && (
                <p className="text-muted-foreground">
                  <span className="font-medium text-foreground">{happyScenarios[0].name}:</span>{" "}
                  {[...(happyScenarios[0].given ?? []), ...(happyScenarios[0].when ?? []), ...(happyScenarios[0].then ?? [])].join(" → ")}
                </p>
              )}
              <form
                className="flex flex-wrap items-center gap-2"
                onSubmit={(e) => {
                  e.preventDefault()
                  const val = draftInput.trim()
                  if (!val) return
                  const item = { id: `LIVE-${screenCustom.length + 1}`, title: val, done: false }
                  setCustomItems((prev) => ({ ...prev, [screen.id]: [item, ...(prev[screen.id] ?? [])] }))
                  setDraftInput("")
                  onInteractivePing(`Added "${val}" on "${screen.name}" preview.`)
                }}
              >
                <Input
                  value={draftInput}
                  onChange={(e) => setDraftInput(e.target.value)}
                  placeholder={`Try adding a sample item on ${screen.name}…`}
                  className="h-8 flex-1 text-xs"
                />
                <Button type="submit" size="xs" disabled={!draftInput.trim()}>
                  <Plus aria-hidden /> Run action
                </Button>
              </form>
            </div>
          )}
        </div>

        {simState === "loading" && (
          <div className="grid gap-3 sm:grid-cols-2">
            {[0, 1].map((idx) => (
              <div key={idx} className={cn("animate-pulse space-y-2 p-4", cardSurfaceClass, radiusClass)}>
                <div className="h-3 w-24 rounded bg-current opacity-20" />
                <div className="h-4 w-3/4 rounded bg-current opacity-15" />
                <div className="h-3 w-1/2 rounded bg-current opacity-10" />
              </div>
            ))}
          </div>
        )}

        {simState === "empty" && (
          <div className={cn("p-6 text-center", cardSurfaceClass, radiusClass)}>
            <p className="text-sm font-medium">Nothing in {screen.name} yet</p>
            <p className="mt-1 text-xs opacity-70">Empty state preview: guides first-time users with one clear starting action.</p>
          </div>
        )}

        {simState === "error" && (
          <div className={cn("border-rose-500/40 bg-rose-500/10 p-4", radiusClass, "border")}>
            <div className="flex items-start gap-2">
              <WarningCircle className="mt-0.5 size-4 shrink-0 text-rose-600 dark:text-rose-400" aria-hidden />
              <div className="space-y-1 text-xs">
                <p className="font-semibold text-rose-700 dark:text-rose-300">
                  {errorScenarios[0]?.name || "Simulated validation / error state"}
                </p>
                <p className="opacity-85">
                  {errorScenarios[0]?.then?.join(" · ") || "Inline error recovery message appears without losing user input."}
                </p>
              </div>
            </div>
          </div>
        )}

        {simState === "happy" && (
          <div
            onClick={annotate ? () => onAddPin(`Content (${screen.name})`) : undefined}
            className={cn("grid gap-3 sm:grid-cols-2", annotate && "cursor-crosshair")}
          >
            {screenCustom.map((item) => (
              <div key={item.id} className={cn("flex flex-col justify-between gap-2 border-emerald-500/40 p-3.5", cardSurfaceClass, radiusClass)}>
                <div className="space-y-1">
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-mono text-[0.6875rem] font-medium opacity-70">{item.id}</span>
                    <Badge variant={item.done ? "default" : "secondary"} className="text-[0.625rem]">
                      {item.done ? "Completed" : "Interactive sample"}
                    </Badge>
                  </div>
                  <p className={cn("text-sm font-medium", item.done && "line-through opacity-60")}>{item.title}</p>
                </div>
                <div className="flex justify-end pt-1">
                  <button
                    type="button"
                    onClick={(e) => {
                      e.stopPropagation()
                      setCustomItems((prev) => ({
                        ...prev,
                        [screen.id]: (prev[screen.id] ?? []).map((it) => (it.id === item.id ? { ...it, done: !it.done } : it)),
                      }))
                    }}
                    className={cn("inline-flex items-center gap-1 border px-2 py-0.5 text-[0.6875rem] font-medium opacity-80 hover:opacity-100", btnRadiusClass)}
                  >
                    <Check className="size-3" aria-hidden />
                    {item.done ? "Undo" : "Mark done"}
                  </button>
                </div>
              </div>
            ))}
            {displayCards.map((item, idx) => {
              const matchedScenario = happyScenarios[idx] ?? errorScenarios[0]
              const isInspected = inspectedId === item.id
              return (
                <div key={item.id} className={cn("flex flex-col justify-between gap-2 p-3.5", cardSurfaceClass, radiusClass)}>
                  <div className="space-y-1">
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-mono text-[0.6875rem] font-medium opacity-70">{item.id}</span>
                      {xray && (
                        <Badge variant="outline" className="text-[0.625rem]">
                          {(screen.scenarios ?? []).length} scenarios
                        </Badge>
                      )}
                    </div>
                    {isWire ? (
                      <div className="space-y-1.5 py-1">
                        <div className="text-xs font-medium">[BLOCK] {item.title}</div>
                        <div className="h-8 w-full border border-dashed border-current opacity-25" />
                      </div>
                    ) : (
                      <>
                        <p className="text-sm font-medium">{item.title}</p>
                        <p className="text-xs opacity-75">{item.scenario}</p>
                      </>
                    )}
                    {isInspected && matchedScenario && (
                      <p className="bg-background/80 rounded border px-2 py-1 text-[0.6875rem] opacity-90">
                        {[...(matchedScenario.given ?? []), ...(matchedScenario.when ?? []), ...(matchedScenario.then ?? [])].join(" → ") || matchedScenario.name}
                      </p>
                    )}
                  </div>
                  <div className="flex justify-end pt-1">
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation()
                        setInspectedId((cur) => (cur === item.id ? null : item.id))
                        onInteractivePing(`${item.id}: ${item.scenario}`)
                      }}
                      className={cn("border px-2 py-0.5 text-[0.6875rem] font-medium opacity-80 hover:opacity-100", btnRadiusClass)}
                    >
                      {isWire ? "[ACTION]" : isInspected ? "Hide" : "Inspect"}
                    </button>
                  </div>
                </div>
              )
            })}
          </div>
        )}

        {screens.length > 1 && (
          <div className="flex items-center justify-between border-t pt-2 text-[0.6875rem] opacity-80">
            <span className="font-mono">
              Screen {screenIdx + 1} of {screens.length}
            </span>
            <div className="flex items-center gap-1.5">
              {prevScreen && (
                <button
                  type="button"
                  onClick={() => onSelectScreen(prevScreen.id)}
                  className={cn("inline-flex items-center gap-1 border px-2 py-1 font-medium hover:opacity-100", btnRadiusClass)}
                >
                  <ArrowLeft className="size-3" aria-hidden /> {prevScreen.name}
                </button>
              )}
              {nextScreen && (
                <button
                  type="button"
                  onClick={() => onSelectScreen(nextScreen.id)}
                  className={cn("inline-flex items-center gap-1 border px-2 py-1 font-medium hover:opacity-100", btnRadiusClass)}
                >
                  Next: {nextScreen.name} <ArrowRight className="size-3" aria-hidden />
                </button>
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  )
}

export function MockUIStudio({
  id,
  mockUI,
  repoSlug,
  canApprove,
  earlyPreview = false,
  disabled,
  run,
  onSendFeedback,
  onSkipToPlan,
}: {
  id: string
  mockUI: MockUI
  repoSlug: string
  canApprove: boolean
  earlyPreview?: boolean
  disabled: boolean
  run: (path: string, form?: Form, notice?: string) => Promise<boolean>
  onSendFeedback: (text: string) => void
  onSkipToPlan: () => void
}) {
  const screens = mockUI.screens.length > 0 ? mockUI.screens : [{ id: "home", name: "Home", description: mockUI.summary }]
  const [selectedScreenId, setSelectedScreenId] = useState(screens[0]!.id)
  const activeScreen = screens.find((s) => s.id === selectedScreenId) ?? screens[0]!
  const [expanded, setExpanded] = useState(!earlyPreview)

  const [advanceMode, setAdvanceMode] = useState(false)
  const [viewMode, setViewMode] = useState<ViewMode>("hifi")
  const [viewport, setViewport] = useState<Viewport>("desktop")
  const [simState, setSimState] = useState<SimState>("happy")
  const [xray, setXray] = useState(false)
  const [accent, setAccent] = useState(() => extractAccent(mockUI))
  const [surface, setSurface] = useState<SurfaceTone>(() => initialSurface(mockUI))
  const [radius, setRadius] = useState<RadiusStyle>("soft")
  const [font, setFont] = useState<FontStyle>("sans")
  const [density, setDensity] = useState<DensityStyle>("cozy")
  const [annotate, setAnnotate] = useState(false)
  const [pinRegion, setPinRegion] = useState<string | null>(null)
  const [pinDraft, setPinDraft] = useState("")
  const [annotations, setAnnotations] = useState<Annotation[]>([])
  const [pingMsg, setPingMsg] = useState<string | null>(null)
  const [feedbackOpen, setFeedbackOpen] = useState(false)
  const [feedbackText, setFeedbackText] = useState("")

  const widthClass = viewport === "mobile" ? "mx-auto max-w-sm" : viewport === "tablet" ? "mx-auto max-w-2xl" : "w-full"

  const approve = () => {
    const tokens = JSON.stringify({ accent, surface, radius, font, density })
    void run(`/api/c/${id}/mock-ui/approve`, { tokens }, "Mock UI approved. Review the plan below to confirm & build.")
  }

  const sendAnnotations = () => {
    if (annotations.length === 0) return
    const summary = annotations.map((a) => `- [${a.region}] ${a.note}`).join("\n")
    onSendFeedback(`Mock UI feedback:\n${summary}`)
    setAnnotations([])
    setAnnotate(false)
  }

  if (earlyPreview && !expanded) {
    return (
      <Card className="border-primary/20 flex flex-wrap items-center justify-between gap-3 p-4" aria-label="Early clickable mockup">
        <div className="space-y-0.5">
          <div className="flex flex-wrap items-center gap-2">
            <Sparkle className="size-4 shrink-0" aria-hidden />
            <span className="text-sm font-semibold">Early clickable mockup</span>
            <Badge variant="outline" className="text-[0.6875rem]">
              {screens.length} {screens.length === 1 ? "screen" : "screens"}
            </Badge>
          </div>
          <p className="text-muted-foreground text-xs">
            Click through a live interactive preview of your screens while finishing the questions.
          </p>
        </div>
        <Button type="button" size="sm" variant="outline" onClick={() => setExpanded(true)}>
          <Eye aria-hidden /> Open clickable preview
        </Button>
      </Card>
    )
  }

  return (
    <Card className="border-primary/20 gap-4 p-5 sm:p-6" aria-labelledby="mock-ui-title">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <Sparkle className="size-4 shrink-0" aria-hidden />
            <h2 id="mock-ui-title" className="font-serif text-2xl tracking-tight">
              {earlyPreview ? "Early clickable mockup" : "Interactive Mock UI"}
            </h2>
            {mockUI.approved ? (
              <Badge variant="default" className="gap-1">
                <CheckCircle className="size-3" weight="fill" aria-hidden />
                Approved
              </Badge>
            ) : earlyPreview ? (
              <Badge variant="secondary">Early clickable preview</Badge>
            ) : (
              <Badge variant="secondary">Step 2 · Visual preview</Badge>
            )}
          </div>
          <p className="text-muted-foreground text-xs text-pretty">
            Click through screens and buttons before building. Turn on Advance mode to inspect wireframes, viewports, error states, and live design tokens.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {earlyPreview && (
            <Button type="button" size="xs" variant="ghost" onClick={() => setExpanded(false)}>
              Hide preview
            </Button>
          )}
          <label className="bg-muted/50 flex cursor-pointer items-center gap-2 rounded-full border px-3 py-1.5 text-xs font-medium">
            <SlidersHorizontal className="size-3.5" aria-hidden />
            <span>Advance mode</span>
            <Switch checked={advanceMode} onCheckedChange={setAdvanceMode} aria-label="Advance mode" />
          </label>
        </div>
      </div>

      {advanceMode && (
        <div className="bg-muted/35 grid gap-3 rounded-xl border p-3.5 text-xs">
          <div className="flex flex-wrap items-center gap-2">
            <div className="flex items-center gap-1 rounded-lg border bg-background p-0.5" role="group" aria-label="Preview mode">
              {(
                [
                  { id: "hifi", label: "High-Fi", icon: Sparkle },
                  { id: "wireframe", label: "Wireframe", icon: Layout },
                  { id: "split", label: "Split", icon: Eye },
                ] as const
              ).map((item) => {
                const Icon = item.icon
                return (
                  <Button
                    key={item.id}
                    type="button"
                    size="xs"
                    variant={viewMode === item.id ? "default" : "ghost"}
                    onClick={() => setViewMode(item.id)}
                  >
                    <Icon aria-hidden /> {item.label}
                  </Button>
                )
              })}
            </div>

            <div className="flex items-center gap-1 rounded-lg border bg-background p-0.5" role="group" aria-label="Viewport size">
              {(
                [
                  { id: "desktop", label: "Desktop", icon: Desktop },
                  { id: "tablet", label: "Tablet", icon: DeviceTablet },
                  { id: "mobile", label: "Mobile", icon: DeviceMobile },
                ] as const
              ).map((item) => {
                const Icon = item.icon
                return (
                  <Button
                    key={item.id}
                    type="button"
                    size="xs"
                    variant={viewport === item.id ? "default" : "ghost"}
                    onClick={() => setViewport(item.id)}
                  >
                    <Icon aria-hidden /> {item.label}
                  </Button>
                )
              })}
            </div>

            <div className="flex items-center gap-1 rounded-lg border bg-background p-0.5" role="group" aria-label="Simulated UI state">
              {(["happy", "empty", "loading", "error"] as const).map((s) => (
                <Button key={s} type="button" size="xs" variant={simState === s ? "default" : "ghost"} onClick={() => setSimState(s)}>
                  {s === "happy" ? "Happy path" : s.charAt(0).toUpperCase() + s.slice(1)}
                </Button>
              ))}
            </div>

            <Button type="button" size="xs" variant={xray ? "default" : "outline"} onClick={() => setXray((v) => !v)}>
              <Eye aria-hidden /> Spec X-Ray
            </Button>
            <Button type="button" size="xs" variant={annotate ? "default" : "outline"} onClick={() => setAnnotate((v) => !v)}>
              <MapPin aria-hidden /> Annotate ({annotations.length})
            </Button>
          </div>

          <div className="flex flex-wrap items-center gap-3 border-t pt-2.5">
            <div className="flex items-center gap-1.5">
              <Palette className="text-muted-foreground size-3.5" aria-hidden />
              <span className="text-muted-foreground">Accent:</span>
              {accentChoices.map((hex) => (
                <button
                  key={hex}
                  type="button"
                  aria-label={`Accent ${hex}`}
                  onClick={() => setAccent(hex)}
                  className={cn("size-4 rounded-full border", accent === hex && "ring-2 ring-foreground ring-offset-1")}
                  style={{ backgroundColor: hex }}
                />
              ))}
            </div>

            <div className="flex items-center gap-1">
              <span className="text-muted-foreground">Surface:</span>
              {(["light", "warm", "dark"] as const).map((s) => (
                <Button key={s} type="button" size="xs" variant={surface === s ? "secondary" : "ghost"} onClick={() => setSurface(s)}>
                  {s}
                </Button>
              ))}
            </div>

            <div className="flex items-center gap-1">
              <span className="text-muted-foreground">Radius:</span>
              {(["sharp", "soft", "pill"] as const).map((r) => (
                <Button key={r} type="button" size="xs" variant={radius === r ? "secondary" : "ghost"} onClick={() => setRadius(r)}>
                  {r}
                </Button>
              ))}
            </div>

            <div className="flex items-center gap-1">
              <span className="text-muted-foreground">Font:</span>
              {(["sans", "serif", "mono"] as const).map((f) => (
                <Button key={f} type="button" size="xs" variant={font === f ? "secondary" : "ghost"} onClick={() => setFont(f)}>
                  {f}
                </Button>
              ))}
            </div>

            <div className="flex items-center gap-1">
              <span className="text-muted-foreground">Density:</span>
              {(["compact", "cozy", "airy"] as const).map((d) => (
                <Button key={d} type="button" size="xs" variant={density === d ? "secondary" : "ghost"} onClick={() => setDensity(d)}>
                  {d}
                </Button>
              ))}
            </div>

            <Button
              type="button"
              size="xs"
              variant="outline"
              onClick={() =>
                onSendFeedback(
                  `Update look & design tokens: accent ${accent}, ${surface} surface, ${radius} corners, ${font} typography, ${density} spacing.`,
                )
              }
            >
              Apply tokens to chat
            </Button>
          </div>
        </div>
      )}

      {annotate && pinRegion && (
        <div className="bg-muted/40 flex flex-wrap items-center gap-2 rounded-lg border px-3 py-2 text-xs">
          <span className="font-medium">Note on {pinRegion}:</span>
          <Input
            value={pinDraft}
            onChange={(e) => setPinDraft(e.target.value)}
            placeholder="Describe what to adjust in this section"
            className="h-7 flex-1 text-xs"
          />
          <Button
            type="button"
            size="xs"
            disabled={!pinDraft.trim()}
            onClick={() => {
              setAnnotations((prev) => [...prev, { id: String(Date.now()), region: pinRegion, note: pinDraft.trim() }])
              setPinDraft("")
              setPinRegion(null)
            }}
          >
            Add note
          </Button>
          <Button type="button" size="xs" variant="ghost" onClick={() => setPinRegion(null)}>
            Cancel
          </Button>
        </div>
      )}

      {annotations.length > 0 && (
        <div className="bg-muted/30 flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs">
          <div className="flex flex-wrap gap-1.5">
            {annotations.map((a) => (
              <Badge key={a.id} variant="secondary">
                {a.region}: {a.note}
              </Badge>
            ))}
          </div>
          <Button type="button" size="xs" onClick={sendAnnotations}>
            Send notes to chat
          </Button>
        </div>
      )}

      <div className={cn(widthClass, viewMode === "split" && "grid gap-3 md:grid-cols-2")}>
        {viewMode !== "wireframe" && (
          <PreviewCanvas
            mockUI={mockUI}
            screen={activeScreen}
            screens={screens}
            onSelectScreen={setSelectedScreenId}
            mode="hifi"
            simState={simState}
            accent={accent}
            surface={surface}
            radius={radius}
            font={font}
            density={density}
            xray={xray}
            annotate={annotate}
            annotations={annotations}
            onAddPin={setPinRegion}
            repoSlug={repoSlug}
            onInteractivePing={setPingMsg}
          />
        )}
        {(viewMode === "wireframe" || viewMode === "split") && (
          <PreviewCanvas
            mockUI={mockUI}
            screen={activeScreen}
            screens={screens}
            onSelectScreen={setSelectedScreenId}
            mode="wireframe"
            simState={simState}
            accent={accent}
            surface={surface}
            radius={radius}
            font={font}
            density={density}
            xray={xray}
            annotate={annotate}
            annotations={annotations}
            onAddPin={setPinRegion}
            repoSlug={repoSlug}
            onInteractivePing={setPingMsg}
          />
        )}
      </div>

      {pingMsg && (
        <p role="status" className="text-muted-foreground bg-muted/40 rounded-lg border px-3 py-1.5 text-xs">
          {pingMsg}
        </p>
      )}

      {feedbackOpen && (
        <div className="bg-muted/30 grid gap-2 rounded-xl border p-3 text-xs">
          <div className="flex flex-wrap gap-1.5">
            {["Simpler layout", "Warmer colors", "Higher contrast", "Add a sidebar nav", "Make primary action bolder"].map((preset) => (
              <button
                key={preset}
                type="button"
                onClick={() => setFeedbackText((prev) => (prev ? `${prev.trim()}; ${preset}` : `On "${activeScreen.name}": ${preset}`))}
                className="bg-background hover:bg-accent rounded-full border px-2.5 py-1 text-xs"
              >
                + {preset}
              </button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              value={feedbackText}
              disabled={disabled}
              onChange={(e) => setFeedbackText(e.target.value)}
              placeholder={`Describe UI changes for ${activeScreen.name}…`}
              className="h-8 flex-1 text-xs"
            />
            <Button
              type="button"
              size="sm"
              disabled={disabled || !feedbackText.trim()}
              onClick={() => {
                onSendFeedback(feedbackText.trim())
                setFeedbackText("")
                setFeedbackOpen(false)
              }}
            >
              Send to chat
            </Button>
          </div>
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
        <div className="flex flex-wrap items-center gap-2">
          {canApprove && !mockUI.approved && (
            <Button type="button" size="sm" disabled={disabled} onClick={approve}>
              <CheckCircle aria-hidden /> Approve Mock UI
            </Button>
          )}
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={disabled}
            onClick={() => setFeedbackOpen((v) => !v)}
          >
            <PencilSimple aria-hidden /> Request UI changes
          </Button>
        </div>
        {!mockUI.approved && !earlyPreview && (
          <Button type="button" size="sm" variant="ghost" disabled={disabled} onClick={onSkipToPlan}>
            Skip to plan &amp; confirm
          </Button>
        )}
      </div>
    </Card>
  )
}
