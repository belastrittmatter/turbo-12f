import { Rocket } from "@phosphor-icons/react"

import type { AcceptancePage, BugbashPage, ReleasePage, SettingsPage } from "@/api/types"
import { BusyBanner, FailedBanner } from "@/components/banners"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { toneClasses } from "@/components/status"
import { Tile } from "@/components/ui-kit"
import type { RunAction } from "@/lib/use-actions"
import { formatNumber } from "@/lib/format"
import { cn } from "@/lib/utils"
import { Checklist } from "./checklist"
import { Fold, useFolds } from "./fold"
import { GateBody } from "./gate-details"
import { Gallery } from "./gallery"
import { NumbersRow, ReviewBody, reviewSummary } from "./review"
import { plainReason, verdictOf } from "./verdict"
import { VerdictCard } from "./verdict-card"

/** The sign-off page: the verdict first, what to check next, and everything else folded away. */
export function SignoffSummary({
  d,
  id,
  detailed,
  bugbash,
  checks,
  settings,
  pending,
  run,
}: {
  d: ReleasePage
  id: string
  detailed: boolean
  bugbash: BugbashPage | null
  checks: AcceptancePage | null
  settings: SettingsPage | null
  pending: boolean
  run: RunAction
}) {
  const folds = useFolds(detailed)
  const openReview = () => {
    folds.set("review", true)
    requestAnimationFrame(() => document.getElementById("review")?.scrollIntoView({ block: "start", behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" }))
  }
  const g = d.gateInfo
  const review = d.review

  if (d.notYet || !g)
    return (
      <div className={cn("space-y-4", !detailed && "mx-auto max-w-4xl")}>
        {d.busy && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
        <FailedBanner failed={d.failed} />
        <Empty className="border">
          <EmptyHeader>
            <EmptyMedia variant="icon">
              <Rocket />
            </EmptyMedia>
            <EmptyTitle>Nothing to release yet</EmptyTitle>
            <EmptyDescription>{plainReason(d.notYet, id)}</EmptyDescription>
          </EmptyHeader>
        </Empty>
      </div>
    )

  return (
    <div className={cn("space-y-4", !detailed && "mx-auto max-w-4xl")}>
      {d.busy && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
      <FailedBanner failed={d.failed} />

      <VerdictCard verdict={verdictOf(d, g)} d={d} id={id} pending={pending} run={run} />
      {!d.delivered && <Checklist d={d} id={id} detailed={detailed} bugbash={bugbash} checks={checks} settings={settings} pending={pending} run={run} onOpenReview={openReview} />}
      {detailed && review && (
        <Tile id="numbers" title="Numbers">
          <NumbersRow review={review} />
        </Tile>
      )}

      <div className="space-y-2">
        {review && (
          <Fold id="review" title="Review" summary={reviewSummary(review)} open={folds.isOpen("review")} onOpenChange={(o) => folds.set("review", o)}>
            <ReviewBody review={review} detailed={detailed} />
          </Fold>
        )}
        {d.pairs.length > 0 && (
          <Fold id="screens" title="Screens" summary={`${formatNumber(d.pairs.length)} changed`} open={folds.isOpen("screens")} onOpenChange={(o) => folds.set("screens", o)}>
            <Gallery id={id} project={d.project} pairs={d.pairs} detailed={detailed} />
          </Fold>
        )}
        {detailed && (
          <Fold
            id="gate"
            title="Release gate"
            summary={
              <span className="inline-flex items-center gap-1.5">
                <span aria-hidden className={cn("size-2 rounded-full", g.green ? toneClasses.success.dot : toneClasses.warn.dot)} />
                {g.green ? "Passing" : "Not passing"}
              </span>
            }
            open={folds.isOpen("gate")}
            onOpenChange={(o) => folds.set("gate", o)}
          >
            <GateBody g={g} />
          </Fold>
        )}
      </div>

      {review?.authorship && <p className="text-muted-foreground px-1 text-xs text-pretty">{review.authorship}</p>}
    </div>
  )
}
