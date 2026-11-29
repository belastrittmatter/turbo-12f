import { useEffect, useRef, useState, type KeyboardEvent, type SyntheticEvent } from "react"
import { examples, freeTextFlow, lanesFor, mustLabels, specRows, type Flow, type Option, type Question } from "../lib/demo-flows"
import { STEPS, type PipState } from "../lib/factory-script"
import { doc, links } from "../lib/links"
import { Arrow, Check, Sparkle } from "./icons"
import { LanePips } from "./LanePips"
import { useReducedMotion } from "./use-motion"

type Stage = "compose" | "asking" | "spec" | "running"

function Bubble({ who, children }: { who: "you" | "factory"; children: React.ReactNode }) {
  return (
    <div className={`flex ${who === "you" ? "justify-end" : ""}`}>
      <div className={`max-w-[92%] rounded-lg px-3.5 py-2.5 text-sm leading-relaxed ${who === "you" ? "bg-secondary font-serif text-base" : "text-foreground"}`}>{children}</div>
    </div>
  )
}

function OptionChip({ o, on, onClick, kind }: { o: Option; on: boolean; onClick: () => void; kind: Question["kind"] }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-pressed={kind === "multi" ? on : undefined}
      className={`group flex min-h-11 items-center gap-2.5 rounded-lg border px-3.5 py-2 text-left text-sm transition-colors ${on ? "border-primary bg-accent" : "hover:border-plum hover:bg-accent/50"}`}
    >
      {kind === "multi" && (
        <span className={`grid size-4 shrink-0 place-items-center rounded-[4px] border ${on ? "border-primary bg-primary text-primary-foreground" : "border-input"}`}>{on && <Check className="size-3" />}</span>
      )}
      {o.swatch && (
        <span className="flex shrink-0 -space-x-1" aria-hidden="true">
          {o.swatch.map((c) => (
            <span key={c} className="size-4 rounded-full border border-black/30" style={{ background: c }} />
          ))}
        </span>
      )}
      <span className="min-w-0 flex-1">
        {o.label}
        {o.recommended && <span className="text-muted-foreground ml-2 text-xs">Recommended</span>}
      </span>
    </button>
  )
}

function QuestionCard({ q, index, total, onAnswer }: { q: Question; index: number; total: number; onAnswer: (value: string) => void }) {
  const [picked, setPicked] = useState<string[]>(() => (q.kind === "multi" ? q.options.filter((o) => o.recommended).map((o) => o.value) : []))
  const [custom, setCustom] = useState("")
  const rec = q.options.filter((o) => o.recommended)

  const toggle = (v: string) => setPicked((p) => (p.includes(v) ? p.filter((x) => x !== v) : [...p, v]))
  const submitMulti = () => {
    const extra = custom.trim()
    const all = [...picked, ...(extra ? [extra] : [])]
    if (all.length) onAnswer(all.join("; "))
  }
  const submitCustom = (e: SyntheticEvent) => {
    e.preventDefault()
    const extra = custom.trim()
    if (!extra) return
    if (q.kind === "multi") submitMulti()
    else onAnswer(extra)
  }

  return (
    <div className="rounded-xl border p-4 sm:p-5" role="group" aria-label={`Question ${index + 1} of ${total}`}>
      <div className="mb-3 flex items-center gap-2 text-xs">
        <span className="rounded-full border px-2 py-0.5 font-medium">{mustLabels[q.must]}</span>
        <span className="text-muted-foreground tabular-nums">
          Question {index + 1} of {total}
        </span>
      </div>
      <p className="mb-4 text-base font-medium">{q.text}</p>
      <div className="grid gap-2">
        {q.options.map((o) => (
          <OptionChip key={o.value} o={o} kind={q.kind} on={picked.includes(o.value)} onClick={() => (q.kind === "multi" ? toggle(o.value) : onAnswer(o.value))} />
        ))}
      </div>
      <form onSubmit={submitCustom} className="mt-3 flex gap-2">
        <label className="sr-only" htmlFor={`own-${index}`}>
          Write your own answer
        </label>
        <input
          id={`own-${index}`}
          value={custom}
          onChange={(e) => setCustom(e.target.value)}
          placeholder="Or write your own answer"
          className="bg-input/20 placeholder:text-muted-foreground min-h-11 min-w-0 flex-1 rounded-lg border px-3.5 text-sm"
        />
        {q.kind === "single" && custom.trim() && (
          <button type="submit" className="btn btn-outline">
            Use it
          </button>
        )}
      </form>
      <div className="mt-4 flex flex-wrap items-center gap-2">
        {q.kind === "multi" && (
          <button type="button" className="btn btn-primary btn-sm" disabled={!picked.length && !custom.trim()} onClick={submitMulti}>
            Continue
          </button>
        )}
        {q.kind === "single" && rec.length > 0 && (
          <button type="button" className="btn btn-outline btn-sm" onClick={() => onAnswer(rec[0].value)}>
            <Sparkle className="size-3.5" /> Use the recommended answer
          </button>
        )}
      </div>
    </div>
  )
}

function RunProgress({ lanes, instant }: { lanes: string[]; instant: boolean }) {
  const STEP_MS = 420
  const total = lanes.length * 220 + STEPS.length * STEP_MS + 600
  const [t, setT] = useState(instant ? total : 0)
  useEffect(() => {
    if (instant) {
      setT(total)
      return
    }
    const t0 = performance.now()
    const id = window.setInterval(() => {
      const v = performance.now() - t0
      setT(Math.min(v, total))
      if (v >= total) window.clearInterval(id)
    }, 60)
    return () => window.clearInterval(id)
  }, [instant, total])
  const done = t >= total
  const pips = (i: number): PipState[] => {
    const elapsed = t - 400 - i * 220
    return STEPS.map((_, s) => (elapsed >= (s + 1) * STEP_MS ? "pass" : elapsed >= s * STEP_MS ? "run" : "idle"))
  }
  return (
    <div className="rounded-xl border p-4 sm:p-5">
      <p className="mb-1 text-base font-medium">The Strategist planned {lanes.length} lanes</p>
      <p className="text-muted-foreground mb-4 text-sm">Each lane runs the same seven steps at the same time.</p>
      <ul className="space-y-3">
        {lanes.map((name, i) => (
          <li key={name}>
            <p className="mb-1.5 text-xs font-medium">{name}</p>
            <LanePips pips={pips(i)} />
          </li>
        ))}
      </ul>
      <div className={`mt-4 rounded-lg border p-3 text-sm transition-colors ${done ? "tone-warning" : "text-muted-foreground"}`}>
        {done ? (
          <>
            <p className="font-medium">The release pull request is ready</p>
            <p className="opacity-80">It waits for you. Only a person merges to main.</p>
          </>
        ) : (
          <p>Lanes are building and checking. Scripts return the verdicts.</p>
        )}
      </div>
    </div>
  )
}

export default function Demo() {
  const reduced = useReducedMotion()
  const [stage, setStage] = useState<Stage>("compose")
  const [flow, setFlow] = useState<Flow | null>(null)
  const [answers, setAnswers] = useState<string[]>([])
  const [text, setText] = useState("")
  const [hint, setHint] = useState("")
  const bottom = useRef<HTMLDivElement>(null)
  const touched = useRef(false)

  useEffect(() => {
    if (touched.current) bottom.current?.scrollIntoView({ block: "nearest", behavior: reduced ? "auto" : "smooth" })
  }, [stage, answers.length, reduced])

  const start = (f: Flow) => {
    touched.current = true
    setFlow(f)
    setAnswers([])
    setHint("")
    setStage("asking")
  }
  const submitText = (e?: SyntheticEvent) => {
    e?.preventDefault()
    if (text.trim().length < 3) {
      setHint("Write a few words about what you want built or changed.")
      return
    }
    start(freeTextFlow(text))
  }
  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) submitText()
  }
  const answer = (value: string) => {
    if (!flow) return
    const next = [...answers, value]
    setAnswers(next)
    if (next.length === flow.questions.length) setStage("spec")
  }
  const reset = () => {
    setStage("compose")
    setFlow(null)
    setAnswers([])
  }

  const rows = flow && stage !== "asking" && stage !== "compose" ? specRows(flow, answers) : []
  const at = answers.length

  return (
    <div className="bg-card/60 overflow-hidden rounded-xl border" data-demo={stage}>
      <div className="flex items-center gap-3 border-b px-4 py-3">
        <span className="bg-primary size-2 rounded-full" />
        <p className="text-sm font-medium">Context creator</p>
        <span className="text-muted-foreground ml-auto rounded-full border px-2.5 py-0.5 text-xs">Demo, runs in your browser</span>
      </div>

      <div className="space-y-4 p-4 sm:p-5" aria-live="polite">
        {stage === "compose" && (
          <>
            <Bubble who="factory">What do you want to build or change? Say it in plain words.</Bubble>
            <form onSubmit={submitText} className="space-y-3">
              <label htmlFor="demo-request" className="sr-only">
                Your request
              </label>
              <textarea
                id="demo-request"
                value={text}
                onChange={(e) => {
                  setText(e.target.value)
                  setHint("")
                }}
                onKeyDown={onKey}
                rows={3}
                placeholder="I want a blog for my bakery"
                className="bg-input/20 placeholder:text-muted-foreground w-full resize-none rounded-lg border px-3.5 py-3 font-serif text-base leading-snug"
              />
              {hint && <p className="text-danger text-sm">{hint}</p>}
              <div className="flex flex-wrap items-center gap-2">
                <button type="submit" className="btn btn-primary">
                  Ask the Context creator
                </button>
                <span className="text-muted-foreground text-xs">or pick an example:</span>
              </div>
            </form>
            <div className="flex flex-wrap gap-2">
              {examples.map((ex) => (
                <button key={ex.id} type="button" onClick={() => start(ex)} className="hover:border-plum hover:bg-accent/50 min-h-9 rounded-full border px-3.5 text-sm transition-colors">
                  {ex.label}
                </button>
              ))}
            </div>
          </>
        )}

        {flow && stage === "asking" && (
          <>
            <Bubble who="you">{flow.request}</Bubble>
            {at > 0 && (
              <dl className="border-plum space-y-2.5 border-l-2 border-dashed pl-3.5">
                {flow.questions.slice(0, at).map((q, i) => (
                  <div key={q.must}>
                    <dt className="text-muted-foreground text-xs">{q.text}</dt>
                    <dd className="font-serif text-base leading-snug">{answers[i]}</dd>
                  </div>
                ))}
              </dl>
            )}
          </>
        )}

        {flow && stage === "asking" && at < flow.questions.length && (
          <>
            {at === 0 && <Bubble who="factory">I will ask one question at a time, then show you the spec.</Bubble>}
            <QuestionCard key={at} q={flow.questions[at]} index={at} total={flow.questions.length} onAnswer={answer} />
          </>
        )}

        {flow && stage === "spec" && (
          <div className="rounded-xl border p-4 sm:p-5">
            <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
              <p className="text-base font-medium">The spec I would confirm</p>
              <div className="flex gap-1.5">
                <span className="chip tone-success">Quotes your words</span>
                <span className="chip tone-success">No open points</span>
              </div>
            </div>
            <blockquote className="border-plum mb-3 border-l-2 pl-3 font-serif text-base leading-snug">{flow.request}</blockquote>
            <dl className="divide-y text-sm">
              {rows.map((r) => (
                <div key={r.label} className="grid gap-0.5 py-2 sm:grid-cols-[7.5rem_1fr] sm:gap-3">
                  <dt className="text-muted-foreground">{r.label}</dt>
                  <dd>{r.value}</dd>
                </div>
              ))}
            </dl>
            <div className="mt-4 flex flex-wrap gap-2">
              <button type="button" className="btn btn-primary" onClick={() => setStage("running")}>
                Confirm the spec
              </button>
              <button type="button" className="btn btn-outline" onClick={reset}>
                Start over
              </button>
            </div>
          </div>
        )}

        {flow && stage === "running" && (
          <>
            <Bubble who="factory">Spec confirmed. Here is the run, sped up.</Bubble>
            <RunProgress lanes={lanesFor(flow, answers)} instant={reduced} />
            <div className="bg-accent/40 flex flex-col gap-3 rounded-xl border p-4 sm:flex-row sm:items-center sm:p-5">
              <div className="flex-1">
                <p className="font-medium">Do it for real</p>
                <p className="text-muted-foreground text-sm">Sign in with GitHub and give the factory a project. It asks the same way, then builds and checks in earnest.</p>
              </div>
              <div className="flex flex-wrap gap-2">
                <a href={links.signIn} className="btn btn-primary">
                  Sign in with GitHub
                </a>
                <a href={doc("getting-started/first-request")} className="btn btn-outline">
                  First request guide <Arrow className="size-4" />
                </a>
              </div>
            </div>
            <button type="button" className="text-muted-foreground hover:text-foreground text-sm underline underline-offset-4" onClick={reset}>
              Try another request
            </button>
          </>
        )}
        <div ref={bottom} />
      </div>
      <p className="text-muted-foreground border-t px-4 py-2.5 text-xs">Scripted answers, no model and no network. Nothing you type leaves this page.</p>
    </div>
  )
}
