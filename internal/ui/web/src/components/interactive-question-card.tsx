import { ArrowRight, Check, CheckCircle, MagicWand, PencilSimple, Plus, Sparkle } from "@phosphor-icons/react"
import { useState } from "react"

import type { ContextQuestion, MustHaveStatus, QuestionOption } from "@/api/types"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { Spinner } from "@/components/optics/spinner"
import { Input } from "@/components/optics/input"
import { Textarea } from "@/components/optics/textarea"
import { cn } from "@/lib/utils"

const mustHaveLabels: Record<string, string> = {
  goal: "Goal",
  users: "Users",
  pages: "Pages & screens",
  core_journey: "Core journey",
  look: "Look & feel",
  out_of_scope: "Out of scope",
  open_point: "Quick detail",
}

function defaultMultiFor(options: QuestionOption[]): string[] {
  return options.filter((o) => o.recommended).map((o) => o.value || o.label)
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
        { label: "Crisp SaaS Minimal", value: "Clean white surface (#FFFFFF), slate ink (#0F172A), cobalt accent (#2563EB), sans-serif UI", description: "High-contrast modern product clarity", colors: ["#2563EB", "#FFFFFF", "#0F172A"] },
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
      opts.push({ label: "Let me customize this", value: "__custom__", description: "Type your own rule instead" })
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
      opts.push({ label: "Write my own answer", value: "__custom__", description: "Describe it in your own words" })
      return { kind: q.kind ?? "single_choice", options: opts.slice(0, 4) }
    }
  }
}

export function InteractiveQuestionCard({
  questions,
  mustHaves,
  canDecide,
  hasSuggestions,
  disabled,
  sending,
  onSubmitAnswer,
  onDecideForMe,
  onAcceptAll,
}: {
  questions: ContextQuestion[]
  mustHaves?: MustHaveStatus[]
  canDecide: boolean
  hasSuggestions: boolean
  disabled: boolean
  sending: boolean
  onSubmitAnswer: (text: string) => void
  onDecideForMe: () => void
  onAcceptAll: () => void
}) {
  const [step, setStep] = useState(0)
  const [collected, setCollected] = useState<{ label: string; answer: string }[]>([])
  const [selectedMulti, setSelectedMulti] = useState<string[]>(() =>
    questions.length > 0 ? defaultMultiFor(fallbackOptionsFor(questions[0]!).options) : [],
  )
  const [extraItem, setExtraItem] = useState("")
  const [customMode, setCustomMode] = useState(false)
  const [customText, setCustomText] = useState("")

  if (questions.length === 0) return null
  const activeIdx = Math.min(step, questions.length - 1)
  const q = questions[activeIdx]!
  const { kind, options } = fallbackOptionsFor(q)
  const givenCount = mustHaves?.filter((m) => m.given).length ?? 0
  const totalCount = mustHaves?.length ?? 0
  const categoryLabel = mustHaveLabels[q.must_have] ?? q.must_have
  const bestDefault =
    q.recommended?.trim() ||
    options.find((o) => o.recommended && o.value !== "__custom__")?.value ||
    options.find((o) => o.recommended && o.value !== "__custom__")?.label ||
    ""

  const commitQuestionAnswer = (answerValue: string) => {
    const clean = answerValue.trim()
    if (!clean) return
    const nextCollected = [...collected, { label: q.text, answer: clean }]
    if (activeIdx + 1 < questions.length) {
      const nextQ = questions[activeIdx + 1]!
      setCollected(nextCollected)
      setStep(activeIdx + 1)
      setSelectedMulti(defaultMultiFor(fallbackOptionsFor(nextQ).options))
      setExtraItem("")
      setCustomMode(false)
      setCustomText("")
      return
    }
    const payload =
      nextCollected.length === 1
        ? nextCollected[0]!.answer
        : nextCollected.map((item, i) => `${i + 1}. ${item.label}\nAnswer: ${item.answer}`).join("\n\n")
    setCollected([])
    setStep(0)
    setSelectedMulti([])
    setCustomMode(false)
    setCustomText("")
    onSubmitAnswer(payload)
  }

  const toggleMulti = (val: string) => {
    setSelectedMulti((prev) => (prev.includes(val) ? prev.filter((item) => item !== val) : [...prev, val]))
  }

  return (
    <Card className="border-primary/20 bg-card gap-3.5 p-4 sm:p-5" aria-label="Interactive question">
      {mustHaves && mustHaves.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5 border-b pb-2.5">
          {mustHaves.map((mh) => {
            const active = mh.key === q.must_have
            return (
              <Badge
                key={mh.key}
                variant={mh.given ? "default" : active ? "secondary" : "outline"}
                className={cn("gap-1 text-[0.6875rem]", active && !mh.given && "ring-1 ring-primary/50")}
              >
                {mh.given && <Check className="size-3" weight="bold" aria-hidden />}
                <span>{mh.label}</span>
              </Badge>
            )
          })}
        </div>
      )}

      <div className="space-y-1">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium uppercase tracking-wider">
            <Sparkle className="size-3.5" aria-hidden />
            {questions.length > 1
              ? `Question ${activeIdx + 1} of ${questions.length}`
              : totalCount > 0
                ? `Step ${Math.min(givenCount + 1, totalCount)} of ${totalCount}`
                : "Quick question"}
          </span>
          {sending ? (
            <span role="status" className="text-muted-foreground flex items-center gap-1.5 text-xs">
              <Spinner size="size-4" aria-hidden /> Sending answer…
            </span>
          ) : (
            <Badge variant="outline" className="text-[0.6875rem]">{categoryLabel}</Badge>
          )}
        </div>
        <h3 className="text-base font-semibold leading-snug">{q.text}</h3>
        {q.why && <p className="text-muted-foreground text-xs">{q.why}</p>}
      </div>

      {!customMode && kind === "multi_select" && (
        <div className="space-y-2.5">
          <div className="flex flex-wrap gap-2" role="group" aria-label="Select all that apply">
            {options.map((opt) => {
              const val = opt.value || opt.label
              const active = selectedMulti.includes(val)
              return (
                <button
                  key={val}
                  type="button"
                  disabled={disabled}
                  onClick={() => toggleMulti(val)}
                  className={cn(
                    "inline-flex items-center gap-1.5 rounded-full border px-3 py-1.5 text-xs font-medium transition-colors",
                    active ? "bg-primary text-primary-foreground border-transparent" : "bg-muted/40 hover:bg-accent",
                  )}
                >
                  {active && <Check className="size-3" weight="bold" aria-hidden />}
                  <span>{opt.label}</span>
                  {opt.recommended && (
                    <Badge variant={active ? "secondary" : "outline"} className="px-1.5 py-0 text-[0.625rem]">
                      suggested
                    </Badge>
                  )}
                </button>
              )
            })}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Input
              value={extraItem}
              disabled={disabled}
              onChange={(e) => setExtraItem(e.target.value)}
              placeholder="Add another item…"
              className="h-8 flex-1 text-xs"
            />
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={disabled || !extraItem.trim()}
              onClick={() => {
                const v = extraItem.trim()
                if (v && !selectedMulti.includes(v)) setSelectedMulti((prev) => [...prev, v])
                setExtraItem("")
              }}
            >
              <Plus aria-hidden /> Add
            </Button>
            <Button
              type="button"
              size="sm"
              disabled={disabled || selectedMulti.length === 0}
              onClick={() => commitQuestionAnswer(selectedMulti.join("; "))}
            >
              {activeIdx + 1 < questions.length ? "Next question" : "Send selection"} <ArrowRight aria-hidden />
            </Button>
          </div>
        </div>
      )}

      {!customMode && kind === "style_palette" && (
        <div className="grid gap-2 sm:grid-cols-2">
          {options.map((opt) => {
            const val = opt.value || opt.label
            return (
              <button
                key={opt.label}
                type="button"
                disabled={disabled}
                onClick={() => commitQuestionAnswer(val)}
                className="bg-muted/25 hover:bg-accent/60 hover:border-foreground/30 flex flex-col justify-between gap-2 rounded-xl border p-3 text-left transition-colors"
              >
                <div className="flex w-full items-center justify-between gap-2">
                  <span className="text-xs font-semibold">{opt.label}</span>
                  {opt.recommended && <Badge variant="secondary" className="text-[0.625rem]">Recommended</Badge>}
                </div>
                {opt.colors && opt.colors.length > 0 && (
                  <div className="flex items-center gap-1.5">
                    {opt.colors.map((hex) => (
                      <span key={hex} className="size-4 rounded-full border" style={{ backgroundColor: hex }} title={hex} aria-hidden />
                    ))}
                  </div>
                )}
                {opt.description && <p className="text-muted-foreground line-clamp-2 text-[0.75rem]">{opt.description}</p>}
              </button>
            )
          })}
        </div>
      )}

      {!customMode && kind !== "multi_select" && kind !== "style_palette" && (
        <div className="grid gap-2 sm:grid-cols-2">
          {options.map((opt) => {
            const val = opt.value || opt.label
            return (
              <button
                key={opt.label}
                type="button"
                disabled={disabled}
                onClick={() => {
                  if (val === "__custom__") {
                    setCustomMode(true)
                    return
                  }
                  commitQuestionAnswer(val)
                }}
                className="bg-muted/25 hover:bg-accent/60 hover:border-foreground/30 flex flex-col justify-between gap-1 rounded-xl border p-3 text-left transition-colors"
              >
                <div className="flex w-full items-center justify-between gap-2">
                  <span className="text-xs font-semibold">{opt.label}</span>
                  {opt.recommended && <Badge variant="secondary" className="text-[0.625rem]">Recommended</Badge>}
                </div>
                {opt.description && <p className="text-muted-foreground line-clamp-2 text-[0.75rem]">{opt.description}</p>}
              </button>
            )
          })}
        </div>
      )}

      {customMode && (
        <div className="grid gap-2">
          <Textarea
            rows={2}
            value={customText}
            disabled={disabled}
            onChange={(e) => setCustomText(e.target.value)}
            placeholder="Write your own answer here…"
            className="text-sm"
          />
          <div className="flex flex-wrap items-center justify-end gap-2">
            <Button type="button" size="sm" variant="ghost" disabled={disabled} onClick={() => setCustomMode(false)}>
              Back to suggestions
            </Button>
            <Button
              type="button"
              size="sm"
              disabled={disabled || !customText.trim()}
              onClick={() => commitQuestionAnswer(customText)}
            >
              {activeIdx + 1 < questions.length ? "Next question" : "Send answer"} <ArrowRight aria-hidden />
            </Button>
          </div>
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-2.5">
        <div className="flex flex-wrap items-center gap-2">
          {!customMode && (
            <Button type="button" size="xs" variant="ghost" disabled={disabled} onClick={() => setCustomMode(true)}>
              <PencilSimple aria-hidden /> Write custom answer
            </Button>
          )}
          {(bestDefault || canDecide) && (
            <Button
              type="button"
              size="xs"
              variant="secondary"
              disabled={disabled}
              onClick={() => (bestDefault ? commitQuestionAnswer(bestDefault) : onDecideForMe())}
            >
              <MagicWand aria-hidden /> Not sure — pick best default
            </Button>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {hasSuggestions && questions.length > 1 && (
            <Button type="button" size="xs" variant="outline" disabled={disabled} onClick={onAcceptAll}>
              <CheckCircle aria-hidden /> Accept all suggestions
            </Button>
          )}
        </div>
      </div>
    </Card>
  )
}
