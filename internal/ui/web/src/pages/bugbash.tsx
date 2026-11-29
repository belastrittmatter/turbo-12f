import NumberFlow from "@number-flow/react"
import { ArrowDown, Bug, CaretDown, Check, PaperPlaneTilt, UserPlus, X } from "@phosphor-icons/react"
import { useEffect, useMemo, useRef, useState } from "react"
import { Link, Navigate } from "react-router"

import type { Page } from "@/lib/use-page"
import type { BugbashPage, BugbashStep } from "@/api/types"
import { BusyBanner, FailedBanner } from "@/components/banners"
import { Loaded, PageSkeleton } from "@/components/page"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Textarea } from "@/components/optics/textarea"
import { RequestFrame } from "@/components/request-frame"
import { Fold } from "@/components/signoff/fold"
import { SectorBar } from "@/components/signoff/sector-bar"
import { StatusDot } from "@/components/status"
import { Chips, ClampText, SearchInput } from "@/components/ui-kit"
import { formatNumber, matches } from "@/lib/format"
import { plainTitle } from "@/lib/text"
import { useActions, type RunAction } from "@/lib/use-actions"
import { sectionPath } from "@/lib/request-tabs"
import { useRequestPage } from "@/lib/use-request"
import { cn } from "@/lib/utils"

type Filter = "all" | "untried" | "pass" | "fail" | "wrong"

function Marker({ s, current }: { s: BugbashStep; current: boolean }) {
  return (
    <span
      className={cn(
        "grid size-7 shrink-0 place-items-center rounded-full border-2 text-xs font-semibold tabular-nums",
        s.result === "pass" && "border-success bg-success text-background",
        s.result === "fail" && "border-danger bg-danger text-background",
        !s.result && current && "border-primary text-foreground",
        !s.result && !current && "text-muted-foreground",
      )}
    >
      {s.result === "pass" ? <Check className="size-3.5" weight="bold" aria-label="passed" /> : s.result === "fail" ? <X className="size-3.5" weight="bold" aria-label="failed" /> : s.n}
    </span>
  )
}

function Step({ s, id, current, canTest, detailed, pending, run }: { s: BugbashStep; id: string; current: boolean; canTest: boolean; detailed: boolean; pending: boolean; run: RunAction }) {
  const [open, setOpen] = useState(current)
  const [note, setNote] = useState("")
  const [needNote, setNeedNote] = useState(false)
  const noteRef = useRef<HTMLInputElement>(null)
  const noteId = `note-${s.n}`
  const panelId = `step-${s.n}-panel`
  useEffect(() => {
    if (current) setOpen(true)
  }, [current])
  const mark = (result: "pass" | "fail") => {
    if (result === "fail" && !note.trim()) {
      setNeedNote(true)
      noteRef.current?.focus()
      return
    }
    setNeedNote(false)
    void run(`/api/c/${id}/bugbash/mark`, { step: String(s.n), result, note: note.trim() }, result === "pass" ? `Step ${s.n} passed.` : `Step ${s.n} marked as failed.`).then((ok) => {
      if (ok) {
        setNote("")
        setOpen(false)
      }
    })
  }
  const facts: [string, string][] = detailed ? [["Start", s.start], ["Do", s.do], ["Expect", s.expect]] : [["Do", s.do], ["Expect", s.expect]]
  return (
    <li id={`step-${s.n}`} aria-current={current ? "step" : undefined} className="relative scroll-mt-20">
      {current && canTest && <span aria-hidden className="kerb absolute inset-y-0 left-0 w-1" />}
      <button
        type="button"
        aria-expanded={open}
        aria-controls={panelId}
        onClick={() => setOpen((o) => !o)}
        className="hover:bg-accent/40 focus-visible:ring-ring/50 flex w-full items-center gap-3 px-4 py-2.5 text-left outline-none focus-visible:ring-2 focus-visible:ring-inset"
      >
        <Marker s={s} current={current} />
        <span className={cn("min-w-0 flex-1 text-sm text-pretty", !s.result && "font-medium")}>
          {s.name}
          {s.whenSomethingGoesWrong && <span className="text-muted-foreground ml-2 text-xs font-normal">when something goes wrong</span>}
        </span>
        {s.result && <span className={cn("text-xs font-medium", s.result === "pass" ? "text-success" : "text-danger")}>{s.result === "pass" ? "Passed" : "Failed"}</span>}
        <CaretDown aria-hidden className={cn("text-muted-foreground size-4 shrink-0 transition-transform motion-reduce:transition-none", open && "rotate-180")} />
      </button>
      {open && (
        <div id={panelId} className="space-y-3 px-4 pb-4 pl-14">
          {detailed && (
            <p className="text-muted-foreground flex flex-wrap items-center gap-x-2 text-xs">
              <span>{s.journeyName}</span>
              <span className="font-mono">{s.scenario}</span>
              {s.checks && <span className="font-mono">checks {s.checks}</span>}
            </p>
          )}
          <dl className="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-[3.5rem_1fr]">
            {facts.map(([k, v]) => (
              <div key={k} className="contents">
                <dt className="text-muted-foreground text-xs font-medium sm:pt-0.5">{k}</dt>
                <dd className="min-w-0">
                  <ClampText text={v} title={`${s.name}: ${k}`} lines={3} />
                </dd>
              </div>
            ))}
          </dl>
          {detailed && s.story && <ClampText text={s.story} title="Story" lines={2} className="text-muted-foreground text-xs italic" />}
          {s.result && (
            <p className={cn("rounded-lg px-3 py-2 text-sm", s.result === "pass" ? "bg-success/10" : "bg-danger/10")}>
              <strong className="font-semibold">{s.result === "pass" ? "Passed" : "Failed"}</strong>
              {detailed ? ` by ${s.by}` : ""}
              {s.note && <>: {s.note}</>}
            </p>
          )}
          {canTest && (
            <form className="flex flex-col gap-3 pt-1 sm:flex-row sm:items-end" onSubmit={(e) => e.preventDefault()}>
              <div className="grid flex-1 gap-1.5">
                <Label htmlFor={noteId}>What you saw (needed for a fail)</Label>
                <Input
                  id={noteId}
                  ref={noteRef}
                  value={note}
                  onChange={(e) => {
                    setNote(e.target.value)
                    setNeedNote(false)
                  }}
                  aria-invalid={needNote || undefined}
                  aria-describedby={needNote ? `${noteId}-error` : undefined}
                  autoComplete="off"
                />
                {needNote && (
                  <p id={`${noteId}-error`} className="text-danger text-xs">
                    Say what you saw before you mark a step as failed.
                  </p>
                )}
              </div>
              <div className="flex gap-2">
                <Button type="button" variant="success" size="lg" disabled={pending} onClick={() => mark("pass")}>
                  <Check aria-hidden /> Pass
                </Button>
                <Button type="button" variant="outline" size="lg" disabled={pending} onClick={() => mark("fail")}>
                  <X aria-hidden /> Fail
                </Button>
              </div>
            </form>
          )}
        </div>
      )}
    </li>
  )
}

function Report({ id, pending, run }: { id: string; pending: boolean; run: RunAction }) {
  const [note, setNote] = useState("")
  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        void run(`/api/c/${id}/bugbash/report`, { note: note.trim() }, "Thank you, it is reported.").then((ok) => ok && setNote(""))
      }}
    >
      <Label htmlFor="report-note">What went wrong, in your words</Label>
      <Textarea id="report-note" value={note} onChange={(e) => setNote(e.target.value)} rows={3} required />
      <Button type="submit" size="lg" className="w-fit" disabled={pending}>
        <PaperPlaneTilt aria-hidden /> Report it
      </Button>
    </form>
  )
}

function Testers({ d, id, pending, run }: { d: BugbashPage; id: string; pending: boolean; run: RunAction }) {
  const [email, setEmail] = useState("")
  return (
    <div className="space-y-3">
      {d.testers.length > 0 && (
        <ul className="flex flex-wrap gap-2" aria-label="Testers">
          {d.testers.map((t) => (
            <li key={t}>
              <Badge variant="secondary" className="h-6 px-2.5 text-xs">
                {t}
              </Badge>
            </li>
          ))}
        </ul>
      )}
      <p className="text-muted-foreground text-sm">A tester sees only this page, until the conversation is released.</p>
      <form
        className="flex flex-col gap-3 sm:flex-row sm:items-end"
        onSubmit={(e) => {
          e.preventDefault()
          void run(`/api/c/${id}/bugbash/invite`, { email: email.trim() }, "The invitation is sent.").then((ok) => ok && setEmail(""))
        }}
      >
        <div className="grid flex-1 gap-1.5">
          <Label htmlFor="tester-email">Email</Label>
          <Input id="tester-email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required autoComplete="off" />
        </div>
        <Button type="submit" size="lg" disabled={pending}>
          <UserPlus aria-hidden /> Invite to test
        </Button>
      </form>
    </div>
  )
}

function Steps({ d, id, detailed, pending, run }: { d: BugbashPage; id: string; detailed: boolean; pending: boolean; run: RunAction }) {
  const [q, setQ] = useState("")
  const [filter, setFilter] = useState<Filter>("all")
  const [showPassed, setShowPassed] = useState(false)
  const nextStep = d.steps.find((s) => !s.result)?.n
  const count = (f: (s: BugbashStep) => boolean) => d.steps.filter(f).length
  const tried = count((s) => s.result !== "")
  const fail = count((s) => s.result === "fail")
  const passed = tried - fail
  const keep = (s: BugbashStep) =>
    detailed
      ? (filter === "all" || (filter === "untried" && !s.result) || (filter === "pass" && s.result === "pass") || (filter === "fail" && s.result === "fail") || (filter === "wrong" && s.whenSomethingGoesWrong)) &&
        matches(q, s.name, s.do, s.expect, s.start, s.journeyName, s.scenario, s.story, s.note)
      : showPassed || s.result !== "pass"
  const shown = d.steps.filter(keep)
  const journeys = useMemo(() => [...Map.groupBy(shown, (s) => `${s.journey}|${s.journeyName}`).entries()], [shown])

  const jump = () => {
    if (nextStep === undefined) return
    setQ("")
    setFilter("all")
    setShowPassed(true)
    requestAnimationFrame(() => document.getElementById(`step-${nextStep}`)?.scrollIntoView({ block: "center", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" }))
  }

  return (
    <div className="space-y-4">
      <div className="space-y-2.5">
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <p className="text-muted-foreground text-sm">
            <span className="text-foreground text-3xl font-semibold tabular-nums">
              <NumberFlow value={tried} locales="en-US" />
            </span>{" "}
            of <NumberFlow value={d.steps.length} locales="en-US" /> steps tried
            {fail > 0 && <span className="text-danger font-medium">, {formatNumber(fail)} failed</span>}
          </p>
          {nextStep !== undefined && tried > 0 && d.steps.length > 8 && (
            <Button variant="ghost" size="sm" onClick={jump}>
              <ArrowDown aria-hidden /> Jump to next step
            </Button>
          )}
        </div>
        <SectorBar sectors={d.steps.map((s) => (s.result === "pass" ? "pass" : s.result === "fail" ? "fail" : "todo"))} label={`${tried} of ${d.steps.length} steps tried`} />
      </div>

      {detailed && (
        <div className="flex flex-wrap items-center gap-3">
          <SearchInput value={q} onChange={setQ} label="Search steps" placeholder="Search steps" className="w-full sm:w-72" />
          <Chips
            label="Show"
            value={filter}
            onChange={setFilter}
            options={[
              { value: "all", label: "All", count: d.steps.length },
              { value: "untried", label: "Not tried", count: count((s) => !s.result) },
              { value: "pass", label: "Pass", count: count((s) => s.result === "pass") },
              { value: "fail", label: "Fail", count: fail },
              { value: "wrong", label: "When something goes wrong", count: count((s) => s.whenSomethingGoesWrong) },
            ]}
          />
        </div>
      )}

      {shown.length === 0 && <p className="text-muted-foreground py-8 text-center text-sm">{detailed ? "No step matches." : "Every step passed."}</p>}
      {journeys.map(([key, steps]) => {
        const [, name] = key.split("|")
        const all = d.steps.filter((s) => `${s.journey}|${s.journeyName}` === key)
        const done = all.filter((s) => s.result).length
        return (
          <section key={key} aria-label={name} className="space-y-2">
            {(journeys.length > 1 || detailed) && (
              <h3 className="flex items-baseline gap-2 px-1 text-sm font-medium">
                {name}
                <span className="text-muted-foreground text-xs font-normal tabular-nums">
                  {done}/{all.length}
                </span>
              </h3>
            )}
            <ol aria-label={`Steps: ${name}`} className="bg-card divide-y overflow-hidden rounded-xl border shadow-xs">
              {steps.map((s) => (
                <Step key={s.n} s={s} id={id} current={s.n === nextStep} canTest={d.canTest} detailed={detailed} pending={pending} run={run} />
              ))}
            </ol>
          </section>
        )
      })}
      {!detailed && !showPassed && passed > 0 && (
        <Button variant="ghost" size="sm" onClick={() => setShowPassed(true)}>
          Show the {formatNumber(passed)} {passed === 1 ? "step" : "steps"} that passed
        </Button>
      )}
    </div>
  )
}

export function BugbashSection({ id, detailed, page }: { id: string; detailed: boolean; page: Page<BugbashPage> }) {
  const { pending, run } = useActions(page.refetch)
  const [inviting, setInviting] = useState(detailed)

  return (
    <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
      {(d) =>
        d.notYet ? (
          <Empty className="border">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <Bug />
              </EmptyMedia>
              <EmptyTitle>No bug bash yet</EmptyTitle>
              <EmptyDescription>{d.notYet}.</EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : (
          <div className="space-y-4">
            {d.busy && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
            <FailedBanner failed={d.failed} />
            <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
              {d.steps.length > 0 ? <Steps d={d} id={id} detailed={detailed} pending={pending} run={run} /> : <p className="text-muted-foreground text-sm">No steps yet.</p>}
              <div className="space-y-4 xl:sticky xl:top-16">
                {d.canTest && (
                  <section aria-labelledby="report-title" className="bg-card space-y-3 rounded-xl border p-4 shadow-xs">
                    <div>
                      <h2 id="report-title" className="text-sm font-medium">
                        Found something else?
                      </h2>
                      <p className="text-muted-foreground mt-0.5 text-xs text-pretty">Tell us about a problem no step covers. It becomes a fix the factory builds.</p>
                    </div>
                    <Report id={id} pending={pending} run={run} />
                  </section>
                )}
                {d.backlog.length > 0 && (
                  <section aria-labelledby="followup-title" className="bg-card space-y-3 rounded-xl border p-4 shadow-xs">
                    <div>
                      <h2 id="followup-title" className="text-sm font-medium">
                        Bugs found here
                      </h2>
                      <p className="text-muted-foreground mt-0.5 text-xs">Most serious first. Each becomes a fix the factory builds.</p>
                    </div>
                    <ul className="divide-y">
                      {d.backlog.map((b) => (
                        <li key={b.request} className="flex items-start gap-3 py-2.5 first:pt-0 last:pb-0">
                          <span className="mt-1.5">
                            <StatusDot tone="warn" />
                          </span>
                          <div className="min-w-0 flex-1">
                            {d.tester ? (
                              <span className="text-sm font-medium">{plainTitle(b.title)}</span>
                            ) : (
                              <Link to={`/c/${b.request}`} className="text-sm font-medium underline-offset-4 hover:underline">
                                {plainTitle(b.title)}
                              </Link>
                            )}
                            <p className="text-muted-foreground text-xs">
                              {b.severity} · {b.now}
                            </p>
                          </div>
                        </li>
                      ))}
                    </ul>
                  </section>
                )}
                {d.access.acceptor && !d.tester && (
                  <Fold id="testers" title="Invite someone to test" summary={d.testers.length > 0 ? `${d.testers.length} invited` : undefined} open={inviting} onOpenChange={setInviting}>
                    <Testers d={d} id={id} pending={pending} run={run} />
                  </Fold>
                )}
              </div>
            </div>
          </div>
        )
      }
    </Loaded>
  )
}

export function BugbashRoute() {
  const { id, detailed, page } = useRequestPage<BugbashPage>("bugbash")
  if (page.data && !page.data.tester) return <Navigate to={sectionPath(id, "release", "bugbash", detailed)} replace />
  return (
    <RequestFrame id={id} page={page} tester>
      <BugbashSection id={id} detailed={detailed} page={page} />
    </RequestFrame>
  )
}
