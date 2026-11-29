import { MagicWand, Scales } from "@phosphor-icons/react"
import { useState } from "react"

import type { DecisionsPage } from "@/api/types"
import { BusyBanner, FailedBanner } from "@/components/banners"
import { Loaded, PageSkeleton } from "@/components/page"
import { Badge } from "@/components/optics/badge"
import { Button } from "@/components/optics/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/optics/table"
import { ScrollRegion } from "@/components/scroll-region"
import { ClampText, SearchInput } from "@/components/ui-kit"
import { matches } from "@/lib/format"
import { useActions, type RunAction } from "@/lib/use-actions"
import { useRequestPage } from "@/lib/use-request"
import { RequestFrame } from "@/components/request-frame"

type Decision = DecisionsPage["decisions"][number]

function ChangeForm({ d, id, pending, run }: { d: Decision; id: string; pending: boolean; run: RunAction }) {
  const [to, setTo] = useState("")
  const inputId = `change-${d.id}`
  return (
    <form
      className="mt-4 flex flex-col gap-3 border-t pt-4 sm:flex-row sm:items-end"
      onSubmit={(e) => {
        e.preventDefault()
        void run(`/api/c/${id}/change`, { decision: d.id, to }, "Change requested.").then((ok) => ok && setTo(""))
      }}
    >
      <div className="grid flex-1 gap-1.5">
        <Label htmlFor={inputId}>Change this to</Label>
        <Input id={inputId} value={to} onChange={(e) => setTo(e.target.value)} required autoComplete="off" list={`${inputId}-options`} />
        <datalist id={`${inputId}-options`}>
          {d.options.map((o) => (
            <option key={o} value={o} />
          ))}
        </datalist>
      </div>
      <Button type="submit" variant="secondary" size="lg" disabled={pending}>
        Change this
      </Button>
    </form>
  )
}

export function DecisionsTab() {
  const { id, detailed, page } = useRequestPage<DecisionsPage>("decisions")
  const { pending, run } = useActions(page.refetch)
  const [q, setQ] = useState("")

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const rows = d.decisions.filter((x) => matches(q, x.question, x.choice, x.reason, x.by))
          return (
            <div className="space-y-4">
              {d.busy && <BusyBanner>The factory is working on your change. This page refreshes by itself.</BusyBanner>}
              <FailedBanner failed={d.failed} />
              {d.decisions.length === 0 ? (
                <Empty className="border">
                  <EmptyHeader>
                    <EmptyMedia variant="icon">
                      <Scales />
                    </EmptyMedia>
                    <EmptyTitle>No decisions</EmptyTitle>
                    <EmptyDescription>Nothing was chosen for you.</EmptyDescription>
                  </EmptyHeader>
                </Empty>
              ) : (
                <>
                  <div className="flex flex-wrap items-center gap-3">
                    <SearchInput value={q} onChange={setQ} label="Search decisions" placeholder="Search decisions" className="w-full sm:w-72" />
                    <span className="text-muted-foreground text-sm tabular-nums" aria-live="polite">
                      {rows.length.toLocaleString("en-US")} of {d.decisions.length.toLocaleString("en-US")}
                    </span>
                  </div>
                  {rows.length === 0 ? (
                    <p className="text-muted-foreground py-8 text-center text-sm">No decision matches.</p>
                  ) : detailed ? (
                    <ScrollRegion label="Decisions" className="rounded-xl border">
                      <Table className="table-fixed">
                        <TableHeader>
                          <TableRow>
                            <TableHead className="w-[26%]">Question</TableHead>
                            <TableHead className="w-[28%]">Choice</TableHead>
                            <TableHead className="w-[14%]">Options</TableHead>
                            <TableHead className="w-[22%]">Why</TableHead>
                            <TableHead className="w-[10%]">By</TableHead>
                          </TableRow>
                        </TableHeader>
                        <TableBody>
                          {rows.map((x) => (
                            <TableRow key={x.id}>
                              <TableCell className="min-w-44 align-top whitespace-normal">
                                <ClampText text={x.question} title="Question" lines={2} />
                              </TableCell>
                              <TableCell className="min-w-44 align-top font-medium whitespace-normal">
                                <ClampText text={x.choice} title="Choice" lines={2} />
                              </TableCell>
                              <TableCell className="text-muted-foreground min-w-32 align-top whitespace-normal">
                                <ClampText text={x.options.join("\n")} title="Options" lines={2} />
                              </TableCell>
                              <TableCell className="min-w-44 align-top whitespace-normal">
                                <ClampText text={x.reason} title="Why" lines={2} />
                              </TableCell>
                              <TableCell className="text-muted-foreground align-top font-mono text-xs break-all whitespace-normal">{x.by}</TableCell>
                            </TableRow>
                          ))}
                        </TableBody>
                      </Table>
                    </ScrollRegion>
                  ) : (
                    <ul className="grid gap-4 md:grid-cols-2 2xl:grid-cols-3">
                      {rows.map((x) => (
                        <li key={x.id} className="bg-card flex flex-col rounded-xl border p-5 shadow-xs">
                          <ClampText text={x.question} title="Question" lines={3} className="font-serif text-2xl leading-snug tracking-tight" />
                          <div className="mt-4 flex flex-wrap items-start gap-2 text-sm">
                            <Badge variant="secondary" className="h-6 shrink-0 gap-1.5 px-2.5 text-xs">
                              <MagicWand aria-hidden /> Chosen for you
                            </Badge>
                            <ClampText text={x.choice} title="Choice" lines={3} className="min-w-48 flex-1 font-semibold" />
                          </div>
                          {x.reason && <ClampText text={x.reason} title="Why" lines={3} className="text-muted-foreground mt-2 text-sm" />}
                          {d.access.acceptor && x.changeable && <ChangeForm d={x} id={id} pending={pending} run={run} />}
                        </li>
                      ))}
                    </ul>
                  )}
                </>
              )}
            </div>
          )
        }}
      </Loaded>
    </RequestFrame>
  )
}
