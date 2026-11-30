import { ArrowLeft, Check, WarningCircle } from "@phosphor-icons/react"
import { useEffect, useId, useState, type FormEvent, type ReactNode } from "react"

import { ApiError, api } from "@/api/client"
import type { ProfileResponse, UserProfile } from "@/api/types"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { toast } from "@/components/optics/sonner"
import { Textarea } from "@/components/optics/textarea"
import { ErrorState, PageSkeleton } from "@/components/page"
import { useApp } from "@/lib/store"
import { cn } from "@/lib/utils"

const defaultLimits = { short: 120, long: 600, learned: 240 }

const tradeoffs = ["Simple over feature-rich", "Fast over polished", "Polished over fast", "Cheap over complete", "Safe over new"]

const risks = [
  { value: "careful", label: "Careful", hint: "Takes the safe option and asks before anything hard to undo." },
  { value: "balanced", label: "Balanced", hint: "Moves on routine things and asks about costly ones." },
  { value: "bold", label: "Bold", hint: "Moves fast and fixes forward; asks only about what cannot be undone." },
] as const

const askStyles = [
  { value: "recommend", label: "One recommendation", hint: "Tell me what you suggest and I will approve it." },
  { value: "options", label: "The options", hint: "Show me the choices and let me pick." },
  { value: "rarely", label: "Only when it matters", hint: "Decide the small things for me and ask about the big ones." },
] as const

const fields = [
  "displayName",
  "role",
  "tradeoffPriority",
  "riskTolerance",
  "askStyle",
  "alwaysAccept",
  "nonNegotiables",
  "observerMayAnswer",
  "observerMustWait",
  "generalContext",
] as const

type Draft = Required<Pick<UserProfile, (typeof fields)[number]>>

const standards: { key: keyof Draft; label: string; hint: string }[] = [
  { key: "alwaysAccept", label: "What you always accept", hint: "Sensible defaults, small copy changes, the simpler layout…" },
  { key: "nonNegotiables", label: "What you never accept", hint: "Losing data, fake placeholder text, a change nobody asked for…" },
  { key: "observerMustWait", label: "What should always wait for you", hint: "Prices, billing, anything a customer will see first…" },
  { key: "observerMayAnswer", label: "What the Observer may answer for you", hint: "Wording, colours, naming, small layout choices…" },
  { key: "generalContext", label: "Anything else it should know", hint: "Who you build for, what you care about most…" },
]

const emptyDraft = (p?: UserProfile): Draft => ({
  displayName: p?.displayName ?? "",
  role: p?.role ?? "",
  tradeoffPriority: p?.tradeoffPriority ?? "",
  riskTolerance: p?.riskTolerance ?? "",
  askStyle: p?.askStyle ?? "",
  alwaysAccept: p?.alwaysAccept ?? "",
  nonNegotiables: p?.nonNegotiables ?? "",
  observerMayAnswer: p?.observerMayAnswer ?? "",
  observerMustWait: p?.observerMustWait ?? "",
  generalContext: p?.generalContext ?? "",
})

function FieldError({ message }: { message?: string }) {
  if (!message) return null
  return (
    <p role="alert" className="text-danger text-xs">
      {message}
    </p>
  )
}

/** A group of choices where one is picked: real radio inputs, so the arrow keys and screen readers work. */
function Choice({
  name,
  legend,
  options,
  value,
  onChange,
}: {
  name: string
  legend: string
  options: readonly { value: string; label: string; hint: string }[]
  value: string
  onChange: (v: string) => void
}) {
  return (
    <fieldset className="grid gap-2">
      <legend className="mb-1 text-sm font-medium">{legend}</legend>
      <div className="grid gap-2 sm:grid-cols-3">
        {options.map((o) => (
          <label
            key={o.value}
            className="has-[:focus-visible]:ring-ring/50 has-[:checked]:border-primary has-[:checked]:bg-primary/5 hover:bg-accent/40 block cursor-pointer rounded-lg border p-3 transition-colors has-[:focus-visible]:ring-2"
          >
            <input type="radio" name={name} value={o.value} checked={value === o.value} onChange={() => onChange(o.value)} className="sr-only" />
            <span className="flex items-center gap-1.5 text-sm font-medium">
              {value === o.value && <Check className="text-primary size-3.5" weight="bold" aria-hidden />}
              {o.label}
            </span>
            <span className="text-muted-foreground mt-1 block text-xs text-pretty">{o.hint}</span>
          </label>
        ))}
      </div>
    </fieldset>
  )
}

function Field({ id, label, hint, value, max, error, children }: { id: string; label: string; hint?: string; value: string; max: number; error?: string; children: ReactNode }) {
  const count = [...value.trim()].length
  return (
    <div className="grid gap-1.5">
      <div className="flex items-baseline justify-between gap-2">
        <Label htmlFor={id}>{label}</Label>
        {count > max * 0.8 && (
          <span className={cn("text-xs tabular-nums", count > max ? "text-danger font-medium" : "text-muted-foreground")}>
            {count}/{max}
          </span>
        )}
      </div>
      {children}
      {hint && !error && <p className="text-muted-foreground text-xs">{hint}</p>}
      <FieldError message={error} />
    </div>
  )
}

/**
 * The few answers that let the Observer stand in for a person: how they weigh trade-offs, how much risk is fine, how they
 * like to be asked. Everything else is optional and folded away. The rest the Observer learns from their own answers.
 */
export function ProfileForm({
  mode,
  onSaved,
  skipping = false,
  onBack,
  children,
}: {
  mode: "onboarding" | "settings"
  onSaved?: () => void
  skipping?: boolean
  onBack?: () => void
  children?: ReactNode
}) {
  const setSession = useApp((s) => s.setSession)
  const base = useId()
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState<ApiError | null>(null)
  const [warning, setWarning] = useState("")
  const [limits, setLimits] = useState(defaultLimits)
  const [draft, setDraft] = useState(() => emptyDraft())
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

  const set = <K extends keyof Draft>(key: K, value: Draft[K]) => {
    setDraft((prev) => ({ ...prev, [key]: value }))
    setSubmitError("")
    setFieldErrors((prev) => {
      if (!prev[key]) return prev
      const next = { ...prev }
      delete next[key]
      return next
    })
  }

  const save = async (e: FormEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    for (const key of fields) {
      const max = ["alwaysAccept", "nonNegotiables", "observerMayAnswer", "observerMustWait", "generalContext"].includes(key) ? limits.long : limits.short
      if ([...draft[key].trim()].length > max) errs[key] = `Keep under ${max} characters.`
    }
    if (Object.keys(errs).length > 0) {
      setFieldErrors(errs)
      setSubmitError("Fix the highlighted fields before saving.")
      return
    }
    setSaving(true)
    setSubmitError("")
    try {
      await api.post("/api/account/profile", draft)
      setSession(await api.session())
      toast.success("Observer profile saved.")
      onSaved?.()
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.fields) setFieldErrors(err.fields)
        setSubmitError(err.message)
      } else {
        setSubmitError("Could not save your profile.")
      }
    } finally {
      setSaving(false)
    }
  }

  if (loading) return <PageSkeleton rows={3} />
  if (loadError)
    return (
      <ErrorState
        error={loadError}
        onRetry={() => {
          setLoading(true)
          setLoadError(null)
          setReloadGen((n) => n + 1)
        }}
      />
    )

  const holds = standards.some((s) => draft[s.key].trim() !== "")
  return (
    <form onSubmit={(e) => void save(e)} className="space-y-9">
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

      <section aria-labelledby={`${base}-decide`} className="space-y-6">
        <div>
          <h2 id={`${base}-decide`} className="text-lg font-semibold">
            How you decide
          </h2>
          <p className="text-muted-foreground mt-1 text-sm text-pretty">Three answers cover most routine questions. Skip any you are unsure about.</p>
        </div>

        <div className="grid gap-3">
          <Field id={`${base}-tradeoff`} label="When there is a trade-off, what wins?" value={draft.tradeoffPriority} max={limits.short} error={fieldErrors.tradeoffPriority}>
            <div role="group" aria-label="Common trade-offs" className="flex flex-wrap gap-2">
              {tradeoffs.map((t) => (
                <Button
                  key={t}
                  type="button"
                  size="sm"
                  variant={draft.tradeoffPriority === t ? "selected" : "outline"}
                  aria-pressed={draft.tradeoffPriority === t}
                  onClick={() => set("tradeoffPriority", draft.tradeoffPriority === t ? "" : t)}
                >
                  {t}
                </Button>
              ))}
            </div>
            <Input id={`${base}-tradeoff`} value={draft.tradeoffPriority} onChange={(e) => set("tradeoffPriority", e.target.value)} placeholder="Or say it your way" />
          </Field>
        </div>

        <Choice
          name={`${base}-risk`}
          legend="How much risk is okay?"
          options={risks}
          value={draft.riskTolerance}
          onChange={(v) => set("riskTolerance", v as Draft["riskTolerance"])}
        />
        <FieldError message={fieldErrors.riskTolerance} />
        <Choice name={`${base}-ask`} legend="How do you like to be asked?" options={askStyles} value={draft.askStyle} onChange={(v) => set("askStyle", v as Draft["askStyle"])} />
        <FieldError message={fieldErrors.askStyle} />
      </section>

      <details className="group" open={holds || Object.keys(fieldErrors).some((k) => standards.some((s) => s.key === k))}>
        <summary className="focus-visible:ring-ring/50 -mx-1 flex cursor-pointer list-none items-center justify-between rounded-md px-1 py-1 text-lg font-semibold outline-none focus-visible:ring-2 [&::-webkit-details-marker]:hidden">
          <span>
            Your rules <span className="text-muted-foreground text-sm font-normal">optional</span>
          </span>
          <span className="text-muted-foreground text-sm font-normal group-open:hidden">Add</span>
          <span className="text-muted-foreground hidden text-sm font-normal group-open:inline">Hide</span>
        </summary>
        <div className="mt-5 grid gap-5">
          {standards.map((s) => (
            <Field key={s.key} id={`${base}-${s.key}`} label={s.label} hint={s.hint} value={draft[s.key]} max={limits.long} error={fieldErrors[s.key]}>
              <Textarea id={`${base}-${s.key}`} rows={2} value={draft[s.key]} onChange={(e) => set(s.key, e.target.value as never)} />
            </Field>
          ))}
        </div>
      </details>

      {children}

      <div className="flex flex-wrap items-center justify-between gap-3 border-t pt-4">
        <div className="flex items-center gap-2">
          {onBack && (
            <Button type="button" variant="outline" disabled={busy} onClick={onBack}>
              <ArrowLeft aria-hidden /> Back to connections
            </Button>
          )}
        </div>
        <Button type="submit" disabled={busy}>
          <Check aria-hidden /> {mode === "onboarding" ? "Finish setup" : "Save profile"}
        </Button>
      </div>
    </form>
  )
}
