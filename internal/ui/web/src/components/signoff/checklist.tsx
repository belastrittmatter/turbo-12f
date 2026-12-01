import { ArrowSquareOut, CaretRight, CheckCircle, Circle, XCircle } from "@phosphor-icons/react"
import { Link } from "react-router"
import type { ReactNode } from "react"

import type { AcceptancePage, BugbashPage, ReleasePage, SettingsPage } from "@/api/types"
import { Button } from "@/components/optics/button"
import { toneClasses } from "@/components/status"
import { Tile } from "@/components/ui-kit"
import { conversationPath } from "@/lib/request-tabs"
import { formatNumber } from "@/lib/format"
import type { RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"
import { SectorBar, type Sector } from "./sector-bar"
import { resultKind } from "./checks"

type State = "problem" | "todo" | "done"

/** One thing to look at before signing off: a noun, its number or word on the right, and at most one action. */
type Item = { key: string; state: State; label: string; value?: ReactNode; detail?: ReactNode; bar?: { sectors: Sector[]; label: string }; action?: ReactNode }

const rank: Record<State, number> = { problem: 0, todo: 1, done: 2 }

const stateIcon: Record<State, ReactNode> = {
  problem: <XCircle className="text-danger size-5" weight="fill" aria-label="Problem" />,
  todo: <Circle className="text-muted-foreground size-5" weight="bold" aria-label="To do" />,
  done: <CheckCircle className="text-success size-5" weight="fill" aria-label="Done" />,
}

const ratio = (a: number, b: number) => `${formatNumber(a)}/${formatNumber(b)}`

/** A link inside the app, as a quiet button with a chevron. */
function GoTo({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Button variant="ghost" size="sm" render={<Link to={to} />}>
      {children} <CaretRight aria-hidden />
    </Button>
  )
}

export function Checklist({
  d,
  id,
  detailed,
  bugbash,
  checks,
  settings,
  pending,
  run,
  onOpenReview,
}: {
  d: ReleasePage
  id: string
  detailed: boolean
  bugbash: BugbashPage | null
  checks: AcceptancePage | null
  settings: SettingsPage | null
  pending: boolean
  run: RunAction
  onOpenReview: () => void
}) {
  const items: Item[] = []
  const section = (s: string) => conversationPath(id, `signoff?section=${s}`, detailed)
  const signedOff = d.standing.startsWith("signed off")

  if (d.access.acceptor) {
    for (const t of d.needsOk)
      items.push({
        key: `ok-${t.lane}`,
        state: "todo",
        label: t.title,
        value: "Waits for you",
        action: (
          <Button variant="secondary" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/approve`, { lane: t.lane }, "Approved.")}>
            OK, go ahead
          </Button>
        ),
      })
  }

  if (settings?.canPreview && !signedOff) {
    const p = settings.preview
    items.push({
      key: "site",
      state: p.failed ? "problem" : "todo",
      label: "Test site",
      value: p.running ? "Running" : p.failed ? "Did not start" : p.other ? "Busy" : "Not started",
      detail: p.failed ? <span className="text-danger">{p.failed}</span> : p.other ? `${p.other} holds the port.` : undefined,
      action: p.running ? (
        <Button variant="secondary" size="sm" render={<a href={p.url} target="_blank" rel="noopener noreferrer" />}>
          Open <ArrowSquareOut aria-hidden />
        </Button>
      ) : p.other ? undefined : (
        <Button variant="secondary" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/preview`, {}, "The test site is starting.")}>
          Start
        </Button>
      ),
    })
  }

  if (bugbash && !bugbash.notYet && bugbash.steps.length > 0) {
    const steps = bugbash.steps
    const tried = steps.filter((s) => s.result !== "").length
    const failed = steps.filter((s) => s.result === "fail").length
    items.push({
      key: "bugbash",
      state: failed > 0 ? "problem" : tried === steps.length ? "done" : "todo",
      label: "Bug bash",
      value: ratio(tried, steps.length),
      detail: failed > 0 ? <span className="text-danger">{formatNumber(failed)} failed</span> : undefined,
      bar: { sectors: steps.map((s): Sector => (s.result === "pass" ? "pass" : s.result === "fail" ? "fail" : "todo")), label: `${tried} of ${steps.length} bug bash steps tried` },
      action: <GoTo to={section("bugbash")}>{tried === 0 ? "Start" : tried < steps.length ? "Continue" : "Review"}</GoTo>,
    })
  }

  if (checks && checks.rows.length > 0) {
    const kinds = checks.rows.map(resultKind)
    const fail = kinds.filter((k) => k === "fail").length
    const notRun = kinds.filter((k) => k === "pending").length
    const pass = kinds.length - fail - notRun
    items.push({
      key: "checks",
      state: fail > 0 ? "problem" : notRun > 0 ? "todo" : "done",
      label: "Checks",
      value: ratio(pass, kinds.length),
      detail: fail > 0 ? <span className="text-danger">{formatNumber(fail)} failing</span> : notRun > 0 ? `${formatNumber(notRun)} not run yet` : undefined,
      action: <GoTo to={section("checks")}>See</GoTo>,
    })
  }

  const review = d.review
  if (review) {
    const failedGates = review.gates.filter((g) => g.status === "failed")
    const incomplete = review.gates.filter((g) => g.status === "incomplete").length + review.warnings.length + review.proposalErrors.length
    const risks = review.focus.risksTotal
    const state: State = failedGates.length > 0 ? "problem" : risks > 0 || incomplete > 0 ? "todo" : "done"
    const passed = review.gates.filter((g) => g.status === "passed").length
    items.push({
      key: "review",
      state,
      label: "Review",
      value: ratio(passed, review.gates.length),
      detail: [
        failedGates.length > 0 ? `${failedGates.map((g) => g.name).join(", ")} failed` : "",
        risks > 0 ? `${formatNumber(risks)} risky ${risks === 1 ? "change" : "changes"}` : "",
        failedGates.length === 0 && incomplete > 0 ? "Did not finish" : "",
      ]
        .filter(Boolean)
        .join(" · "),
      action:
        state === "done" ? undefined : (
          <Button variant="ghost" size="sm" onClick={onOpenReview}>
            Look <CaretRight aria-hidden />
          </Button>
        ),
    })
  }

  if (review && review.outcomes.tasksTotal > 0) {
    const { tasksReady, tasksTotal } = review.outcomes
    const ready = tasksReady >= tasksTotal
    items.push({
      key: "parts",
      state: ready ? "done" : "todo",
      label: "Parts",
      value: ratio(tasksReady, tasksTotal),
      detail: ready ? undefined : "Still being built",
      action: ready ? undefined : <GoTo to={section("report")}>See</GoTo>,
    })
  }

  if (items.length === 0) return null
  const sorted = items.map((item, order) => ({ item, order })).sort((a, b) => rank[a.item.state] - rank[b.item.state] || a.order - b.order)
  const done = items.filter((i) => i.state === "done").length

  return (
    <Tile id="checklist" title="Checklist" meta={ratio(done, items.length)}>
      <ul className="-mx-4 -mb-4 grid grid-cols-[auto_minmax(0,1fr)_auto_auto] divide-y border-t @2xl/main:grid-cols-[auto_minmax(0,1fr)_minmax(0,12rem)_6rem_7rem]">
        {sorted.map(({ item }) => (
          <li key={item.key} className="col-span-full grid grid-cols-subgrid items-center gap-x-3 px-4 py-2.5">
            <span className="col-start-1 row-start-1 shrink-0 @2xl/main:row-[1/span_2]">{stateIcon[item.state]}</span>
            <p className={cn("col-start-2 row-start-1 min-w-0 text-sm break-words", item.state === "done" ? "text-muted-foreground" : "font-medium")}>{item.label}</p>
            {item.detail && <p className="text-muted-foreground row-start-2 mt-0.5 col-[2/-1] text-xs @2xl/main:col-[2]">{item.detail}</p>}
            {item.bar && <SectorBar sectors={item.bar.sectors} label={item.bar.label} className="col-start-3 row-[1/span_2] hidden max-w-56 @2xl/main:flex" />}
            {item.value !== undefined && (
              <span className={cn("col-start-3 row-start-1 text-right text-sm tabular-nums @2xl/main:col-start-4 @2xl/main:row-[1/span_2]", item.state === "problem" ? toneClasses.danger.text : item.state === "done" && "text-muted-foreground")}>{item.value}</span>
            )}
            <div className="col-start-4 row-start-1 flex justify-end @2xl/main:col-start-5 @2xl/main:row-[1/span_2]">{item.action}</div>
          </li>
        ))}
      </ul>
    </Tile>
  )
}
