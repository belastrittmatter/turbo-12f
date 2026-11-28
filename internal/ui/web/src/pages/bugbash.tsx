import NumberFlow from "@number-flow/react"
import { Bug, Check, ClipboardText, PaperPlaneTilt, UserPlus, X, ArrowDown } from "@phosphor-icons/react"
import { useMemo, useRef, useState } from "react"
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
import { StatusDot } from "@/components/status"
import { Chips, ClampText, Meter, SearchInput, Tile } from "@/components/ui-kit"
import { matches } from "@/lib/format"
import { plainTitle } from "@/lib/text"
import { useActions, type RunAction } from "@/lib/use-actions"
import { sectionPath } from "@/lib/request-tabs"
import { useRequestPage } from "@/lib/use-request"
import { cn } from "@/lib/utils"

const tips = {
  report: "Tell us about a problem that no step covers. It becomes a fix the factory builds.",
  followup: "Bugs found in this bug bash, most serious first. Each one becomes its own conversation.",
  testers: "People invited to try the product. A tester sees only this page until the conversation is released.",
}

type Filter = "all" | "untried" | "pass" | "fail" | "wrong"

function Step({ s, id, current, canTest, detailed, pending, run }: { s: BugbashStep; id: string; current: boolean; canTest: boolean; detailed: boolean; pending: boolean; run: RunAction }) {
  const [note, setNote] = useState("")
  const [needNote, setNeedNote] = useState(false)
  const noteRef = useRef<HTMLInputElement>(null)
  const noteId = `note-${s.n}`
  const mark = (result: "pass" | "fail") => {
    if (result === "fail" && !note.trim()) {
      setNeedNote(true)
      noteRef.current?.focus()
      return
    }
    setNeedNote(false)
    void run(`/api/c/${id}/bugbash/mark`, { step: String(s.n), result, note: note.trim() }, result === "pass" ? `Step ${s.n} passed.` : `Step ${s.n} marked as failed.`).then((ok) => ok && setNote(""))
  }
  const facts: [string, string][] = detailed
    ? [["Start", s.start], ["Do", s.do], ["Expect", s.expect]]
    : [["Do", s.do], ["Expect", s.expect]]
  return (
    <li id={`step-${s.n}`} aria-current={current ? "step" : undefined} className="group relative flex gap-4 pb-6 last:pb-0">
      <div className="flex flex-col items-center">
        <span
          className={cn(
            "bg-background z-10 grid size-8 shrink-0 place-items-center rounded-full border-2 text-sm font-semibold tabular-nums",
            s.result === "pass" && "border-emerald-500 bg-emerald-500 text-white",
            s.result === "fail" && "border-destructive bg-destructive text-white",
            !s.result && current && "border-foreground",
            !s.result && !current && "text-muted-foreground",
          )}
        >
          {s.result === "pass" ? <Check className="size-4" weight="bold" aria-label="passed" /> : s.result === "fail" ? <X className="size-4" weight="bold" aria-label="failed" /> : s.n}
        </span>
        <span aria-hidden className="bg-border -mb-6 mt-1 w-px flex-1 group-last:hidden" />
      </div>
      <div className={cn("bg-card min-w-0 flex-1 space-y-3 rounded-xl border p-4", current && "ring-foreground/30 ring-2")}>
        <div>
          <h4 className="text-base font-semibold text-balance">
            {s.name}
            {s.whenSomethingGoesWrong && <span className="text-muted-foreground ml-2 text-sm font-normal">(when something goes wrong)</span>}
          </h4>
          {detailed && (
            <p className="text-muted-foreground mt-0.5 flex flex-wrap items-center gap-x-2 text-xs">
              <span>{s.journeyName}</span>
              <span className="font-mono">{s.scenario}</span>
              {s.checks && <span className="font-mono">checks {s.checks}</span>}
            </p>
          )}
        </div>
        <dl className="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-[4rem_1fr]">
          {facts.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-muted-foreground text-xs font-medium tracking-wide uppercase sm:pt-0.5">{k}</dt>
              <dd className="min-w-0">
                <ClampText text={v} title={`${s.name}: ${k}`} lines={3} />
              </dd>
            </div>
          ))}
        </dl>
        {detailed && s.story && <ClampText text={s.story} title="Story" lines={2} className="text-muted-foreground text-xs italic" />}
        {s.result && (
          <p className={cn("rounded-lg px-3 py-2 text-sm", s.result === "pass" ? "bg-emerald-500/10" : "bg-destructive/10")}>
            Result: <strong className="font-semibold">{s.result}</strong>
            {detailed ? ` by ${s.by}` : ""}
            {s.note && <>: {s.note}</>}
          </p>
        )}
        {canTest && (
          <form className="flex flex-col gap-3 border-t pt-3 sm:flex-row sm:items-end" onSubmit={(e) => e.preventDefault()}>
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
  const nextStep = d.steps.find((s) => !s.result)?.n
  const count = (f: (s: BugbashStep) => boolean) => d.steps.filter(f).length
  const shown = d.steps.filter(
    (s) =>
      (filter === "all" || (filter === "untried" && !s.result) || (filter === "pass" && s.result === "pass") || (filter === "fail" && s.result === "fail") || (filter === "wrong" && s.whenSomethingGoesWrong)) &&
      matches(q, s.name, s.do, s.expect, s.start, s.journeyName, s.scenario, s.story, s.note),
  )
  const journeys = useMemo(() => [...Map.groupBy(shown, (s) => `${s.journey}|${s.journeyName}`).entries()], [shown])
  const tried = count((s) => s.result !== "")
  const fail = count((s) => s.result === "fail")

  const jump = () => {
    if (nextStep === undefined) return
    setQ("")
    setFilter("all")
    requestAnimationFrame(() => document.getElementById(`step-${nextStep}`)?.scrollIntoView({ block: "center", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" }))
  }

  return (
    <div className="space-y-4">
      <div className="bg-card space-y-3 rounded-xl border p-4">
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <p className="text-muted-foreground text-sm">
            <span className="text-foreground text-3xl font-semibold tabular-nums">
              <NumberFlow value={tried} locales="en-US" />
            </span>{" "}
            of <NumberFlow value={d.steps.length} locales="en-US" /> steps tried
            {fail > 0 && <span className="text-danger font-medium">, {fail.toLocaleString("en-US")} failed</span>}
          </p>
          {nextStep !== undefined && (
            <Button variant="outline" onClick={jump}>
              <ArrowDown aria-hidden /> Jump to next untried
            </Button>
          )}
        </div>
        <Meter value={tried} max={d.steps.length} tone="bg-emerald-500" className="h-2.5" />
      </div>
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
      {shown.length === 0 && <p className="text-muted-foreground py-8 text-center text-sm">No step matches.</p>}
      {journeys.map(([key, steps]) => {
        const [, name] = key.split("|")
        const done = steps.filter((s) => s.result).length
        return (
          <section key={key} aria-label={name}>
            <h3 className="mb-3 flex items-center gap-2 text-sm font-semibold">
              {name}
              <span className="text-muted-foreground text-xs font-normal tabular-nums">
                {done}/{steps.length}
              </span>
            </h3>
            <ol aria-label={`Steps: ${name}`}>
              {steps.map((s) => (
                <Step key={s.n} s={s} id={id} current={s.n === nextStep} canTest={d.canTest} detailed={detailed} pending={pending} run={run} />
              ))}
            </ol>
          </section>
        )
      })}
    </div>
  )
}

export function BugbashSection({ id, detailed, page }: { id: string; detailed: boolean; page: Page<BugbashPage> }) {
  const { pending, run } = useActions(page.refetch)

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
              <div>
                <h2 className="font-serif text-3xl tracking-tight">{d.title}</h2>
                <p className="text-muted-foreground mt-1 max-w-3xl text-sm text-pretty">Try each step on the test site and say whether it did what it should. {d.summary}</p>
              </div>
              <div className="grid items-start gap-4 xl:grid-cols-[minmax(0,1fr)_24rem]">
                {d.steps.length > 0 ? <Steps d={d} id={id} detailed={detailed} pending={pending} run={run} /> : <p className="text-muted-foreground text-sm">No steps yet.</p>}
                <div className="space-y-4 xl:sticky xl:top-16">
                  {d.canTest && (
                    <Tile id="report" info={tips.report} title="Found something else?">
                      <Report id={id} pending={pending} run={run} />
                    </Tile>
                  )}
                  <Tile id="followup" info={tips.followup} title="Follow-up">
                    {d.backlog.length > 0 ? (
                      <>
                        <p className="text-muted-foreground text-sm">The bugs found here, most serious first. Each becomes a fix the factory builds.</p>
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
                      </>
                    ) : (
                      <p className="text-muted-foreground flex items-center gap-2 text-sm">
                        <ClipboardText className="size-4" aria-hidden /> No bugs reported yet.
                      </p>
                    )}
                  </Tile>
                  {d.access.acceptor && !d.tester && (
                    <Tile id="testers" info={tips.testers} title="Testers">
                      <Testers d={d} id={id} pending={pending} run={run} />
                    </Tile>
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
    <RequestFrame id={id} tab="release" page={page} tester>
      <BugbashSection id={id} detailed={detailed} page={page} />
    </RequestFrame>
  )
}
