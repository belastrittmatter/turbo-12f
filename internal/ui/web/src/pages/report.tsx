import NumberFlow from "@number-flow/react"
import { Bug, HandPalm, Quotes, SealCheck, XCircle } from "@phosphor-icons/react"

import type { ReportPage } from "@/api/types"
import { ModelUseTable, SpendTiles } from "@/components/lane-grid"
import { Loaded, PageSkeleton } from "@/components/page"
import { Badge } from "@/components/optics/badge"
import { RequestFrame } from "@/components/request-frame"
import { ScrollRegion } from "@/components/scroll-region"
import { StateChip, VerdictBadge, VerdictIcon } from "@/components/status"
import { BentoGrid, Chips, ClampText, Meter, Tile } from "@/components/ui-kit"
import { formatNumber, formatPercent } from "@/lib/format"
import { type ReportSection } from "@/lib/request-tabs"
import { plainTitle } from "@/lib/text"
import { useApp } from "@/lib/store"
import { useRequestPage, useSection } from "@/lib/use-request"
import { DecisionsSection } from "@/pages/decisions"
import { QualitySection } from "@/pages/quality"
import { StepLabel } from "@/components/step-name"
import { PartRow } from "@/components/part-row"
import { stepLabel } from "@/lib/steps"

const tips = {
  asked: "The words used when this was asked for.",
  done: "How many parts are ready to try, and where each part stands.",
  notdone: "Parts that are not finished, and the reason.",
  checked: "The checks the factory ran, and how each one ended.",
  more: "The bug bash summary, or the quality figures when there is no Quality section for you.",
  roles: "Each role's last result, with how many findings it made.",
  needsok: "Parts that wait for a person before they join the test site.",
  notdonerole: "What each role left undone, in its own words.",
  costrole: "What each role has used: runs, tokens, time and cost.",
}

function Summary({ d, operator }: { d: ReportPage; operator: boolean }) {
  return (
    <BentoGrid>
      <Tile id="asked" info={tips.asked} title="What you asked for" icon={<Quotes aria-hidden />} className="md:col-span-6 xl:col-span-7">
        <div className="space-y-3">
          {d.asked.length === 0 && <p className="text-muted-foreground text-sm">Nothing yet.</p>}
          {d.asked.map((a, i) => (
            <blockquote key={i} className="border-l-2 pl-4 font-serif text-xl leading-snug text-balance">
              <ClampText text={plainTitle(a)} title="What you asked for" lines={4} />
            </blockquote>
          ))}
        </div>
      </Tile>

      <Tile id="done" info={tips.done} title="How far it is" className="md:col-span-6 xl:col-span-5">
        <p className="text-muted-foreground text-sm">
          <span className="text-foreground text-4xl font-semibold tabular-nums">
            <NumberFlow value={d.ready} locales="en-US" />
          </span>{" "}
          of <NumberFlow value={d.tasks.length} locales="en-US" /> parts ready to try
        </p>
        <Meter value={d.ready} max={d.tasks.length} tone="bg-emerald-500" className="h-2.5" />
        <ul className="space-y-2">
          {d.tasks.map((t) => (
            <PartRow key={t.lane} title={t.title} lane={t.lane} state={t.state} reason={t.reason} />
          ))}
        </ul>
      </Tile>

      <Tile id="notdone" info={tips.notdone} title="Not done, and why" icon={<XCircle aria-hidden />} className="md:col-span-6 xl:col-span-6">
        {d.notDone.length === 0 ? (
          <p className="flex items-center gap-2 text-sm">
            <SealCheck className="size-5 text-emerald-600" weight="fill" aria-hidden /> Everything planned is done.
          </p>
        ) : (
          <ul className="divide-y">
            {d.notDone.map((n, i) => (
              <li key={i} className="space-y-1 py-3 first:pt-0 last:pb-0">
                <p className="text-sm font-medium">{n.title}</p>
                <StateChip state={n.state} />
                {n.why && <ClampText text={n.why} title={n.title} lines={3} className="text-muted-foreground text-sm" />}
              </li>
            ))}
          </ul>
        )}
      </Tile>

      <Tile id="checked" info={tips.checked} title="How we checked it" icon={<SealCheck aria-hidden />} className="md:col-span-6 xl:col-span-6">
        {d.checks.length === 0 ? (
          <p className="text-muted-foreground text-sm">No checks have run yet.</p>
        ) : (
          <ul className="divide-y">
            {d.checks.map((c, i) => (
              <li key={i} className="flex items-start gap-3 py-2.5 first:pt-0 last:pb-0">
                <VerdictIcon verdict={c.verdict} className="mt-0.5" />
                <div className="min-w-0 text-sm">
                  <p className="text-pretty">{c.text}</p>
                  {c.result && <p className="text-muted-foreground text-xs">{c.result}</p>}
                </div>
              </li>
            ))}
          </ul>
        )}
      </Tile>

      {(!operator || d.bugbash) && (
        <Tile id="more" info={tips.more} title={operator ? "Bug bash" : "Quality"} icon={<Bug aria-hidden />} className="md:col-span-6 xl:col-span-12">
          {!operator && (
            <>
              {d.catchRate === null ? <p className="text-muted-foreground text-sm">Not enough data yet.</p> : <p className="text-sm"><span className="text-3xl font-semibold tabular-nums">{formatPercent(d.catchRate)}</span> caught before release</p>}
              <p className="text-muted-foreground text-xs tabular-nums">
                {formatNumber(d.found)} found, {formatNumber(d.escaped)} escaped, {formatNumber(d.questions)} questions after confirm
              </p>
            </>
          )}
          {d.bugbash && <p className="text-sm">{d.bugbash}</p>}
        </Tile>
      )}
    </BentoGrid>
  )
}

function Detail({ detail }: { detail: NonNullable<ReportPage["detail"]> }) {
  return (
    <div className="mt-4 space-y-4">
      <Tile id="roles" info={tips.roles} title="Role results">
        <ScrollRegion label="Role results" className="rounded-lg border">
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
      </Tile>
      <div className="grid gap-4 xl:grid-cols-2">
        <Tile id="needsok" info={tips.needsok} title="Needs your OK" icon={<HandPalm aria-hidden />}>
          {detail.needsOk.length === 0 ? (
            <p className="text-muted-foreground text-sm">Nothing waits for a person.</p>
          ) : (
            <ul className="divide-y">
              {detail.needsOk.map((n) => (
                <li key={`${n.lane}-${n.rule}`} className="py-2 first:pt-0 last:pb-0">
                  <p className="text-sm">
                    <span className="font-mono text-xs">{n.lane}</span> · <span className="font-mono text-xs">{n.rule}</span>
                  </p>
                  <ClampText text={n.text} title={n.rule} lines={2} className="text-muted-foreground text-sm" />
                </li>
              ))}
            </ul>
          )}
        </Tile>
        <Tile id="notdonerole" info={tips.notdonerole} title="Not done, by role">
          {detail.notDoneByRole.length === 0 ? (
            <p className="text-muted-foreground text-sm">Nothing was left undone.</p>
          ) : (
            <ul className="divide-y">
              {detail.notDoneByRole.map((n, i) => (
                <li key={i} className="py-2 first:pt-0 last:pb-0">
                  <StepLabel id={n.role} className="text-xs" />
                  <ClampText text={n.text} title={stepLabel(n.role)} lines={2} className="text-sm" />
                </li>
              ))}
            </ul>
          )}
        </Tile>
      </div>
    </div>
  )
}

const sections: readonly ReportSection[] = ["summary", "decisions", "quality", "cost"]

export function ReportTab() {
  const { id, detailed, page } = useRequestPage<ReportPage>("report")
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const [section, setSection] = useSection<ReportSection>("summary", sections)
  const active = section === "quality" && !operator ? "summary" : section

  const options: { value: ReportSection; label: string }[] = [
    { value: "summary", label: "Summary" },
    { value: "decisions", label: "Decisions" },
    ...(operator ? [{ value: "quality" as const, label: "Quality" }] : []),
    { value: "cost", label: "Cost" },
  ]

  return (
    <RequestFrame id={id} tab="report" page={page}>
      <div className="space-y-4">
        <Chips label="Report section" value={active} onChange={setSection} options={options} />
        {active === "decisions" ? (
          <DecisionsSection id={id} detailed={detailed} />
        ) : active === "quality" ? (
          <QualitySection id={id} detailed={detailed} />
        ) : (
          <Loaded page={page} skeleton={<PageSkeleton rows={4} />}>
            {(d) =>
              active === "cost" ? (
                <div className="space-y-4">
                  <SpendTiles spend={d.cost} extraTries={d.cost.extraTries} />
                  {d.detail && (
                    <Tile id="costrole" info={tips.costrole} title="Cost per role">
                      <ModelUseTable roles={d.detail.costPerRole} />
                    </Tile>
                  )}
                </div>
              ) : (
                <>
                  <Summary d={d} operator={operator} />
                  {d.detail && <Detail detail={d.detail} />}
                </>
              )
            }
          </Loaded>
        )}
      </div>
    </RequestFrame>
  )
}
