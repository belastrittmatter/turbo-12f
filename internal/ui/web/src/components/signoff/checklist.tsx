import { ArrowSquareOut, CheckCircle, Circle, XCircle } from "@phosphor-icons/react"
import { Link } from "react-router"
import type { ReactNode } from "react"

import type { AcceptancePage, BugbashPage, ReleasePage, SettingsPage } from "@/api/types"
import { Button } from "@/components/optics/button"
import { conversationPath } from "@/lib/request-tabs"
import { formatNumber } from "@/lib/format"
import type { RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"
import { SectorBar, type Sector } from "./sector-bar"
import { resultKind } from "./checks"

type State = "problem" | "todo" | "done"

type Item = { key: string; state: State; title: string; detail?: ReactNode; bar?: { sectors: Sector[]; label: string }; action?: ReactNode }

const rank: Record<State, number> = { problem: 0, todo: 1, done: 2 }

const stateIcon: Record<State, ReactNode> = {
  problem: <XCircle className="text-danger size-5" weight="fill" aria-label="Problem" />,
  todo: <Circle className="text-muted-foreground size-5" weight="bold" aria-label="To do" />,
  done: <CheckCircle className="text-success size-5" weight="fill" aria-label="Done" />,
}

const plural = (n: number, one: string, many: string) => `${formatNumber(n)} ${n === 1 ? one : many}`

/** Link styled as a small button, for places inside the app. */
function GoTo({ to, children, primary = false }: { to: string; children: ReactNode; primary?: boolean }) {
  return (
    <Button variant={primary ? "secondary" : "ghost"} size="sm" render={<Link to={to} />}>
      {children}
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
        title: t.title,
        detail: "Waits for your OK before it goes on the test site.",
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
      state: "todo",
      title: "Try it on the test site",
      detail: p.failed ? <span className="text-danger">The test site did not start: {p.failed}</span> : p.other ? `A test site of ${p.other} holds the port.` : "Click through what you asked for.",
      action: p.running ? (
        <Button variant="secondary" size="sm" render={<a href={p.url} target="_blank" rel="noopener noreferrer" />}>
          Open the test site <ArrowSquareOut aria-hidden />
        </Button>
      ) : p.other ? undefined : (
        <Button variant="secondary" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/preview`, {}, "The test site is starting.")}>
          Start the test site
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
      title: failed > 0 ? `Bug bash: ${plural(failed, "step failed", "steps failed")}` : tried === steps.length ? `Bug bash: all ${formatNumber(steps.length)} steps passed` : `Bug bash: ${formatNumber(tried)} of ${formatNumber(steps.length)} steps tried`,
      bar: { sectors: steps.map((s): Sector => (s.result === "pass" ? "pass" : s.result === "fail" ? "fail" : "todo")), label: `${tried} of ${steps.length} bug bash steps tried` },
      action: <GoTo to={section("bugbash")} primary={tried < steps.length}>{tried === 0 ? "Start" : tried < steps.length ? "Continue" : "Review"}</GoTo>,
    })
  }

  if (checks && checks.rows.length > 0) {
    const kinds = checks.rows.map(resultKind)
    const fail = kinds.filter((k) => k === "fail").length
    const pendingN = kinds.filter((k) => k === "pending").length
    const pass = kinds.length - fail - pendingN
    items.push({
      key: "checks",
      state: fail > 0 ? "problem" : pendingN > 0 ? "todo" : "done",
      title: fail > 0 ? `${plural(fail, "check fails", "checks fail")}` : pendingN > 0 ? `${plural(pendingN, "check has", "checks have")} not run yet` : `All ${formatNumber(pass)} checks pass`,
      detail: fail > 0 || pendingN > 0 ? `${formatNumber(pass)} of ${formatNumber(kinds.length)} pass.` : undefined,
      action: <GoTo to={section("checks")}>{fail > 0 || pendingN > 0 ? "See which" : "See checks"}</GoTo>,
    })
  }

  const review = d.review
  if (review) {
    const failedGates = review.gates.filter((g) => g.status === "failed")
    const incomplete = review.gates.filter((g) => g.status === "incomplete").length + review.warnings.length + review.proposalErrors.length
    const risks = review.focus.risksTotal
    const state: State = failedGates.length > 0 ? "problem" : risks > 0 || incomplete > 0 ? "todo" : "done"
    items.push({
      key: "review",
      state,
      title:
        failedGates.length > 0
          ? failedGates.length === 1
            ? `${failedGates[0]?.name} failed`
            : `${formatNumber(failedGates.length)} of the factory's own checks failed`
          : risks > 0
            ? `${plural(risks, "risky change", "risky changes")} to look at`
            : incomplete > 0
              ? "One of the factory's own reviews did not finish"
              : "The factory's own review found nothing to flag",
      detail: failedGates.length > 0 && risks > 0 ? `${plural(risks, "risky change needs", "risky changes need")} a look too.` : undefined,
      action:
        state === "done" ? undefined : (
          <Button variant="ghost" size="sm" onClick={onOpenReview}>
            Look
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
      title: ready ? `All ${formatNumber(tasksTotal)} parts are ready` : `${formatNumber(tasksReady)} of ${formatNumber(tasksTotal)} parts are ready`,
      detail: ready ? undefined : "The factory is still working on the rest.",
      action: ready ? undefined : <GoTo to={section("report")}>See parts</GoTo>,
    })
  }

  if (items.length === 0) return null
  const sorted = items.map((item, order) => ({ item, order })).sort((a, b) => rank[a.item.state] - rank[b.item.state] || a.order - b.order)

  return (
    <section aria-labelledby="checklist-title" className="space-y-2">
      <h2 id="checklist-title" className="text-muted-foreground px-1 text-sm font-medium">
        What to check
      </h2>
      <ul className="bg-card divide-y rounded-xl border shadow-xs">
        {sorted.map(({ item }) => (
          <li key={item.key} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3">
            <span className="shrink-0">{stateIcon[item.state]}</span>
            <div className="min-w-0 flex-1 basis-56 space-y-1.5">
              <p className={cn("text-sm text-pretty", item.state === "done" ? "text-muted-foreground" : "font-medium")}>{item.title}</p>
              {item.detail && <p className="text-muted-foreground text-xs text-pretty">{item.detail}</p>}
              {item.bar && <SectorBar sectors={item.bar.sectors} label={item.bar.label} className="max-w-xs" />}
            </div>
            {item.action && <div className="shrink-0">{item.action}</div>}
          </li>
        ))}
      </ul>
    </section>
  )
}

