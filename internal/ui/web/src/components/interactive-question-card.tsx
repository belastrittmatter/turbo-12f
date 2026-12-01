import { ArrowLeft, ArrowRight, Check, CheckCircle, MagicWand, PencilSimple, Sparkle } from "@phosphor-icons/react"
import { useEffect, useRef, useState } from "react"

import type { ContextQuestion, QuestionOption } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Spinner } from "@/components/optics/spinner"
import { Textarea } from "@/components/optics/textarea"
import { optionLetter, optionValue } from "@/components/qa-history"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

const mustHaveLabels: Record<string, string> = {
  goal: "Goal",
  users: "Users",
  pages: "Pages & screens",
  core_journey: "Core journey",
  look: "Look & feel",
  out_of_scope: "Out of scope",
  open_point: "Quick detail",
}

function fallbackOptionsFor(q: ContextQuestion): { kind: NonNullable<ContextQuestion["kind"]>; options: QuestionOption[] } {
  if (q.options && q.options.length > 0) {
    return { kind: q.kind ?? "single_choice", options: q.options }
  }
  const rec = q.recommended?.trim()
  switch (q.must_have) {
    case "look": {
      const base: QuestionOption[] = []
      if (rec) {
        base.push({ label: "Recommended look", value: rec, description: rec, recommended: true, colors: ["#2563EB", "#F8FAFC", "#0F172A"] })
      }
      base.push(
        { label: "Warm & Editorial", value: "Warm cream paper surface (#FCF8F2), dark espresso ink (#292524), terracotta accent (#D97706), generous serif headings", description: "Calm serif headings and warm paper tones", colors: ["#D97706", "#FCF8F2", "#292524"] },
        { label: "Crisp SaaS Minimal", value: "Clean white surface (#FFFFFF), slate ink (#0F172A), cobalt accent (#2563EB), sans-serif UI", description: "High-contrast modern project clarity", colors: ["#2563EB", "#FFFFFF", "#0F172A"] },
        { label: "Bold Dark Studio", value: "Deep charcoal surface (#09090B), crisp white text (#FAFAFA), emerald accent (#10B981)", description: "High-contrast dark aesthetic", colors: ["#10B981", "#09090B", "#FAFAFA"] },
      )
      return { kind: q.kind ?? "style_palette", options: base.slice(0, 4) }
    }
    case "pages": {
      const parts = rec ? rec.split(/[;.\n]+/).map((s) => s.trim()).filter(Boolean) : ["Home overview", "Main workspace", "Detail view", "Settings"]
      const opts: QuestionOption[] = parts.slice(0, 4).map((p, idx) => ({ label: p, value: p, recommended: idx === 0 }))
      return { kind: q.kind ?? "multi_select", options: opts }
    }
    case "out_of_scope": {
      const parts = rec ? rec.split(/[;.\n]+/).map((s) => s.trim()).filter(Boolean) : ["Online payments / billing", "Native mobile apps", "Multi-tenant admin roles"]
      const opts: QuestionOption[] = parts.slice(0, 4).map((p, idx) => ({ label: p, value: p, recommended: idx === 0 }))
      return { kind: q.kind ?? "multi_select", options: opts }
    }
    case "open_point": {
      const opts: QuestionOption[] = []
      if (rec) {
        opts.push({ label: "Accept suggestion", value: rec, description: rec, recommended: true })
      }
      return { kind: q.kind ?? "yes_no", options: opts }
    }
    default: {
      const opts: QuestionOption[] = []
      if (rec) {
        opts.push({ label: "Use recommended", value: rec, description: rec, recommended: true })
      }
      if (q.must_have === "users") {
        opts.push(
          { label: "Solo creator & visitors", value: "Used by public visitors to browse and by one owner/creator to manage content" },
          { label: "Team & workspace members", value: "Signed-in team members collaborating together in a shared workspace" },
        )
      } else if (q.must_have === "core_journey") {
        opts.push(
          { label: "Browse, filter & inspect", value: "Visitor opens the main page, filters items, and views details from start to finish" },
          { label: "Create, edit & complete", value: "User opens the workspace, adds an item, updates its status, and sees live confirmation" },
        )
      }
      return { kind: q.kind ?? "single_choice", options: opts.slice(0, 4) }
    }
  }
}


type Entry = { picked: string[]; custom: string }

const emptyEntry: Entry = { picked: [], custom: "" }

const questionKey = (q: ContextQuestion, i: number): string => q.id ?? `${i}:${q.text}`

function answerOf(kind: string, e: Entry): string {
  const custom = e.custom.trim()
  if (kind === "multi_select") return [...e.picked, ...(custom ? [custom] : [])].join("; ")
  return custom || e.picked[0] || ""
}

function initialEntry(q: ContextQuestion): Entry {
  const { kind, options } = fallbackOptionsFor(q)
  return kind === "multi_select" ? { picked: options.filter((o) => o.recommended).map(optionValue), custom: "" } : emptyEntry
}

function isEditable(t: EventTarget | null): boolean {
  if (!(t instanceof HTMLElement)) return false
  return t.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(t.tagName)
}

/** The text sent to the factory: one numbered block per question, so each answer stays with its question. */
export function batchAnswerText(items: { question: string; answer: string }[]): string {
  return items.map((it, i) => `${i + 1}. ${it.question}\nAnswer: ${it.answer}`).join("\n\n")
}

export function InteractiveQuestionCard({
  questions,
  canDecide,
  hasSuggestions,
  disabled,
  sending,
  onSubmitAnswer,
  onDecideForMe,
  onAcceptAll,
}: {
  questions: ContextQuestion[]
  canDecide: boolean
  hasSuggestions: boolean
  disabled: boolean
  sending: boolean
  onSubmitAnswer: (text: string) => void
  onDecideForMe: () => void
  onAcceptAll: () => void
}) {
  const total = questions.length
  const [step, setStep] = useState(0)
  const [entries, setEntries] = useState<Record<string, Entry>>({})

  const resolved = questions.map((q, i) => {
    const { kind, options } = fallbackOptionsFor(q)
    const entry = entries[questionKey(q, i)] ?? initialEntry(q)
    return { q, kind, options, entry, answer: answerOf(kind, entry) }
  })
  const answered = resolved.filter((r) => r.answer !== "").length
  const reviewing = total > 1 && step >= total
  const at = Math.min(step, total - 1)
  const current = resolved[at]

  const submit = (override?: { index: number; answer: string }) => {
    if (disabled || sending) return
    const items = resolved.map((r, i) => ({ question: r.q.text, answer: override && override.index === i ? override.answer : r.answer }))
    if (items.some((it) => it.answer.trim() === "")) return
    onSubmitAnswer(batchAnswerText(items))
  }

  const advance = (override?: { index: number; answer: string }) => {
    if (total === 1) return submit(override)
    setStep((s) => Math.min(s + 1, total))
  }

  const update = (index: number, next: Entry) => setEntries((prev) => ({ ...prev, [questionKey(questions[index]!, index)]: next }))

  const pick = (index: number, optIndex: number) => {
    const r = resolved[index]
    const opt = r?.options[optIndex]
    if (!r || !opt || disabled) return
    const value = optionValue(opt)
    if (r.kind === "multi_select") {
      const picked = r.entry.picked.includes(value) ? r.entry.picked.filter((p) => p !== value) : [...r.entry.picked, value]
      update(index, { ...r.entry, picked })
      return
    }
    update(index, { picked: [value], custom: "" })
    advance({ index, answer: value })
  }

  const takeDefault = (index: number) => {
    const r = resolved[index]
    if (!r) return
    const best =
      r.q.recommended?.trim() ||
      (() => {
        const o = r.options.find((opt) => opt.recommended)
        return o ? optionValue(o) : ""
      })()
    if (!best) {
      onDecideForMe()
      return
    }
    const asOption = r.options.find((o) => optionValue(o) === best)
    update(index, r.kind === "multi_select" ? { picked: asOption ? [best] : [], custom: asOption ? "" : best } : asOption ? { picked: [best], custom: "" } : { picked: [], custom: best })
    advance({ index, answer: best })
  }

  const goBack = () => setStep((s) => Math.max(0, s - 1))
  const canForward = !reviewing && total > 1 && Boolean(current?.answer)
  const goForward = () => {
    if (canForward) setStep((s) => Math.min(total, s + 1))
  }

  const keys = useRef({ pick, goBack, goForward, reviewing, disabled, at })
  useEffect(() => {
    keys.current = { pick, goBack, goForward, reviewing, disabled, at }
  })
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const k = keys.current
      if (e.defaultPrevented || e.metaKey || e.ctrlKey || e.altKey || isEditable(e.target) || k.disabled) return
      if (e.key === "ArrowLeft") {
        e.preventDefault()
        k.goBack()
      } else if (e.key === "ArrowRight") {
        e.preventDefault()
        k.goForward()
      } else if (!k.reviewing && /^[1-9]$/.test(e.key)) {
        e.preventDefault()
        k.pick(k.at, Number(e.key) - 1)
      }
    }
    document.addEventListener("keydown", onKey)
    return () => document.removeEventListener("keydown", onKey)
  }, [])

  if (total === 0 || !current) return null
  const category = mustHaveLabels[current.q.must_have] ?? current.q.must_have
  const allowCustom = current.q.allow_custom !== false
  const multi = current.kind === "multi_select"

  return (
    <Card className="border-border bg-card gap-4 p-4 sm:p-5" aria-label="Interactive question">
      <div className="space-y-2.5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-muted-foreground flex items-center gap-2 text-xs font-medium">
            <Sparkle className="size-3.5" aria-hidden />
            {reviewing ? "Review your answers" : `Q${at + 1}`}
            {!reviewing && (
              <Badge variant="outline" className="text-[0.6875rem] normal-case">
                {category}
              </Badge>
            )}
          </span>
          {sending ? (
            <span role="status" className="text-muted-foreground flex items-center gap-1.5 text-xs">
              <Spinner size="size-4" aria-hidden /> Sending answers…
            </span>
          ) : total > 1 ? (
            <span className="text-muted-foreground text-xs font-medium tabular-nums" aria-live="polite">
              {reviewing ? `${answered} / ${total} answered` : `(${at + 1} / ${total})`}
            </span>
          ) : null}
        </div>
        {total > 1 && (
          <ol className="flex gap-1.5" aria-label="Questions">
            {resolved.map((r, i) => (
              <li key={questionKey(r.q, i)} className="min-w-0 flex-1">
                <button
                  type="button"
                  aria-label={`Go to question ${i + 1}${r.answer ? " (answered)" : ""}`}
                  aria-current={!reviewing && i === at ? "step" : undefined}
                  onClick={() => setStep(i)}
                  className={cn(
                    "focus-visible:ring-ring/50 block h-1.5 w-full rounded-full outline-none transition-colors focus-visible:ring-2",
                    r.answer ? "bg-foreground" : "bg-muted-foreground/25",
                    !reviewing && i === at && "ring-primary/40 ring-2 ring-offset-1 ring-offset-card",
                  )}
                />
              </li>
            ))}
          </ol>
        )}
      </div>

      {reviewing ? (
        <ul className="divide-y rounded-xl border" aria-label="Your answers">
          {resolved.map((r, i) => (
            <li key={questionKey(r.q, i)} className="flex items-start gap-3 px-3 py-2.5">
              <span className="bg-muted text-muted-foreground mt-0.5 grid h-5 min-w-7 shrink-0 place-items-center rounded-md px-1 text-[0.6875rem] font-semibold tabular-nums">Q{i + 1}</span>
              <div className="min-w-0 flex-1 space-y-0.5">
                <p className="text-muted-foreground text-xs text-pretty">{r.q.text}</p>
                {r.answer ? <p className="text-sm font-medium break-words whitespace-pre-wrap">{r.answer}</p> : <p className="text-danger text-sm">Needs an answer</p>}
              </div>
              <Button type="button" size="xs" variant="ghost" disabled={disabled} onClick={() => setStep(i)}>
                <PencilSimple aria-hidden /> Edit
              </Button>
            </li>
          ))}
        </ul>
      ) : (
        <>
          <div className="space-y-1">
            <h3 className="text-base leading-snug font-semibold text-pretty">{current.q.text}</h3>
            {current.q.why && <p className="text-muted-foreground text-xs">{current.q.why}</p>}
          </div>

          {current.options.length > 0 && (
            <div className="grid gap-2 sm:grid-cols-2" role="group" aria-label={multi ? "Select all that apply" : "Choose one"}>
              {current.options.map((opt, i) => {
                const value = optionValue(opt)
                const picked = current.entry.picked.includes(value)
                return (
                  <button
                    key={`${i}-${opt.label}`}
                    type="button"
                    disabled={disabled}
                    aria-pressed={picked}
                    onClick={() => pick(at, i)}
                    className={cn(
                      "focus-visible:ring-ring/50 flex items-start gap-2.5 rounded-xl border p-3 text-left outline-none transition-colors focus-visible:ring-2 disabled:opacity-60",
                      picked ? "border-foreground/60 bg-secondary" : "bg-muted/25 hover:bg-accent/60 hover:border-foreground/30",
                    )}
                  >
                    <span className={cn("grid size-6 shrink-0 place-items-center rounded-md text-xs font-semibold", picked ? "bg-foreground text-background" : "bg-muted text-muted-foreground")}>
                      {picked ? <Check className="size-3.5" weight="bold" aria-hidden /> : optionLetter(i)}
                    </span>
                    <span className="grid min-w-0 flex-1 gap-1">
                      <span className="flex flex-wrap items-center gap-1.5">
                        <span className="text-sm font-semibold">{opt.label}</span>
                        {opt.recommended && (
                          <Badge variant="secondary" className="text-[0.625rem]">
                            Recommended
                          </Badge>
                        )}
                      </span>
                      {opt.colors && opt.colors.length > 0 && (
                        <span className="flex items-center gap-1.5">
                          {opt.colors.map((hex) => (
                            <Tip key={hex} label={hex}>
                              <span className="size-4 rounded-full border" style={{ backgroundColor: hex }} aria-hidden />
                            </Tip>
                          ))}
                        </span>
                      )}
                      {opt.description && <span className="text-muted-foreground line-clamp-3 text-xs">{opt.description}</span>}
                    </span>
                    <kbd aria-hidden className="text-muted-foreground bg-background mt-0.5 hidden h-5 min-w-5 shrink-0 place-items-center rounded border px-1 font-mono text-[0.625rem] sm:grid">
                      {i + 1}
                    </kbd>
                  </button>
                )
              })}
            </div>
          )}

          {allowCustom && (
            <div className="grid gap-1.5">
              <label htmlFor="question-custom" className="text-muted-foreground text-xs font-medium">
                {current.options.length > 0 ? (multi ? "Add your own" : "Or write your own answer") : "Your answer"}
              </label>
              <Textarea
                id="question-custom"
                rows={2}
                value={current.entry.custom}
                disabled={disabled}
                onChange={(e) => update(at, multi ? { ...current.entry, custom: e.target.value } : { picked: [], custom: e.target.value })}
                onKeyDown={(e) => {
                  if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing) return
                  e.preventDefault()
                  if (answerOf(current.kind, current.entry) !== "") advance()
                }}
                placeholder="Type it here. Enter to continue."
                className="min-h-10 text-sm"
              />
            </div>
          )}
        </>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
        <div className="flex flex-wrap items-center gap-2">
          {total > 1 && (
            <Button type="button" size="sm" variant="outline" disabled={disabled || step === 0} onClick={goBack}>
              <ArrowLeft aria-hidden /> Back
            </Button>
          )}
          {!reviewing && (current.q.recommended?.trim() || current.options.some((o) => o.recommended) || canDecide) && (
            <Button type="button" size="xs" variant="secondary" disabled={disabled} onClick={() => takeDefault(at)}>
              <MagicWand aria-hidden /> Not sure — pick best default
            </Button>
          )}
          {hasSuggestions && total > 1 && (
            <Button type="button" size="xs" variant="ghost" disabled={disabled} onClick={onAcceptAll}>
              <CheckCircle aria-hidden /> Accept all suggestions
            </Button>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {total > 1 && !reviewing && (
            <span className="text-muted-foreground hidden text-[0.6875rem] sm:inline">1–9 pick · ← → move</span>
          )}
          {reviewing ? (
            <Button type="button" size="sm" disabled={disabled || sending || answered < total} aria-busy={sending} onClick={() => submit()}>
              {sending ? <Spinner size="size-4" aria-hidden /> : <CheckCircle aria-hidden />} Send all {total} answers
            </Button>
          ) : total === 1 ? (
            multi || allowCustom ? (
              <Button type="button" size="sm" disabled={disabled || sending || current.answer === ""} onClick={() => submit()}>
                Send answer <ArrowRight aria-hidden />
              </Button>
            ) : null
          ) : (
            <Button type="button" size="sm" disabled={disabled || !canForward} onClick={goForward}>
              {step === total - 1 ? "Review answers" : "Next"} <ArrowRight aria-hidden />
            </Button>
          )}
        </div>
      </div>
    </Card>
  )
}
