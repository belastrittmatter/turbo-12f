import { Warning } from "@phosphor-icons/react"

import type { FocusItem, ReviewBrief } from "@/api/types"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { toneClasses, type Tone } from "@/components/status"
import { StatTile } from "@/components/ui-kit"
import { formatNumber, formatPercent } from "@/lib/format"
import { stat } from "@/lib/tips"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

const gateTone = (status: string): Tone => (status === "passed" ? "success" : status === "failed" ? "danger" : status === "incomplete" ? "warn" : "neutral")

function FocusList({ heading, empty, items, total }: { heading: string; empty: string; items: FocusItem[]; total: number }) {
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="text-sm font-medium">{heading}</h3>
        <span className="text-muted-foreground text-xs tabular-nums">{total > items.length ? `Showing ${formatNumber(items.length)} of ${formatNumber(total)}` : formatNumber(total)}</span>
      </div>
      {items.length === 0 ? (
        <p className="text-muted-foreground text-sm">{empty}</p>
      ) : (
        <ul className="divide-y rounded-lg border px-3 text-sm">
          {items.map((item, idx) => (
            <li key={`${item.rule}-${idx}`} className="space-y-1 py-2.5">
              <div className="flex flex-wrap items-center gap-1.5">
                <Badge variant={item.severity === "blocking" ? "destructive" : "secondary"}>{item.severity}</Badge>
                <span className="font-medium text-pretty">{item.title}</span>
                {item.count > 1 && (
                  <span className="text-muted-foreground text-xs">
                    ({formatNumber(item.count)}x across {item.lanes?.join(", ")})
                  </span>
                )}
                {item.manifesto?.map((m) => (
                  <Badge key={m} variant="outline" className="font-mono text-[0.6875rem]">
                    {m}
                  </Badge>
                ))}
              </div>
              {item.detail && <p className="text-muted-foreground text-xs text-pretty">{item.detail}</p>}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/** The factory's own review in one place: which checks passed, what needs a person's judgement. Detailed adds the long, advisory lists. */
export function ReviewBody({ review, detailed }: { review: ReviewBrief; detailed: boolean }) {
  const slopGate = review.gates.find((g) => g.name === "Slop Catcher")
  const slopIncomplete = slopGate && (slopGate.status === "unrun" || slopGate.status === "incomplete" || slopGate.status === "failed")
  const slopEmpty = slopIncomplete ? `Not clean-verified: ${slopGate.detail}.` : "0 findings."
  return (
    <>
      <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3" aria-label="Automated checks">
        {review.gates.map((g) => (
          <Tip key={g.name} label={g.detail}>
            <li className="flex items-center justify-between gap-2 rounded-lg border px-3 py-2 text-sm">
              <span className="min-w-0 truncate">{g.name}</span>
              <span className={cn("rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap", toneClasses[gateTone(g.status)].chip)}>{g.status}</span>
            </li>
          </Tip>
        ))}
      </ul>

      {(review.warnings.length > 0 || review.proposalErrors.length > 0) && (
        <Alert variant="destructive">
          <Warning aria-hidden />
          <AlertTitle>Unchecked passes or guardrail record warnings</AlertTitle>
          <AlertDescription>
            <ul className="list-disc space-y-1 pl-4 text-xs">
              {review.warnings.map((w) => (
                <li key={`w-${w}`}>{w}</li>
              ))}
              {review.proposalErrors.map((e) => (
                <li key={`e-${e}`}>{e}</li>
              ))}
            </ul>
          </AlertDescription>
        </Alert>
      )}

      <FocusList heading="Risky or novel changes" empty="None raised by security, policy, or screen checks." items={review.focus.risks} total={review.focus.risksTotal} />
      {detailed && (
        <div className="grid gap-4 lg:grid-cols-2">
          <FocusList heading="Plan and design choices" empty="None: no open choice overrides." items={review.focus.decisions} total={review.focus.decisionsTotal} />
          <FocusList heading="Advisory slop findings" empty={slopEmpty} items={review.focus.slop} total={review.focus.slopTotal} />
        </div>
      )}
    </>
  )
}

export function reviewSummary(review: ReviewBrief): string {
  const passed = review.gates.filter((g) => g.status === "passed").length
  const risks = review.focus.risksTotal
  return `${passed} of ${review.gates.length} checks passed${risks > 0 ? `, ${risks} risky ${risks === 1 ? "change" : "changes"}` : ""}`
}

/** The figures behind the verdict. Detailed only. */
export function NumbersBody({ review }: { review: ReviewBrief }) {
  const o = review.outcomes
  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
      <StatTile compact label="Criteria shipped" info={stat["Criteria shipped"]} value={o.criteriaMet} hint={`of ${formatNumber(o.criteriaTotal)} planned`} />
      <StatTile compact label="Catch rate" info={stat["Catch rate"]} text={o.catchRate === null ? "n/a" : formatPercent(o.catchRate)} hint={`${formatNumber(o.foundDefects)} caught, ${formatNumber(o.escapedDefects)} escaped`} />
      <StatTile compact label="Questions after confirm" info={stat["Questions after confirm"]} value={o.questions} hint={`${formatNumber(o.pendingOks)} pending OK, ${formatNumber(o.extraTries)} extra tries`} />
      <StatTile compact label="Advisory slop" info={stat["Advisory slop"]} value={o.advisorySlopCount} hint="deduplicated open findings" />
      <StatTile compact label="Chosen defaults" info="Defaults selected by the factory that can still be changed later." value={o.decidedForYou} hint="changeable decided-for-you options" />
    </div>
  )
}
