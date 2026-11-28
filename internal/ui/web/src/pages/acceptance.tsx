import { CircleDashed, ListChecks, XCircle, CheckCircle } from "@phosphor-icons/react"
import { useState } from "react"

import type { AcceptancePage } from "@/api/types"
import { Loaded, PageSkeleton } from "@/components/page"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/optics/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/optics/table"
import { RequestFrame } from "@/components/request-frame"
import { ScrollRegion } from "@/components/scroll-region"
import { toneClasses, type Tone } from "@/components/status"
import { Chips, ClampText, Meter, SearchInput, StatTile } from "@/components/ui-kit"
import { matches } from "@/lib/format"
import { useRequestPage } from "@/lib/use-request"
import { cn } from "@/lib/utils"
import { stat } from "@/lib/tips"

type Row = AcceptancePage["rows"][number]
type ResultFilter = "all" | "pass" | "fail" | "pending"

function resultTone(result: string): Tone {
  if (result === "tests fail") return "danger"
  if (result === "not checked yet") return "neutral"
  return "success"
}

const kindOf = (r: Row): ResultFilter => (resultTone(r.result) === "success" ? "pass" : resultTone(r.result) === "danger" ? "fail" : "pending")

function ResultBadge({ result }: { result: string }) {
  const tone = resultTone(result)
  const Glyph = tone === "success" ? CheckCircle : tone === "danger" ? XCircle : CircleDashed
  return (
    <span className={cn("inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap", toneClasses[tone].chip)}>
      <Glyph className="size-3.5" weight={tone === "neutral" ? "bold" : "fill"} aria-hidden />
      {result}
    </span>
  )
}

const all = "__all__"

export function AcceptanceTab() {
  const { id, detailed, page } = useRequestPage<AcceptancePage>("acceptance")
  const [q, setQ] = useState("")
  const [result, setResult] = useState<ResultFilter>("all")
  const [lane, setLane] = useState(all)
  const [tier, setTier] = useState(all)

  const rows = page.data?.rows ?? []
  const lanes = [...new Map(rows.map((r) => [r.lane, r.task])).entries()]
  const tiers = [...new Set(rows.map((r) => r.tier))].sort()
  const laneItems = [{ value: all, label: "All parts" }, ...lanes.map(([v, t]) => ({ value: v, label: t.slice(0, 60) }))]
  const tierItems = [{ value: all, label: "All kinds" }, ...tiers.map((t) => ({ value: t, label: t }))]

  return (
    <RequestFrame id={id} tab="acceptance" page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          if (d.rows.length === 0)
            return (
              <Empty className="border">
                <EmptyHeader>
                  <EmptyMedia variant="icon">
                    <ListChecks />
                  </EmptyMedia>
                  <EmptyTitle>Nothing is planned yet</EmptyTitle>
                  <EmptyDescription>The Analyzer maps each requirement to its test when a task starts.</EmptyDescription>
                </EmptyHeader>
              </Empty>
            )
          const count = (k: ResultFilter) => d.rows.filter((r) => kindOf(r) === k).length
          const passing = count("pass")
          const shown = d.rows.filter((r) => (result === "all" || kindOf(r) === result) && (lane === all || r.lane === lane) && (tier === all || r.tier === tier) && matches(q, r.id, r.name, r.task, r.test, r.code.join(" ")))
          return (
            <div className="space-y-4">
              <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
                <StatTile label="Checks" info={stat["Checks"]} value={d.rows.length} />
                <StatTile label="Passing" info={stat["Passing"]} value={passing} />
                <StatTile label="Failing" info={stat["Failing"]} value={count("fail")} />
                <StatTile label="Not checked yet" info={stat["Not checked yet"]} value={count("pending")} />
              </div>
              <Meter value={passing} max={d.rows.length} tone="bg-emerald-500" className="h-2.5" />
              <p className="text-muted-foreground text-sm">Every requirement and scenario of the conversation, the test that checks it{detailed ? ", the code that changed for it," : ""} and where it stands.</p>

              <div className="flex flex-wrap items-center gap-2">
                <SearchInput value={q} onChange={setQ} label="Search checks" placeholder="Search checks, tests, files" className="w-full sm:w-72" />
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
              </div>
              <Chips
                label="Result"
                value={result}
                onChange={setResult}
                options={[
                  { value: "all", label: "All", count: d.rows.length },
                  { value: "pass", label: "Passing", count: passing },
                  { value: "fail", label: "Failing", count: count("fail") },
                  { value: "pending", label: "Not checked yet", count: count("pending") },
                ]}
              />

              {shown.length === 0 ? (
                <p className="text-muted-foreground py-8 text-center text-sm">No check matches.</p>
              ) : (
                <ScrollRegion label="Checks" className="rounded-xl border">
                  <Table className="table-fixed">
                    <TableHeader>
                      <TableRow>
                        <TableHead className="w-32">Id</TableHead>
                        <TableHead className="w-[30%]">What</TableHead>
                        <TableHead className="w-[22%]">Test</TableHead>
                        {detailed && <TableHead className="w-[22%]">Code</TableHead>}
                        <TableHead className="w-40">Result</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {shown.map((r) => (
                        <TableRow key={`${r.lane}-${r.id}`}>
                          <TableCell className="min-w-28 align-top font-mono text-xs break-all whitespace-normal">{r.id}</TableCell>
                          <TableCell className="min-w-56 align-top whitespace-normal">
                            <ClampText text={r.name} title={r.id} lines={2} />
                            <p className="text-muted-foreground mt-1 line-clamp-1 text-xs">{r.task}</p>
                          </TableCell>
                          <TableCell className="min-w-40 align-top whitespace-normal">
                            <ClampText text={r.test} title="Test" lines={2} className="font-mono text-xs" />
                            <p className="text-muted-foreground mt-1 text-xs">{r.tier}</p>
                          </TableCell>
                          {detailed && (
                            <TableCell className="min-w-44 align-top whitespace-normal">
                              {r.code.length === 0 ? <span className="text-muted-foreground text-xs">none</span> : <ClampText text={r.code.join("\n")} title={`Code for ${r.id}`} lines={2} className="font-mono text-xs" />}
                            </TableCell>
                          )}
                          <TableCell className="align-top">
                            <ResultBadge result={r.result} />
                          </TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                </ScrollRegion>
              )}
              <p className="text-muted-foreground text-xs tabular-nums" aria-live="polite">
                {shown.length.toLocaleString("en-US")} of {d.rows.length.toLocaleString("en-US")} checks shown
              </p>
            </div>
          )
        }}
      </Loaded>
    </RequestFrame>
  )
}
