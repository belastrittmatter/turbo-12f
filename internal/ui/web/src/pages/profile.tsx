import { ArrowLeft, ArrowRight, Check, Palette, Plus, Sparkle, UserCircle, WarningCircle, X } from "@phosphor-icons/react"
import { useEffect, useState, type FormEvent, type ReactNode } from "react"
import { Link, useNavigate } from "react-router"

import { ApiError, api } from "@/api/client"
import type { ProfileResponse, UserProfile } from "@/api/types"
import { ThemeSwitch } from "@/components/app-shell"
import { Brand } from "@/components/brand"
import { ErrorState, PageBody, PageHeader, PageSkeleton } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Toaster, toast } from "@/components/optics/sonner"
import { Textarea } from "@/components/optics/textarea"
import { TeamSetupPanel } from "@/components/team-setup-panel"
import { ConnectionsPanel } from "@/pages/setup"
import { fetchHome } from "@/lib/home"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

const defaultLimits = { short: 120, long: 600, sample: 1200, colors: 8 }
const hexRe = /^#([0-9a-fA-F]{6}|[0-9a-fA-F]{3})$/

const steps = [
  { id: "identity", title: "Identity", heading: "Who you are and what you are building", hint: "Give the Observer basic context so it frames plans and answers for the right person." },
  { id: "writing", title: "Writing", heading: "Your writing voice", hint: "Teach the Observer how concise, formal, and structured your replies should sound." },
  { id: "thinking", title: "Thinking", heading: "How you weigh decisions", hint: "Share how you prioritize tradeoffs and what you never compromise on." },
  { id: "visual", title: "Visual taste", heading: "Colors and aesthetic direction", hint: "Pick colors and a visual mood so UI questions get concrete answers in your taste." },
  { id: "boundaries", title: "Boundaries", heading: "When to act and when to wait", hint: "Decide what the Observer may answer on its own and what should always wait for you." },
] as const

const tonePresets = ["Direct and crisp", "Warm and conversational", "Editorial and calm", "Technical and precise"]
const tradeoffPresets = ["Simplicity and polish first", "Ship fast and iterate", "Reliability and safety first", "Clarity and accessibility"]
const moodPresets = ["Minimal editorial", "Crisp high-contrast", "Warm and tactile", "Playful modern"]
const colorPresets = ["#0F172A", "#2563EB", "#059669", "#D97706", "#E11D48", "#7C3AED"]

const roleCards = [
  { value: "Product designer & founder", desc: "Balances UX craft, copy tone, and fast project iteration" },
  { value: "Solo builder & indie maker", desc: "Ships focused MVPs quickly with minimal complexity" },
  { value: "Engineering lead", desc: "Prioritizes clear architecture, safety, and maintainability" },
  { value: "Operations & business owner", desc: "Cares about plain language, reliability, and team workflows" },
]

const audiencePresets = [
  "Small business customers",
  "Busy SaaS teams",
  "Internal operations staff",
  "Design-conscious consumers",
  "Technical developers",
]

const contextStarterPresets = [
  "Keep onboarding fast with zero jargon",
  "Mobile usability matters as much as desktop",
  "Prefer interactive controls over long walls of text",
  "Every screen needs helpful empty and error states",
]

const formattingPresets = [
  "Short scannable sentences",
  "Concrete labels on every number",
  "Actionable bullet lists",
  "Plain words with zero jargon",
]

const heuristicPresets = [
  "Prefer fewer screens with clear empty states",
  "Sensible defaults before asking extra questions",
  "Progressive disclosure for advanced tools",
  "Avoid nested settings menus",
]

const nonNegotiablePresets = [
  "Confirm before destructive actions",
  "High text contrast in light and dark mode",
  "No fake placeholder copy",
  "Preserve existing features when editing",
]

const mayAnswerPresets = [
  "Visual layout and spacing",
  "Button copy and empty-state text",
  "Color palette & typography pairing",
  "Standard pagination and error messages",
]

const mustWaitPresets = [
  "Pricing, billing, or plan copy",
  "Deleting or exporting user data",
  "External third-party integrations",
  "Major scope or core journey changes",
]

const palettePacks = [
  { name: "Nordic Ink", colors: ["#0F172A", "#2563EB", "#F8FAFC"], mood: "Crisp high-contrast" },
  { name: "Warm Bakery", colors: ["#292524", "#D97706", "#FCF8F2"], mood: "Warm and tactile" },
  { name: "Emerald SaaS", colors: ["#064E3B", "#059669", "#ECFDF5"], mood: "Minimal editorial" },
  { name: "Neon Studio", colors: ["#09090B", "#7C3AED", "#E11D48"], mood: "Playful modern" },
]

function toggleSentenceList(current: string, item: string): string {
  const parts = current
    .split(/[;\n]+/)
    .map((s) => s.trim())
    .filter(Boolean)
  const exists = parts.some((p) => p.toLowerCase() === item.toLowerCase())
  const next = exists ? parts.filter((p) => p.toLowerCase() !== item.toLowerCase()) : [...parts, item]
  return next.join("; ")
}

function MultiChipRow({ presets, value, onChange }: { presets: string[]; value: string; onChange: (next: string) => void }) {
  const lower = value.toLowerCase()
  return (
    <div className="flex flex-wrap gap-1.5">
      {presets.map((item) => {
        const active = lower.includes(item.toLowerCase())
        return (
          <button
            key={item}
            type="button"
            onClick={() => onChange(toggleSentenceList(value, item))}
            className={cn(
              "inline-flex items-center gap-1 rounded-full border px-2.5 py-1 text-xs transition-colors",
              active ? "bg-foreground text-background border-transparent" : "bg-muted/40 text-muted-foreground hover:bg-accent hover:text-foreground",
            )}
          >
            {active && <Check className="size-3" weight="bold" aria-hidden />}
            <span>{item}</span>
          </button>
        )
      })}
    </div>
  )
}

const concisenessOptions: { value: NonNullable<UserProfile["conciseness"]>; label: string }[] = [
  { value: "brief", label: "Brief" },
  { value: "balanced", label: "Balanced" },
  { value: "thorough", label: "Thorough" },
]

const formalityOptions: { value: NonNullable<UserProfile["formality"]>; label: string }[] = [
  { value: "casual", label: "Casual" },
  { value: "neutral", label: "Neutral" },
  { value: "formal", label: "Formal" },
]

const themeToneOptions: { value: NonNullable<UserProfile["themeTone"]>; label: string }[] = [
  { value: "light", label: "Light" },
  { value: "dark", label: "Dark" },
  { value: "system", label: "Follow system" },
]

const fieldStep: Record<string, number> = {
  displayName: 0,
  role: 0,
  typicalAudience: 0,
  generalContext: 0,
  writingTone: 1,
  conciseness: 1,
  formality: 1,
  formattingNotes: 1,
  writingSample: 1,
  tradeoffPriority: 2,
  decisionHeuristics: 2,
  nonNegotiables: 2,
  favoriteColors: 3,
  visualMood: 3,
  themeTone: 3,
  observerMayAnswer: 4,
  observerMustWait: 4,
}

function emptyDraft(p?: UserProfile): Required<Omit<UserProfile, "updatedAt">> {
  return {
    displayName: p?.displayName ?? "",
    role: p?.role ?? "",
    typicalAudience: p?.typicalAudience ?? "",
    generalContext: p?.generalContext ?? "",
    writingTone: p?.writingTone ?? "",
    conciseness: p?.conciseness ?? "",
    formality: p?.formality ?? "",
    formattingNotes: p?.formattingNotes ?? "",
    writingSample: p?.writingSample ?? "",
    tradeoffPriority: p?.tradeoffPriority ?? "",
    decisionHeuristics: p?.decisionHeuristics ?? "",
    nonNegotiables: p?.nonNegotiables ?? "",
    favoriteColors: p?.favoriteColors ?? [],
    visualMood: p?.visualMood ?? "",
    themeTone: p?.themeTone ?? "",
    observerMayAnswer: p?.observerMayAnswer ?? "",
    observerMustWait: p?.observerMustWait ?? "",
  }
}

function FieldError({ message }: { message?: string }) {
  if (!message) return null
  return (
    <p role="alert" className="text-danger text-xs">
      {message}
    </p>
  )
}

function ChoiceChips<T extends string>({
  label,
  options,
  value,
  onChange,
}: {
  label: string
  options: { value: T; label: string }[]
  value: T | ""
  onChange: (next: T | "") => void
}) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-2">
      {options.map((opt) => {
        const active = value === opt.value
        return (
          <Button key={opt.value} type="button" size="sm" variant={active ? "selected" : "outline"} aria-pressed={active} onClick={() => onChange(active ? "" : opt.value)}>
            {opt.label}
          </Button>
        )
      })}
    </div>
  )
}

function PresetRow({ label, presets, value, onSelect }: { label: string; presets: string[]; value: string; onSelect: (v: string) => void }) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-1.5">
      {presets.map((preset) => (
        <button
          key={preset}
          type="button"
          onClick={() => onSelect(preset)}
          className={cn(
            "focus-visible:ring-ring/50 rounded-full border px-2.5 py-1 text-xs transition-colors outline-none focus-visible:ring-2",
            value === preset ? "bg-foreground text-background border-transparent" : "bg-muted/40 text-muted-foreground hover:bg-accent hover:text-foreground",
          )}
        >
          {preset}
        </button>
      ))}
    </div>
  )
}

function StepField({
  id,
  label,
  value,
  max,
  error,
  children,
}: {
  id: string
  label: string
  value: string
  max: number
  error?: string
  children: ReactNode
}) {
  const count = [...value.trim()].length
  return (
    <div className="grid gap-1.5">
      <div className="flex items-baseline justify-between gap-2">
        <Label htmlFor={id}>{label}</Label>
        <span className={cn("text-xs tabular-nums", count > max ? "text-danger font-medium" : "text-muted-foreground")}>
          {count}/{max}
        </span>
      </div>
      {children}
      <FieldError message={error} />
    </div>
  )
}

export function ProfileWizard({
  mode,
  onSkip,
  onComplete,
  skipping = false,
  backToConnections,
}: {
  mode: "onboarding" | "settings"
  onSkip?: () => void
  onComplete?: () => void
  skipping?: boolean
  backToConnections?: () => void
}) {
  const setSession = useApp((s) => s.setSession)
  const wizardSteps = steps
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<ApiError | null>(null)
  const [warning, setWarning] = useState("")
  const [limits, setLimits] = useState(defaultLimits)
  const [step, setStep] = useState(0)
  const [draft, setDraft] = useState(() => emptyDraft())
  const [colorDraft, setColorDraft] = useState("")
  const [pickerColor, setPickerColor] = useState("#2563EB")
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [submitError, setSubmitError] = useState("")
  const [saving, setSaving] = useState(false)
  const [reloadGen, setReloadGen] = useState(0)
  const busy = saving || skipping

  useEffect(() => {
    const ctl = new AbortController()
    api
      .get<ProfileResponse>("/api/account/profile", ctl.signal)
      .then((res) => {
        if (ctl.signal.aborted) return
        setDraft(emptyDraft(res.profile))
        setLimits(res.limits ?? defaultLimits)
        setWarning(res.warning ?? "")
        setLoadError(null)
        setLoading(false)
      })
      .catch((err: unknown) => {
        if (ctl.signal.aborted) return
        setLoadError(err instanceof ApiError ? err : new ApiError(0, "Could not load your profile."))
        setLoading(false)
      })
    return () => ctl.abort()
  }, [reloadGen])

  const retryLoad = () => {
    setLoading(true)
    setLoadError(null)
    setReloadGen((n) => n + 1)
  }

  const clearFieldError = (key: string) => {
    setSubmitError("")
    setFieldErrors((prev) => {
      if (!prev[key]) return prev
      const next = { ...prev }
      delete next[key]
      return next
    })
  }

  const setText = <K extends keyof typeof draft>(key: K, value: (typeof draft)[K]) => {
    setDraft((prev) => ({ ...prev, [key]: value }))
    clearFieldError(key)
  }

  const addColor = (raw: string) => {
    const c = raw.trim().toUpperCase()
    if (!c) return
    if (!hexRe.test(c)) {
      setFieldErrors((prev) => ({ ...prev, favoriteColors: "Enter a valid hex color like #2563EB or #0F0." }))
      return
    }
    if (draft.favoriteColors.includes(c)) {
      setColorDraft("")
      clearFieldError("favoriteColors")
      return
    }
    if (draft.favoriteColors.length >= limits.colors) {
      setFieldErrors((prev) => ({ ...prev, favoriteColors: `Choose at most ${limits.colors} favorite colors.` }))
      return
    }
    setText("favoriteColors", [...draft.favoriteColors, c])
    setColorDraft("")
    if (c.length === 7) setPickerColor(c)
  }

  const removeColor = (c: string) => {
    setText(
      "favoriteColors",
      draft.favoriteColors.filter((item) => item !== c),
    )
  }

  const validateAll = (): Record<string, string> => {
    const errs: Record<string, string> = {}
    const shortKeys: (keyof typeof draft)[] = ["displayName", "role", "typicalAudience", "writingTone", "conciseness", "formality", "tradeoffPriority", "visualMood", "themeTone"]
    const longKeys: (keyof typeof draft)[] = ["generalContext", "formattingNotes", "decisionHeuristics", "nonNegotiables", "observerMayAnswer", "observerMustWait"]
    for (const k of shortKeys) {
      if ([...String(draft[k]).trim()].length > limits.short) errs[k] = `Keep under ${limits.short} characters.`
    }
    for (const k of longKeys) {
      if ([...String(draft[k]).trim()].length > limits.long) errs[k] = `Keep under ${limits.long} characters.`
    }
    if ([...draft.writingSample.trim()].length > limits.sample) {
      errs.writingSample = `Keep under ${limits.sample} characters.`
    }
    if (draft.favoriteColors.some((c) => !hexRe.test(c))) {
      errs.favoriteColors = "Enter hex colors like #2563EB or #0F0."
    } else if (draft.favoriteColors.length > limits.colors) {
      errs.favoriteColors = `Choose at most ${limits.colors} colors.`
    }
    if (colorDraft.trim() && !hexRe.test(colorDraft.trim())) {
      errs.favoriteColors = "Add or clear the hex color before saving."
    }
    return errs
  }

  const goToStepWithError = (errs: Record<string, string>) => {
    for (const key of Object.keys(errs)) {
      const target = fieldStep[key]
      if (target !== undefined) {
        setStep(target)
        return
      }
    }
  }

  const goNext = () => {
    const errs = validateAll()
    const stepErrs = Object.entries(errs).filter(([k]) => fieldStep[k] === step)
    if (stepErrs.length > 0) {
      setFieldErrors((prev) => ({ ...prev, ...Object.fromEntries(stepErrs) }))
      return
    }
    setStep((s) => Math.min(wizardSteps.length - 1, s + 1))
  }

  const save = async (e?: FormEvent) => {
    e?.preventDefault()
    const errs = validateAll()
    if (Object.keys(errs).length > 0) {
      setFieldErrors(errs)
      setSubmitError("Fix the highlighted fields before saving.")
      goToStepWithError(errs)
      return
    }
    setSaving(true)
    setSubmitError("")
    try {
      await api.post("/api/account/profile", draft)
      setSession(await api.session())
      toast.success("Observer profile saved.")
      if (mode === "onboarding") onComplete?.()
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.fields) {
          setFieldErrors(err.fields)
          goToStepWithError(err.fields)
        }
        setSubmitError(err.message)
      } else {
        setSubmitError("Could not save your profile.")
      }
    } finally {
      setSaving(false)
    }
  }

  if (loading) return <PageSkeleton rows={3} />
  if (loadError) return <ErrorState error={loadError} onRetry={retryLoad} />

  const current = wizardSteps[step]!
  const progressPct = Math.round(((step + 1) / wizardSteps.length) * 100)
  const wizardFooter = (
    <div className="flex flex-wrap items-center justify-between gap-3 border-t pt-4">
      <div className="flex items-center gap-2">
        {step === 0 && backToConnections ? (
          <Button type="button" variant="outline" disabled={busy} onClick={backToConnections}>
            <ArrowLeft aria-hidden /> Back to connections
          </Button>
        ) : (
          <Button type="button" variant="outline" disabled={step === 0 || busy} onClick={() => setStep((s) => Math.max(0, s - 1))}>
            <ArrowLeft aria-hidden /> Back
          </Button>
        )}
        {mode === "onboarding" && onSkip && (
          <Button type="button" variant="ghost" disabled={busy} onClick={onSkip}>
            Skip for now
          </Button>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        {mode === "settings" && step < wizardSteps.length - 1 && (
          <Button type="button" variant="outline" disabled={busy} onClick={() => void save()}>
            Save profile
          </Button>
        )}
        {step < wizardSteps.length - 1 ? (
          <>
            <Button type="button" variant="ghost" disabled={busy} onClick={() => setStep((s) => Math.min(wizardSteps.length - 1, s + 1))}>
              Skip step
            </Button>
            <Button type="button" disabled={busy} onClick={goNext}>
              Next <ArrowRight aria-hidden />
            </Button>
          </>
        ) : (
          <Button type="submit" disabled={busy}>
            <Check aria-hidden /> {mode === "onboarding" ? "Finish setup" : "Save profile"}
          </Button>
        )}
      </div>
    </div>
  )

  return (
    <div className="space-y-5">
      {warning && (
        <Alert>
          <WarningCircle aria-hidden />
          <AlertTitle>Previous profile could not be read</AlertTitle>
          <AlertDescription>{warning}</AlertDescription>
        </Alert>
      )}
      {submitError && (
        <Alert variant="destructive">
          <WarningCircle aria-hidden />
          <AlertTitle>Profile was not saved</AlertTitle>
          <AlertDescription>{submitError}</AlertDescription>
        </Alert>
      )}

      <div className="space-y-3">
        <div className="flex items-center justify-between gap-2 text-xs">
          <span className="text-muted-foreground font-medium">
            Step {step + 1} of {wizardSteps.length}
          </span>
          <span className="text-muted-foreground tabular-nums">{progressPct}%</span>
        </div>
        <div className="bg-muted h-1.5 w-full overflow-hidden rounded-full" aria-hidden>
          <div className="bg-foreground h-full transition-all" style={{ width: `${progressPct}%` }} />
        </div>
        <nav aria-label="Profile setup steps" className="grid grid-cols-2 gap-1.5 sm:grid-cols-5">
          {wizardSteps.map((s, idx) => {
            const active = idx === step
            const hasErr = Object.keys(fieldErrors).some((k) => fieldStep[k] === idx)
            return (
              <button
                key={s.id}
                type="button"
                aria-current={active ? "step" : undefined}
                onClick={() => setStep(idx)}
                className={cn(
                  "focus-visible:ring-ring/50 flex items-center gap-2 rounded-lg border px-2.5 py-2 text-left text-xs font-medium transition-colors outline-none focus-visible:ring-2",
                  active ? "bg-foreground text-background border-transparent" : "bg-card text-muted-foreground hover:bg-accent hover:text-foreground",
                  hasErr && !active && "border-danger text-danger",
                )}
              >
                <span className={cn("grid size-5 shrink-0 place-items-center rounded-full border text-[0.6875rem] tabular-nums", active ? "border-background/40" : "border-border")}>
                  {idx < step ? <Check className="size-3" weight="bold" aria-hidden /> : idx + 1}
                </span>
                <span className="truncate">{s.title}</span>
              </button>
            )
          })}
        </nav>
      </div>

      <Card className="p-5 sm:p-6">
        <div className="mb-5 space-y-1">
          <h2 className="text-xl font-semibold tracking-tight">{current.heading}</h2>
          <p className="text-muted-foreground text-sm text-pretty">{current.hint}</p>
        </div>
        <form onSubmit={(e) => void save(e)} className="grid gap-5">

          {step === 0 && (
            <div className="grid gap-4">
              <div className="grid gap-4 sm:grid-cols-2">
                <StepField id="profile-display-name" label="Display name" value={draft.displayName} max={limits.short} error={fieldErrors.displayName}>
                  <Input id="profile-display-name" value={draft.displayName} onChange={(e) => setText("displayName", e.target.value)} placeholder="Linh Tran" />
                </StepField>
                <StepField id="profile-role" label="Your role" value={draft.role} max={limits.short} error={fieldErrors.role}>
                  <Input id="profile-role" value={draft.role} onChange={(e) => setText("role", e.target.value)} placeholder="Product designer & founder" />
                </StepField>
              </div>
              <div className="grid gap-2">
                <span className="text-muted-foreground text-xs font-medium">Quick pick your role</span>
                <div className="grid gap-2 sm:grid-cols-2">
                  {roleCards.map((rc) => {
                    const active = draft.role === rc.value
                    return (
                      <button
                        key={rc.value}
                        type="button"
                        onClick={() => setText("role", rc.value)}
                        className={cn(
                          "rounded-xl border p-3 text-left transition-colors",
                          active ? "border-foreground bg-secondary/60 ring-1 ring-foreground/30" : "bg-muted/25 hover:bg-accent/50",
                        )}
                      >
                        <p className="text-xs font-semibold">{rc.value}</p>
                        <p className="text-muted-foreground mt-0.5 text-[0.6875rem]">{rc.desc}</p>
                      </button>
                    )
                  })}
                </div>
              </div>
              <div className="grid gap-2">
                <StepField id="profile-audience" label="Typical audience" value={draft.typicalAudience} max={limits.short} error={fieldErrors.typicalAudience}>
                  <Input id="profile-audience" value={draft.typicalAudience} onChange={(e) => setText("typicalAudience", e.target.value)} placeholder="Small shop owners and repeat customers" />
                </StepField>
                <PresetRow label="Audience suggestions" presets={audiencePresets} value={draft.typicalAudience} onSelect={(v) => setText("typicalAudience", v)} />
              </div>
              <div className="grid gap-2">
                <StepField id="profile-context" label="Personal and project context" value={draft.generalContext} max={limits.long} error={fieldErrors.generalContext}>
                  <Textarea
                    id="profile-context"
                    rows={3}
                    value={draft.generalContext}
                    onChange={(e) => setText("generalContext", e.target.value)}
                    placeholder="Pick starters below or write custom goals and constraints."
                  />
                </StepField>
                <MultiChipRow presets={contextStarterPresets} value={draft.generalContext} onChange={(v) => setText("generalContext", v)} />
              </div>
            </div>
          )}

          {step === 1 && (
            <div className="grid gap-4">
              <div className="grid gap-2">
                <StepField id="profile-tone" label="Writing tone" value={draft.writingTone} max={limits.short} error={fieldErrors.writingTone}>
                  <Input id="profile-tone" value={draft.writingTone} onChange={(e) => setText("writingTone", e.target.value)} placeholder="Warm, clear, and concrete" />
                </StepField>
                <PresetRow label="Tone suggestions" presets={tonePresets} value={draft.writingTone} onSelect={(v) => setText("writingTone", v)} />
              </div>

              <div className="grid gap-4 sm:grid-cols-2">
                <div className="grid gap-2">
                  <Label>Conciseness</Label>
                  <ChoiceChips label="Conciseness" options={concisenessOptions} value={draft.conciseness} onChange={(v) => setText("conciseness", v)} />
                  <FieldError message={fieldErrors.conciseness} />
                </div>
                <div className="grid gap-2">
                  <Label>Formality</Label>
                  <ChoiceChips label="Formality" options={formalityOptions} value={draft.formality} onChange={(v) => setText("formality", v)} />
                  <FieldError message={fieldErrors.formality} />
                </div>
              </div>

              <div className="bg-muted/35 grid gap-1.5 rounded-xl border p-3.5 text-xs">
                <span className="text-muted-foreground flex items-center gap-1.5 font-medium">
                  <Sparkle className="size-3.5" aria-hidden /> Live Observer voice preview
                </span>
                <p className="text-pretty italic">
                  {draft.conciseness === "brief"
                    ? `"Use a single primary action on Home. Tone: ${draft.writingTone || "Direct"}."`
                    : draft.conciseness === "thorough"
                      ? `"Recommend keeping Home focused on one primary action with clear helper text (${draft.writingTone || "Balanced"}, ${draft.formality || "neutral"} tone) so first-time visitors finish without guessing."`
                      : `"Keep Home clean with one clear main button (${draft.writingTone || "Warm & clear"} · ${draft.formality || "neutral"})."`}
                </p>
              </div>

              <div className="grid gap-2">
                <StepField id="profile-formatting" label="Formatting preferences" value={draft.formattingNotes} max={limits.long} error={fieldErrors.formattingNotes}>
                  <Textarea
                    id="profile-formatting"
                    rows={2}
                    value={draft.formattingNotes}
                    onChange={(e) => setText("formattingNotes", e.target.value)}
                    placeholder="Toggle chips below or type custom formatting guidance."
                  />
                </StepField>
                <MultiChipRow presets={formattingPresets} value={draft.formattingNotes} onChange={(v) => setText("formattingNotes", v)} />
              </div>

              <StepField id="profile-sample" label="Optional sample in your voice" value={draft.writingSample} max={limits.sample} error={fieldErrors.writingSample}>
                <Textarea
                  id="profile-sample"
                  rows={3}
                  value={draft.writingSample}
                  onChange={(e) => setText("writingSample", e.target.value)}
                  placeholder="Paste a short note, project copy, or feedback example showing how you write."
                />
              </StepField>
            </div>
          )}

          {step === 2 && (
            <div className="grid gap-4">
              <div className="grid gap-2">
                <StepField id="profile-tradeoff" label="Default tradeoff priority" value={draft.tradeoffPriority} max={limits.short} error={fieldErrors.tradeoffPriority}>
                  <Input id="profile-tradeoff" value={draft.tradeoffPriority} onChange={(e) => setText("tradeoffPriority", e.target.value)} placeholder="Simplicity and polish first" />
                </StepField>
                <PresetRow label="Tradeoff priority presets" presets={tradeoffPresets} value={draft.tradeoffPriority} onSelect={(v) => setText("tradeoffPriority", v)} />
              </div>

              <div className="grid gap-2">
                <StepField id="profile-heuristics" label="Way of thinking and decision habits" value={draft.decisionHeuristics} max={limits.long} error={fieldErrors.decisionHeuristics}>
                  <Textarea
                    id="profile-heuristics"
                    rows={2}
                    value={draft.decisionHeuristics}
                    onChange={(e) => setText("decisionHeuristics", e.target.value)}
                    placeholder="Select habits below or add your own."
                  />
                </StepField>
                <MultiChipRow presets={heuristicPresets} value={draft.decisionHeuristics} onChange={(v) => setText("decisionHeuristics", v)} />
              </div>

              <div className="grid gap-2">
                <StepField id="profile-nonnegotiables" label="Non-negotiables and pet peeves" value={draft.nonNegotiables} max={limits.long} error={fieldErrors.nonNegotiables}>
                  <Textarea
                    id="profile-nonnegotiables"
                    rows={2}
                    value={draft.nonNegotiables}
                    onChange={(e) => setText("nonNegotiables", e.target.value)}
                    placeholder="Select rules below or add your own."
                  />
                </StepField>
                <MultiChipRow presets={nonNegotiablePresets} value={draft.nonNegotiables} onChange={(v) => setText("nonNegotiables", v)} />
              </div>
            </div>
          )}

          {step === 3 && (
            <div className="grid gap-4">
              <div className="grid gap-2">
                <span className="text-xs font-medium">One-click palette &amp; mood packs</span>
                <div className="grid gap-2 sm:grid-cols-2">
                  {palettePacks.map((pack) => (
                    <button
                      key={pack.name}
                      type="button"
                      onClick={() => {
                        setText("favoriteColors", pack.colors)
                        setText("visualMood", pack.mood)
                      }}
                      className="bg-muted/25 hover:bg-accent/50 flex items-center justify-between gap-3 rounded-xl border p-3 text-left transition-colors"
                    >
                      <div>
                        <p className="text-xs font-semibold">{pack.name}</p>
                        <p className="text-muted-foreground text-[0.6875rem]">{pack.mood}</p>
                      </div>
                      <div className="flex items-center gap-1">
                        {pack.colors.map((hex) => (
                          <span key={hex} className="size-4 rounded-full border" style={{ backgroundColor: hex }} aria-hidden />
                        ))}
                      </div>
                    </button>
                  ))}
                </div>
              </div>

              <div className="grid gap-2">
                <div className="flex items-baseline justify-between gap-2">
                  <Label htmlFor="profile-hex-input">Favorite colors and accents</Label>
                  <span className="text-muted-foreground text-xs tabular-nums">
                    {draft.favoriteColors.length}/{limits.colors}
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  <input
                    type="color"
                    aria-label="Color picker"
                    value={pickerColor}
                    onChange={(e) => {
                      const val = e.target.value.toUpperCase()
                      setPickerColor(val)
                      setColorDraft(val)
                      clearFieldError("favoriteColors")
                    }}
                    className="border-input bg-background h-9 w-11 cursor-pointer rounded-md border p-1"
                  />
                  <Input
                    id="profile-hex-input"
                    value={colorDraft}
                    onChange={(e) => {
                      setColorDraft(e.target.value)
                      clearFieldError("favoriteColors")
                    }}
                    placeholder="#2563EB"
                    className="w-36 font-mono uppercase"
                  />
                  <Button type="button" variant="outline" size="sm" onClick={() => addColor(colorDraft || pickerColor)}>
                    <Plus aria-hidden /> Add color
                  </Button>
                </div>
                <div role="group" aria-label="Preset colors" className="flex flex-wrap items-center gap-1.5 pt-1">
                  {colorPresets.map((hex) => (
                    <button
                      key={hex}
                      type="button"
                      onClick={() => addColor(hex)}
                      aria-label={`Add color ${hex}`}
                      className="border-input hover:border-foreground focus-visible:ring-ring/50 inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-xs outline-none focus-visible:ring-2"
                    >
                      <span className="size-3 rounded-full border" style={{ backgroundColor: hex }} aria-hidden />
                      <span className="font-mono">{hex}</span>
                    </button>
                  ))}
                </div>
                {draft.favoriteColors.length > 0 && (
                  <ul aria-label="Selected favorite colors" className="flex flex-wrap gap-2 pt-1">
                    {draft.favoriteColors.map((hex) => (
                      <li key={hex} className="bg-muted/50 inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs">
                        <span className="size-3.5 rounded-full border" style={{ backgroundColor: hex }} aria-hidden />
                        <span className="font-mono font-medium">{hex}</span>
                        <button
                          type="button"
                          onClick={() => removeColor(hex)}
                          aria-label={`Remove color ${hex}`}
                          className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 rounded-full p-0.5 outline-none focus-visible:ring-2"
                        >
                          <X className="size-3" aria-hidden />
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
                <FieldError message={fieldErrors.favoriteColors} />
              </div>

              <div className="grid gap-2">
                <StepField id="profile-mood" label="Visual mood" value={draft.visualMood} max={limits.short} error={fieldErrors.visualMood}>
                  <Input id="profile-mood" value={draft.visualMood} onChange={(e) => setText("visualMood", e.target.value)} placeholder="Warm editorial with generous whitespace" />
                </StepField>
                <PresetRow label="Visual mood presets" presets={moodPresets} value={draft.visualMood} onSelect={(v) => setText("visualMood", v)} />
              </div>

              <div className="grid gap-2">
                <Label>Preferred theme tone</Label>
                <ChoiceChips label="Preferred theme tone" options={themeToneOptions} value={draft.themeTone} onChange={(v) => setText("themeTone", v)} />
                <FieldError message={fieldErrors.themeTone} />
              </div>
            </div>
          )}

          {step === 4 && (
            <div className="grid gap-4">
              <div className="grid gap-2">
                <StepField id="profile-may-answer" label="Questions Observer may answer for you" value={draft.observerMayAnswer} max={limits.long} error={fieldErrors.observerMayAnswer}>
                  <Textarea
                    id="profile-may-answer"
                    rows={2}
                    value={draft.observerMayAnswer}
                    onChange={(e) => setText("observerMayAnswer", e.target.value)}
                    placeholder="Toggle suggestions below or add custom rules."
                  />
                </StepField>
                <MultiChipRow presets={mayAnswerPresets} value={draft.observerMayAnswer} onChange={(v) => setText("observerMayAnswer", v)} />
              </div>

              <div className="grid gap-2">
                <StepField id="profile-must-wait" label="Topics that should always wait for a person" value={draft.observerMustWait} max={limits.long} error={fieldErrors.observerMustWait}>
                  <Textarea
                    id="profile-must-wait"
                    rows={2}
                    value={draft.observerMustWait}
                    onChange={(e) => setText("observerMustWait", e.target.value)}
                    placeholder="Toggle suggestions below or add custom boundaries."
                  />
                </StepField>
                <MultiChipRow presets={mustWaitPresets} value={draft.observerMustWait} onChange={(v) => setText("observerMustWait", v)} />
              </div>

              <div className="bg-muted/35 grid gap-2 rounded-xl border p-4 text-xs">
                <p className="flex items-center gap-1.5 font-medium">
                  <Sparkle className="size-3.5" aria-hidden /> Observer context summary
                </p>
                <div className="text-muted-foreground flex flex-wrap gap-1.5">
                  {draft.displayName && <Badge variant="secondary">{draft.displayName}</Badge>}
                  {draft.writingTone && <Badge variant="secondary">{draft.writingTone}</Badge>}
                  {draft.tradeoffPriority && <Badge variant="secondary">{draft.tradeoffPriority}</Badge>}
                  {draft.visualMood && <Badge variant="secondary">{draft.visualMood}</Badge>}
                  {draft.favoriteColors.map((hex) => (
                    <Badge key={hex} variant="secondary" className="gap-1 font-mono">
                      <Palette className="size-3" aria-hidden />
                      {hex}
                    </Badge>
                  ))}
                  {!draft.displayName && !draft.writingTone && !draft.tradeoffPriority && !draft.visualMood && draft.favoriteColors.length === 0 && (
                    <span>Fill any sections above to guide how Observer answers open questions.</span>
                  )}
                </div>
              </div>
            </div>
          )}

          {wizardFooter}
        </form>
      </Card>
    </div>
  )
}

export function OnboardingPage() {
  const navigate = useNavigate()
  const session = useApp((s) => s.session)
  const setSession = useApp((s) => s.setSession)
  const setActiveTeam = useApp((s) => s.setActiveTeam)
  const operator = Boolean(session?.signedIn && session.operator)
  const [phase, setPhase] = useState<"connections" | "profile" | "team">(() => (operator ? "connections" : "profile"))
  const [skipping, setSkipping] = useState(false)
  const activePhase = phase === "team" ? "team" : operator ? phase : "profile"

  const goToTeamStep = async () => {
    const home = await fetchHome().catch(() => null)
    if (home && (home.teams?.length ?? 0) === 0) setPhase("team")
    else navigate("/", { replace: true })
  }

  const completeOnboarding = async (toastMsg: string) => {
    setSkipping(true)
    try {
      await api.post("/api/account/onboarding/skip")
      setSession(await api.session())
      toast.success(toastMsg)
      await goToTeamStep()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Could not finish onboarding.")
    } finally {
      setSkipping(false)
    }
  }

  return (
    <div className="bg-background flex min-h-screen w-full flex-col supports-[height:100dvh]:min-h-dvh">
      <header className="flex items-center justify-between gap-4 border-b-2 border-dashed border-plum-rule px-4 py-3 sm:px-8">
        <Brand />
        <div className="flex items-center gap-2">
          {activePhase !== "team" && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              disabled={skipping}
              onClick={() => void completeOnboarding("Skipped for now. Complete setup anytime from Connections or Observer profile.")}
            >
              Skip for now
            </Button>
          )}
          <ThemeSwitch />
        </div>
      </header>
      <main id="main" className="mx-auto w-full max-w-4xl flex-1 px-4 py-6 sm:px-6 sm:py-8">
        <div className="mb-6 space-y-2">
          <p className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium tracking-wide uppercase">
            <UserCircle className="size-4" aria-hidden /> Account setup
          </p>
          <h1 className="text-3xl leading-[1.1] font-semibold sm:text-4xl">
            {activePhase === "team"
              ? "Set up your team"
              : activePhase === "connections"
                ? "Set up your factory"
                : operator
                  ? "Personalize your preferences"
                  : "Finish setting up your account"}
          </h1>
          <p className="text-muted-foreground text-sm text-pretty">
            {activePhase === "team"
              ? "Your account is ready. A team keeps your projects and the people who work on them together. Skip it and set one up later from the team switcher."
              : activePhase === "connections"
                ? "Verify your cloud GitHub SSoT & agy OAuth connections (or local host tools) so your workspace is ready to run, then personalize your preferences."
                : "Share your writing voice, thinking habits, visual taste, and boundaries. Every field is optional and editable later from Observer profile."}
          </p>
        </div>
        {operator && activePhase !== "team" && (
          <nav aria-label="Sign-up setup steps" className="mb-5 grid grid-cols-2 gap-2">
            <button
              type="button"
              aria-current={activePhase === "connections" ? "step" : undefined}
              onClick={() => setPhase("connections")}
              className={cn(
                "focus-visible:ring-ring/50 rounded-lg border px-3 py-2 text-left text-xs font-medium transition-colors outline-none focus-visible:ring-2",
                activePhase === "connections" ? "bg-foreground text-background border-transparent" : "bg-card text-muted-foreground hover:bg-accent hover:text-foreground",
              )}
            >
              1. Connect tools (GitHub, agy, omp, Claude Code)
            </button>
            <button
              type="button"
              aria-current={activePhase === "profile" ? "step" : undefined}
              onClick={() => setPhase("profile")}
              className={cn(
                "focus-visible:ring-ring/50 rounded-lg border px-3 py-2 text-left text-xs font-medium transition-colors outline-none focus-visible:ring-2",
                activePhase === "profile" ? "bg-foreground text-background border-transparent" : "bg-card text-muted-foreground hover:bg-accent hover:text-foreground",
              )}
            >
              2. Personal preferences (optional)
            </button>
          </nav>
        )}
        {activePhase === "team" ? (
          <TeamSetupPanel
            onDone={(slug) => {
              if (slug) setActiveTeam(slug)
              navigate(slug ? `/t/${encodeURIComponent(slug)}/people` : "/", { replace: true })
            }}
          />
        ) : activePhase === "connections" ? (
          <div className="space-y-5">
            <ConnectionsPanel compact />
            <div className="flex flex-wrap items-center justify-between gap-3 border-t pt-4">
              <Button
                type="button"
                variant="outline"
                disabled={skipping}
                onClick={() => void completeOnboarding("Workspace setup finished.")}
              >
                <Check aria-hidden /> Finish setup
              </Button>
              <Button type="button" disabled={skipping} onClick={() => setPhase("profile")}>
                Next: Personal preferences <ArrowRight aria-hidden />
              </Button>
            </div>
          </div>
        ) : (
          <ProfileWizard
            mode="onboarding"
            onSkip={() => void completeOnboarding("Skipped for now. Complete your Observer profile anytime from the account menu.")}
            onComplete={() => void goToTeamStep()}
            skipping={skipping}
            backToConnections={operator ? () => setPhase("connections") : undefined}
          />
        )}
      </main>
      <Toaster />
    </div>
  )
}

export function ProfilePageView() {
  return (
    <PageBody>
      <PageHeader
        title="Observer profile"
        description="Your writing voice, thinking heuristics, favorite colors, and Observer boundaries."
        actions={
          <Link to="/" className="text-muted-foreground hover:text-foreground text-sm underline-offset-4 hover:underline">
            Back to conversations
          </Link>
        }
      />
      <div className="max-w-3xl">
        <ProfileWizard mode="settings" />
      </div>
    </PageBody>
  )
}
