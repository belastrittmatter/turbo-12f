import { LazyMotion, m } from "motion/react"
import { useState, type ReactNode } from "react"
import { LOG, PHASE_ORDER, T, frameAt, type Frame, type Phase } from "../lib/factory-script"
import { Check, Merge, Pause, Play, Ring } from "./icons"
import { LanePips } from "./LanePips"
import { useClock, useInView, useReducedMotion } from "./use-motion"

const loadFeatures = () => import("../lib/motion-features").then((mod) => mod.default)

export type ChainLink = { hash: string; prev: string }

const REQUEST = "Add category tags to the bakery blog"

const columns: { id: Phase; name: string; role: string }[] = [
  { id: "ask", name: "Ask", role: "Product Owner" },
  { id: "confirm", name: "Confirm", role: "Two gates" },
  { id: "run", name: "Run", role: "Tech Lead, Developer, QA" },
  { id: "release", name: "Release", role: "Gate, then a person" },
]

function GateRow({ done, label, detail }: { done: boolean; label: string; detail?: string }) {
  return (
    <li className="flex items-start gap-2 text-xs leading-snug">
      <span className={`mt-px grid size-4 shrink-0 place-items-center rounded-full border transition-colors ${done ? "tone-success" : "border-border text-muted-foreground"}`}>
        {done ? <Check className="size-3" /> : <Ring className="size-3 opacity-0" />}
      </span>
      <span className={done ? "text-foreground" : "text-muted-foreground"}>
        {label}
        {detail && <span className="text-muted-foreground block text-[0.6875rem]">{detail}</span>}
      </span>
    </li>
  )
}

function RequestCard() {
  return (
    <m.div layoutId="req" layout="position" transition={{ type: "spring", stiffness: 140, damping: 22 }} className="req-card">
      <p className="text-muted-foreground text-[0.6875rem]">Your request</p>
      <p className="text-[0.9375rem] leading-snug">{REQUEST}</p>
    </m.div>
  )
}

function Column({ id, active, children }: { id: Phase; active: boolean; children: ReactNode }) {
  const col = columns.find((c) => c.id === id)!
  return (
    <section data-active={active} className="stage-col" aria-hidden="true">
      <header className="flex items-center gap-2">
        <span className={`size-2 rounded-full transition-colors ${active ? "bg-primary" : "bg-plum"}`} />
        <h3 className="text-sm font-semibold tracking-tight">{col.name}</h3>
        <span className="text-muted-foreground ml-auto truncate text-[0.6875rem]">{col.role}</span>
      </header>
      {children}
    </section>
  )
}

function AskBody({ f }: { f: Frame }) {
  return (
    <>
      {f.phase === "ask" && <RequestCard />}
      <div className={`flex flex-col gap-2 transition-opacity duration-300 ${f.ask.question ? "opacity-100" : "opacity-0"}`}>
        <p className="text-xs leading-snug">Who filters the posts: readers or the author?</p>
        <div className="flex flex-wrap gap-1.5">
          <span className="chip" data-on={f.ask.answered}>
            Readers
          </span>
          <span className="chip">The author</span>
          <span className="chip">Both</span>
        </div>
        <p className={`text-muted-foreground text-[0.6875rem] transition-opacity ${f.ask.answered ? "opacity-100" : "opacity-0"}`}>One question at a time, until the spec is clear.</p>
      </div>
    </>
  )
}

function ConfirmBody({ f }: { f: Frame }) {
  return (
    <>
      {f.phase === "confirm" && <RequestCard />}
      <ul className="flex flex-col gap-2">
        <GateRow done={f.checks.quotes} label="Spec quotes your words" />
        <GateRow done={f.checks.open} label="No open points" />
        <GateRow done={f.checks.project} label="Project gate: staging is clean" />
      </ul>
      <span className={`chip w-fit transition-opacity ${f.checks.confirmed ? "tone-success opacity-100" : "opacity-0"}`}>Spec confirmed</span>
    </>
  )
}

function RunBody({ f }: { f: Frame }) {
  const merged = f.lanes.filter((l) => l.merged).length
  return (
    <>
      {f.phase === "run" && <RequestCard />}
      <p className={`text-muted-foreground text-xs transition-opacity ${f.planned ? "opacity-100" : "opacity-0"}`}>The Tech Lead split the spec into {f.lanes.length} parts. Each runs in its own offline cage.</p>
      <ul className="flex flex-col gap-2.5">
        {f.lanes.map((l) => (
          <li key={l.id} className={`rounded-md border border-dashed p-2 transition-opacity duration-300 ${f.planned && l.started ? "border-plum opacity-100" : "border-border opacity-40"}`}>
            <div className="mb-1.5 flex items-center justify-between gap-2">
              <span className="text-xs font-medium">{l.name}</span>
              <span className="text-muted-foreground max-w-[60%] truncate text-right text-[0.6875rem]">{l.label}</span>
            </div>
            <LanePips pips={l.pips} />
          </li>
        ))}
      </ul>
      <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
        <Merge className="size-3.5" />
        <span className="tabular-nums">
          {merged} of {f.lanes.length}
        </span>
        parts merged into staging, one at a time
      </p>
    </>
  )
}

function ReleaseBody({ f }: { f: Frame }) {
  const r = f.release
  return (
    <>
      {f.phase === "release" && <RequestCard />}
      <ul className="flex flex-col gap-2">
        <GateRow done={r.e2e} label="Full browser run on staging" />
        <GateRow done={r.ui} label="Screenshot baselines match" />
        <GateRow done={r.security} label="Security scan clean" />
      </ul>
      <div className={`rounded-md border p-2.5 text-xs leading-snug transition-colors ${r.merged ? "tone-success" : r.waiting ? "tone-warning" : "border-border text-muted-foreground"}`}>
        {r.merged ? (
          <>
            <p className="font-medium">Merged to main</p>
            <p className="opacity-80">A person signed off the release PR.</p>
          </>
        ) : r.waiting ? (
          <>
            <p className="pulse font-medium">Waiting for a person</p>
            <p className="opacity-80">Only a human merges to main.</p>
          </>
        ) : (
          <p>Release PR opens when the gate passes.</p>
        )}
      </div>
    </>
  )
}

const short = (h: string) => h.slice(0, 8)

export default function FactoryStage({ chain }: { chain: ChainLink[] }) {
  const reduced = useReducedMotion()
  const [paused, setPaused] = useState(false)
  const [ref, inView] = useInView<HTMLDivElement>("120px")
  const clock = useClock({ end: T.end, running: !reduced && !paused && inView })
  const t = reduced ? T.still : clock
  const f = frameAt(t)
  const visible = LOG.map((e, i) => ({ ...e, i })).filter((e) => e.t <= t)
  const tail = visible.slice(-3)

  return (
    <LazyMotion features={loadFeatures} strict>
      <div ref={ref} role="group" aria-label="Illustrated factory run" className="bg-card/50 overflow-hidden rounded-xl border">
        <div className="flex items-center gap-3 border-b px-3 py-2.5 sm:px-4">
          <span className="relative flex size-2">
            <span className={`absolute inset-0 rounded-full bg-primary ${paused || reduced ? "" : "pulse"}`} />
          </span>
          <p className="min-w-0 flex-1 truncate text-sm">
            <span className="text-muted-foreground">Illustrated run: </span>
            <span className="font-medium">{REQUEST}</span>
          </p>
          {!reduced && (
            <button type="button" onClick={() => setPaused((p) => !p)} className="text-muted-foreground hover:text-foreground inline-flex min-h-8 items-center gap-1.5 rounded-md px-2 text-xs transition-colors">
              {paused ? <Play className="size-3.5" /> : <Pause className="size-3.5" />}
              {paused ? "Play" : "Pause"}
            </button>
          )}
        </div>

        <ol className="flex border-b min-[1180px]:hidden" aria-hidden="true">
          {PHASE_ORDER.map((p) => (
            <li key={p} className={`flex-1 border-b-2 py-2 text-center text-xs font-medium capitalize transition-colors ${f.phase === p ? "text-foreground border-primary" : "text-muted-foreground border-transparent"}`}>
              {p}
            </li>
          ))}
        </ol>

        <div className="flow-grid grid min-h-[27rem] gap-3 p-3 min-[1180px]:min-h-[25.5rem] min-[1180px]:grid-cols-[1fr_1fr_2.8fr_1.25fr] sm:p-4" aria-hidden="true">
          <Column id="ask" active={f.phase === "ask"}>
            <AskBody f={f} />
          </Column>
          <Column id="confirm" active={f.phase === "confirm"}>
            <ConfirmBody f={f} />
          </Column>
          <Column id="run" active={f.phase === "run"}>
            <RunBody f={f} />
          </Column>
          <Column id="release" active={f.phase === "release"}>
            <ReleaseBody f={f} />
          </Column>
        </div>

        <div className="border-t px-3 py-2.5 sm:px-4" aria-hidden="true">
          <p className="text-muted-foreground mb-1.5 text-[0.6875rem]">Event log: each entry carries the hash of the one before it</p>
          <ol className="flex min-h-[3.75rem] flex-col justify-end gap-0.5 text-xs">
            {tail.map((e) => (
              <li key={e.i} className="flex items-baseline gap-2">
                <span className="text-muted-foreground w-6 shrink-0 font-mono text-[0.6875rem] tabular-nums">{String(e.i + 1).padStart(2, "0")}</span>
                <span className="min-w-0 flex-1 truncate">{e.text}</span>
                <span className="text-muted-foreground hidden shrink-0 font-mono text-[0.6875rem] sm:inline">
                  {short(chain[e.i].prev)} <span aria-hidden>&rarr;</span> <span className="text-foreground">{short(chain[e.i].hash)}</span>
                </span>
                <span className="text-foreground shrink-0 font-mono text-[0.6875rem] sm:hidden">{short(chain[e.i].hash)}</span>
              </li>
            ))}
          </ol>
        </div>
      </div>
      <p className="sr-only">
        An illustration of one run: a request to add category tags is clarified by the Product Owner, confirmed against a spec gate, and split by the Tech Lead into three parallel parts. In each part the Tech Lead plans, the Developer builds and QA checks; QA fails one part, the Developer fixes it, DevOps merges the parts into staging, and the release waits for a person to sign off before it reaches main.
      </p>
      <p className="text-muted-foreground mt-3 text-xs">An illustration of one run, not live data. The factory app shows your own requests, parts and event log.</p>
    </LazyMotion>
  )
}
