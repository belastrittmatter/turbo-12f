import { ListChecks } from "@phosphor-icons/react"
import { useState } from "react"

import type { AcceptancePage } from "@/api/types"
import { Button } from "@/components/optics/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Loaded, PageSkeleton } from "@/components/page"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/optics/table"
import { ScrollRegion } from "@/components/scroll-region"
import { SectorBar } from "@/components/signoff/sector-bar"
import { resultKind, resultTone, type CheckRow, type ResultKind } from "@/components/signoff/checks"
import { StatusDot, toneClasses } from "@/components/status"
import { Chips, ClampText, SearchInput } from "@/components/ui-kit"
import { formatNumber, matches } from "@/lib/format"
import type { Page } from "@/lib/use-page"
import { cn } from "@/lib/utils"

type Filter = "all" | "attention" | ResultKind

function ResultMark({ result }: { result: string }) {
  const tone = resultTone(result)
  return (
    <span className={cn("inline-flex items-center gap-1.5 text-xs whitespace-nowrap", tone === "danger" && cn("font-medium", toneClasses.danger.text))}>
      <StatusDot tone={tone} />
      {result}
    </span>
  )
}

const head = "normal-case tracking-normal"

const all = "__all__"

function Checks({ d, detailed }: { d: AcceptancePage; detailed: boolean }) {
  const [q, setQ] = useState("")
  const [chosen, setChosen] = useState<Filter | null>(null)
  const [lane, setLane] = useState(all)
  const [tier, setTier] = useState(all)
  const [listed, setListed] = useState(false)

  const kinds = d.rows.map(resultKind)
  const count = (k: ResultKind) => kinds.filter((x) => x === k).length
  const passing = count("pass")
  const failing = count("fail")
  const waiting = count("pending")
  const attention = failing + waiting
  const filter: Filter = chosen ?? (!detailed && attention > 0 ? "attention" : "all")
  const hidden = !detailed && attention === 0 && filter === "all" && !listed

  const lanes = [...new Map(d.rows.map((r) => [r.lane, r.task])).entries()]
  const tiers = [...new Set(d.rows.map((r) => r.tier))].sort()
  const laneItems = [{ value: all, label: "All parts" }, ...lanes.map(([v, t]) => ({ value: v, label: t.slice(0, 60) }))]
  const tierItems = [{ value: all, label: "All kinds" }, ...tiers.map((t) => ({ value: t, label: t }))]

  const inFilter = (r: CheckRow) => {
    const k = resultKind(r)
    return filter === "all" || (filter === "attention" ? k !== "pass" : k === filter)
  }
  const shown = d.rows.filter((r) => inFilter(r) && (lane === all || r.lane === lane) && (tier === all || r.tier === tier) && matches(q, r.id, r.name, r.task, r.test, r.code.join(" ")))

  const status = failing > 0 ? { tone: "danger" as const, word: `${formatNumber(failing)} fail` } : waiting > 0 ? { tone: "neutral" as const, word: `${formatNumber(waiting)} not checked yet` } : { tone: "success" as const, word: "All pass" }
  const options: { value: Filter; label: string; count: number }[] = detailed
    ? [
        { value: "all", label: "All", count: d.rows.length },
        { value: "pass", label: "Passing", count: passing },
        { value: "fail", label: "Failing", count: failing },
        { value: "pending", label: "Not checked yet", count: waiting },
      ]
    : [
        ...(attention > 0 ? [{ value: "attention" as const, label: "Needs attention", count: attention }] : []),
        { value: "all", label: "All", count: d.rows.length },
      ]

  return (
    <div className="space-y-4">
      <div className="space-y-2.5">
        <div>
          <p className="text-muted-foreground text-xs">Passing</p>
          <p className="text-3xl leading-tight font-semibold tabular-nums">
            {formatNumber(passing)}/{formatNumber(d.rows.length)}
          </p>
          <p className="text-muted-foreground mt-0.5 flex items-center gap-1.5 text-xs">
            <StatusDot tone={status.tone} />
            {status.word}
          </p>
        </div>
        <SectorBar sectors={kinds.map((k) => (k === "pass" ? "pass" : k === "fail" ? "fail" : "todo"))} label={`${passing}/${d.rows.length} pass`} className="max-w-xl" />
      </div>

      {hidden ? (
        <Button variant="outline" onClick={() => setListed(true)}>
          Show all {formatNumber(d.rows.length)} checks
        </Button>
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-2">
            {options.length > 1 && <Chips label="Result" value={filter} onChange={setChosen} options={options} />}
            {detailed && (
              <>
                <SearchInput value={q} onChange={setQ} label="Search checks" placeholder="Search checks, tests, files" className="w-full sm:ml-auto sm:w-72" />
                <Select value={lane} onValueChange={(v) => setLane(String(v))} items={laneItems}>
                  <SelectTrigger aria-label="Part" className="w-full sm:w-56">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {laneItems.map((i) => (
                      <SelectItem key={i.value} value={i.value}>
                        {i.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Select value={tier} onValueChange={(v) => setTier(String(v))} items={tierItems}>
                  <SelectTrigger aria-label="Kind of test" className="w-full sm:w-40">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {tierItems.map((i) => (
                      <SelectItem key={i.value} value={i.value}>
                        {i.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </>
            )}
          </div>

          {shown.length === 0 ? (
            <p className="text-muted-foreground py-8 text-center text-sm">No check matches.</p>
          ) : (
            <ScrollRegion label="Checks" className="bg-card rounded-xl border">
              <Table className={detailed ? "table-fixed" : undefined}>
                <TableHeader>
                  <TableRow>
                    {detailed && <TableHead className={cn("w-32", head)}>Id</TableHead>}
                    <TableHead className={cn(detailed && "w-[30%]", head)}>What</TableHead>
                    {detailed && <TableHead className={cn("w-[22%]", head)}>Test</TableHead>}
                    {detailed && <TableHead className={cn("w-[22%]", head)}>Code</TableHead>}
                    <TableHead className={cn("w-40", head)}>Result</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {shown.map((r) => (
                    <TableRow key={`${r.lane}-${r.id}`}>
                      {detailed && <TableCell className="min-w-28 align-top font-mono text-xs break-all whitespace-normal">{r.id}</TableCell>}
                      <TableCell className="min-w-56 align-top whitespace-normal">
                        <ClampText text={r.name} title={r.id} lines={2} />
                        <p className="text-muted-foreground mt-1 line-clamp-1 text-xs">{r.task}</p>
                      </TableCell>
                      {detailed && (
                        <TableCell className="min-w-40 align-top whitespace-normal">
                          <ClampText text={r.test} title="Test" lines={2} className="font-mono text-xs" />
                          <p className="text-muted-foreground mt-1 text-xs">{r.tier}</p>
                        </TableCell>
                      )}
                      {detailed && (
                        <TableCell className="min-w-44 align-top whitespace-normal">
                          {r.code.length === 0 ? <span className="text-muted-foreground text-xs">none</span> : <ClampText text={r.code.join("\n")} title={`Code for ${r.id}`} lines={2} className="font-mono text-xs" />}
                        </TableCell>
                      )}
                      <TableCell className="align-top">
                        <ResultMark result={r.result} />
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </ScrollRegion>
          )}
          {(detailed || filter !== "all") && (
            <p className="text-muted-foreground text-xs tabular-nums" aria-live="polite">
              {formatNumber(shown.length)} of {formatNumber(d.rows.length)} checks shown
            </p>
          )}
        </>
      )}
    </div>
  )
}

export function ChecksSection({ detailed, page }: { detailed: boolean; page: Page<AcceptancePage> }) {
  return (
    <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
      {(d) =>
        d.rows.length === 0 ? (
          <Empty className="border">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <ListChecks />
              </EmptyMedia>
              <EmptyTitle>Nothing is planned yet</EmptyTitle>
              <EmptyDescription>The Analyzer maps each requirement to its test when a task starts.</EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : (
          <Checks d={d} detailed={detailed} />
        )
      }
    </Loaded>
  )
}
