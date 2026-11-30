import NumberFlow from "@number-flow/react"
import { useState, type ReactNode } from "react"

import type { ReportPage } from "@/api/types"
import { Loaded, PageSkeleton } from "@/components/page"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { PartRow } from "@/components/part-row"
import { ScrollRegion } from "@/components/scroll-region"
import { SectorBar, type Sector } from "@/components/signoff/sector-bar"
import { StepLabel } from "@/components/step-name"
import { VerdictBadge, VerdictIcon } from "@/components/status"
import { ClampText } from "@/components/ui-kit"
import { formatNumber, formatPercent } from "@/lib/format"
import { apiPath } from "@/lib/request-tabs"
import { stepLabel } from "@/lib/steps"
import { useApp } from "@/lib/store"
import { plainTitle } from "@/lib/text"
import { usePage } from "@/lib/use-page"

const READY = new Set(["Ready to try on the test site", "Live"])
const sectorOf = (state: string): Sector => (READY.has(state) ? "pass" : state === "Stuck: needs you" ? "fail" : "todo")

function Block({ id, title, children }: { id: string; title: string; children: ReactNode }) {
  return (
    <section aria-labelledby={`${id}-title`} className="space-y-3">
      <h2 id={`${id}-title`} className="text-sm font-medium">
        {title}
      </h2>
      {children}
    </section>
  )
}

function Summary({ d, detailed }: { d: ReportPage; detailed: boolean }) {
  const [showReady, setShowReady] = useState(false)
  const ready = d.tasks.filter((t) => READY.has(t.state))
  const open = d.tasks.filter((t) => !READY.has(t.state))
  const visible = detailed || showReady ? d.tasks : open
  return (
    <div className="mx-auto max-w-4xl space-y-8">
      {d.asked.length > 0 && (
        <Block id="asked" title="What you asked for">
          <div className="space-y-3">
            {d.asked.map((a, i) => (
              <blockquote key={i} className="border-l-2 pl-4 text-base leading-snug text-balance">
                <ClampText text={plainTitle(a)} title="What you asked for" lines={4} />
              </blockquote>
            ))}
          </div>
        </Block>
      )}

      <Block id="parts" title="How far it is">
        <div className="space-y-2.5">
          <p className="text-muted-foreground text-sm">
            <span className="text-foreground text-3xl font-semibold tabular-nums">
              <NumberFlow value={d.ready} locales="en-US" />
            </span>{" "}
            of <NumberFlow value={d.tasks.length} locales="en-US" /> parts ready to try
          </p>
          <SectorBar sectors={d.tasks.map((t) => sectorOf(t.state))} label={`${d.ready} of ${d.tasks.length} parts ready to try`} />
        </div>
        <ul className="space-y-2">
          {visible.map((t) => (
            <PartRow key={t.lane} title={t.title} lane={t.lane} state={t.state} reason={t.reason} />
          ))}
        </ul>
        {!detailed && !showReady && ready.length > 0 && (
          <Button variant="ghost" size="sm" onClick={() => setShowReady(true)}>
            Show the {formatNumber(ready.length)} ready {ready.length === 1 ? "part" : "parts"}
          </Button>
        )}
      </Block>
    </div>
  )
}

function Detail({ d, detail, operator }: { d: ReportPage; detail: NonNullable<ReportPage["detail"]>; operator: boolean }) {
  return (
    <div className="space-y-8 pt-8">
      {d.checks.length > 0 && (
        <Block id="checked" title="How we checked it">
          <ul className="bg-card divide-y rounded-xl border px-4">
            {d.checks.map((c, i) => (
              <li key={i} className="flex items-start gap-3 py-2.5">
                <VerdictIcon verdict={c.verdict} className="mt-0.5" />
                <div className="min-w-0 text-sm">
                  <p className="text-pretty">{c.text}</p>
                  {c.result && <p className="text-muted-foreground text-xs">{c.result}</p>}
                </div>
              </li>
            ))}
          </ul>
        </Block>
      )}

      {!operator && d.catchRate !== null && (
        <Block id="quality" title="Quality">
          <p className="text-sm">
            <span className="text-3xl font-semibold tabular-nums">{formatPercent(d.catchRate)}</span> caught before release
          </p>
          <p className="text-muted-foreground text-xs tabular-nums">
            {formatNumber(d.found)} found, {formatNumber(d.escaped)} escaped, {formatNumber(d.questions)} questions after confirm
          </p>
        </Block>
      )}

      <Block id="roles" title="Role results">
        <ScrollRegion label="Role results" className="bg-card rounded-xl border">
          <table className="w-full text-sm">
            <thead>
              <tr className="bg-muted/50 text-muted-foreground text-left text-xs">
                <th scope="col" className="px-3 py-2 font-medium">Role</th>
                <th scope="col" className="px-3 py-2 font-medium">Step</th>
                <th scope="col" className="px-3 py-2 font-medium">Verdict</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Findings</th>
              </tr>
            </thead>
            <tbody>
              {detail.roleResults.map((r, i) => (
                <tr key={`${r.role}-${r.step}-${i}`} className="border-t">
                  <td className="px-3 py-2"><StepLabel id={r.role} /></td>
                  <td className="text-muted-foreground px-3 py-2"><StepLabel id={r.step} /></td>
                  <td className="px-3 py-2">
                    <VerdictBadge verdict={r.verdict} />
                    {r.stub && <Badge variant="outline" className="ml-2">stub</Badge>}
                  </td>
                  <td className="px-3 py-2 text-right tabular-nums">{formatNumber(r.findings)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollRegion>
      </Block>

      {detail.needsOk.length > 0 && (
        <Block id="needsok" title="Waiting for a person">
          <ul className="bg-card divide-y rounded-xl border px-4">
            {detail.needsOk.map((n) => (
              <li key={`${n.lane}-${n.rule}`} className="py-2.5">
                <p className="text-sm">
                  <span className="font-mono text-xs">{n.lane}</span> <span className="text-muted-foreground font-mono text-xs">{n.rule}</span>
                </p>
                <ClampText text={n.text} title={n.rule} lines={2} className="text-muted-foreground text-sm" />
              </li>
            ))}
          </ul>
        </Block>
      )}

      {detail.notDoneByRole.length > 0 && (
        <Block id="notdonerole" title="Left undone, by role">
          <ul className="bg-card divide-y rounded-xl border px-4">
            {detail.notDoneByRole.map((n, i) => (
              <li key={i} className="py-2.5">
                <StepLabel id={n.role} className="text-xs" />
                <ClampText text={n.text} title={stepLabel(n.role)} lines={2} className="text-sm" />
              </li>
            ))}
          </ul>
        </Block>
      )}
    </div>
  )
}

export function ReportSection({ id, detailed }: { id: string; detailed: boolean }) {
  const page = usePage<ReportPage>(apiPath(id, "report", detailed), 5000)
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)

  return (
    <Loaded page={page} skeleton={<PageSkeleton rows={4} />}>
      {(d) => (
        <>
          <Summary d={d} detailed={detailed} />
          {d.detail && <Detail d={d} detail={d.detail} operator={operator} />}
        </>
      )}
    </Loaded>
  )
}
