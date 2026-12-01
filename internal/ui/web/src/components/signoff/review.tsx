import { Warning } from "@phosphor-icons/react"

import type { FocusItem, ReviewBrief } from "@/api/types"
import { Alert, AlertDescription, AlertTitle } from "@/components/optics/alert"
import { Badge } from "@/components/optics/badge"
import { Tip } from "@/components/optics/tooltip"
import { toneClasses, type Tone } from "@/components/status"
import { MetricCell, MetricRow } from "@/components/ui-kit"
import { formatNumber, formatPercent } from "@/lib/format"
import { stat } from "@/lib/tips"
import { cn } from "@/lib/utils"

const gate: Record<string, { word: string; tone: Tone }> = {
  passed: { word: "Passed", tone: "success" },
  failed: { word: "Failed", tone: "danger" },
  incomplete: { word: "Did not finish", tone: "warn" },
  unrun: { word: "Not run", tone: "neutral" },
}
const gateOf = (status: string) => gate[status] ?? { word: status, tone: "neutral" as Tone }

function FocusList({ heading, empty, items, total }: { heading: string; empty: string; items: FocusItem[]; total: number }) {
  return (
    <div className="min-w-0 space-y-2">
      <h3 className="flex items-baseline gap-2 text-sm font-medium">
        {heading}
        <span className="text-muted-foreground text-xs font-normal tabular-nums">{total > items.length ? `${formatNumber(items.length)} of ${formatNumber(total)}` : formatNumber(total)}</span>
      </h3>
      {items.length === 0 ? (
        <p className="text-muted-foreground text-sm">{empty}</p>
      ) : (
        <ul className="divide-y rounded-lg border text-sm">
          {items.map((item, idx) => (
            <li key={`${item.rule}-${idx}`} className="space-y-0.5 px-3 py-2">
              <p className="flex min-w-0 items-center gap-2">
                {item.severity === "blocking" && <Badge variant="destructive">blocking</Badge>}
                <span className="min-w-0 truncate font-medium">{item.title}</span>
                {item.count > 1 && (
                  <Tip label={`Across ${item.lanes?.join(", ") ?? "several parts"}`}>
                    <span tabIndex={0} className="text-muted-foreground shrink-0 text-xs tabular-nums outline-none">
                      {formatNumber(item.count)}×
                    </span>
                  </Tip>
                )}
              </p>
              {item.detail && <p className="text-muted-foreground line-clamp-2 text-xs text-pretty">{item.detail}</p>}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/** The factory's own review: each check as a dot and a word, then what needs a person's judgement. Detailed adds the
 * long, advisory lists. */
export function ReviewBody({ review, detailed }: { review: ReviewBrief; detailed: boolean }) {
  const slopGate = review.gates.find((g) => g.name === "Slop Catcher")
  const slopIncomplete = slopGate && (slopGate.status === "unrun" || slopGate.status === "incomplete" || slopGate.status === "failed")
  const slopEmpty = slopIncomplete ? `Not checked: ${slopGate.detail}.` : "None."
  return (
    <>
      <ul className="grid gap-x-6 sm:grid-cols-2 @4xl/main:grid-cols-3" aria-label="Automated checks">
        {review.gates.map((g) => {
          const look = gateOf(g.status)
          return (
            <Tip key={g.name} label={g.detail}>
              <li tabIndex={0} className="flex items-center justify-between gap-2 border-b py-2 text-sm outline-none">
                <span className="min-w-0 truncate">{g.name}</span>
                <span className={cn("inline-flex shrink-0 items-center gap-1.5 text-xs", look.tone === "neutral" ? "text-muted-foreground" : look.tone === "success" ? "text-muted-foreground" : toneClasses[look.tone].text)}>
                  <span aria-hidden className={cn("size-2 rounded-full", toneClasses[look.tone].dot)} />
                  {look.word}
                </span>
              </li>
            </Tip>
          )
        })}
      </ul>

      {(review.warnings.length > 0 || review.proposalErrors.length > 0) && (
        <Alert variant="destructive">
          <Warning aria-hidden />
          <AlertTitle>Unchecked passes</AlertTitle>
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

      <FocusList heading="Risky changes" empty="None." items={review.focus.risks} total={review.focus.risksTotal} />
      {detailed && (
        <div className="grid gap-4 @4xl/main:grid-cols-2">
          <FocusList heading="Choices" empty="None." items={review.focus.decisions} total={review.focus.decisionsTotal} />
          <FocusList heading="Slop" empty={slopEmpty} items={review.focus.slop} total={review.focus.slopTotal} />
        </div>
      )}
    </>
  )
}

export function reviewSummary(review: ReviewBrief): string {
  const passed = review.gates.filter((g) => g.status === "passed").length
  const risks = review.focus.risksTotal
  return [`${formatNumber(passed)}/${formatNumber(review.gates.length)} passed`, risks > 0 ? `${formatNumber(risks)} risky` : ""].filter(Boolean).join(" · ")
}

/** The figures behind the verdict, one row. Detailed only. */
export function NumbersRow({ review }: { review: ReviewBrief }) {
  const o = review.outcomes
  return (
    <MetricRow label="Numbers" className="-mb-4 border-b-0 @4xl/main:grid-cols-5 [&>*]:border-b-0">
      <MetricCell label="Requirements" tip={stat["Criteria shipped"]} value={o.criteriaTotal > 0 ? `${formatNumber(o.criteriaMet)}/${formatNumber(o.criteriaTotal)}` : "–"} hint="shipped" />
      <MetricCell
        label="Caught"
        tip={stat["Catch rate"]}
        value={o.catchRate === null ? "–" : formatPercent(o.catchRate)}
        hint={`${formatNumber(o.foundDefects)} found, ${formatNumber(o.escapedDefects)} got through`}
        tone={o.escapedDefects > 0 ? toneClasses.warn.text : undefined}
      />
      <MetricCell label="Questions" tip={stat["Questions after confirm"]} value={formatNumber(o.questions)} hint={`${formatNumber(o.extraTries)} extra tries`} />
      <MetricCell label="Slop" tip={stat["Advisory slop"]} value={formatNumber(o.advisorySlopCount)} hint="advisory" />
      <MetricCell label="Chosen for you" tip="Defaults the factory picked that you can still change." value={formatNumber(o.decidedForYou)} hint="decisions" />
    </MetricRow>
  )
}
