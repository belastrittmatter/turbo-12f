import { MagicWand, User } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import { useAnchor, proofPath, useCapped } from "@/components/evidence/anchor"
import { Brief, EvidenceHeadline, MoreButton, ProofLink, Row, Rows } from "@/components/evidence/frame"
import { decider, decisionKind, decisionsForShortList, decisionsHeadline, type Decision } from "@/components/evidence/summary"
import { Button } from "@/components/optics/button"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/optics/table"
import { Tip } from "@/components/optics/tooltip"
import { ScrollRegion } from "@/components/scroll-region"
import { StepLabel } from "@/components/step-name"
import { SearchInput } from "@/components/ui-kit"
import { matches } from "@/lib/format"
import { conversationPath } from "@/lib/request-tabs"
import type { RunAction } from "@/lib/use-actions"
import { cn } from "@/lib/utils"

type Actions = {
  acceptor: boolean
  busy: boolean
  confirmed: boolean
  pending: boolean
  run: RunAction
  conversation: string
  onNavigate?: (newId: string) => void
}

function ChangeButton({ busy, className, onClick }: { busy: boolean; className?: string; onClick: () => void }) {
  if (busy) {
    return (
      <Tip label="Wait for the running step to finish before changing a decision.">
        <Button variant="outline" size="sm" disabled focusableWhenDisabled className={className}>
          Change
        </Button>
      </Tip>
    )
  }
  return (
    <Button variant="outline" size="sm" className={className} onClick={onClick}>
      Change
    </Button>
  )
}

function ChangeForm({ d, a, onDone }: { d: Decision; a: Actions; onDone: () => void }) {
  const [to, setTo] = useState("")
  const inputId = `change-${d.id}`
  const blocked = a.pending || a.busy
  return (
    <form
      className="mt-3 flex flex-col gap-2 sm:flex-row sm:items-end"
      onSubmit={(e) => {
        e.preventDefault()
        if (blocked) return
        void a
          .run(
            `/api/c/${a.conversation}/change`,
            { decision: d.id, to },
            a.confirmed ? "Follow-up conversation started." : "Change requested.",
            (res) => {
              if (res.new_request) {
                a.onNavigate?.(res.new_request)
                return false
              }
            },
          )
          .then((ok) => {
            if (ok) {
              setTo("")
              onDone()
            }
          })
      }}
    >
      <div className="grid flex-1 gap-1.5">
        <Label htmlFor={inputId}>Change this to</Label>
        <Input id={inputId} value={to} onChange={(e) => setTo(e.target.value)} required autoComplete="off" list={`${inputId}-options`} autoFocus />
        <datalist id={`${inputId}-options`}>
          {d.options.map((o) => (
            <option key={o} value={o} />
          ))}
        </datalist>
      </div>
      <Button type="submit" variant="secondary" disabled={blocked} aria-busy={a.pending || undefined}>
        Change it
      </Button>
      <Button type="button" variant="ghost" onClick={onDone}>
        Cancel
      </Button>
    </form>
  )
}

function Decider({ by, me }: { by: string; me: string }) {
  const who = decider(by)
  if (who.kind === "role") return <StepLabel id={who.name} className="text-xs" />
  if (who.kind === "person")
    return (
      <span className="inline-flex items-center gap-1.5 text-xs">
        <User className="size-4" aria-hidden />
        {who.name === me ? "You" : who.name.split("@")[0]}
      </span>
    )
  return <span className="text-xs capitalize">{who.name}</span>
}

function DecisionLine({ d, a }: { d: Decision; a: Actions }) {
  const [changing, setChanging] = useState(false)
  const mine = decisionKind(d) === "by-you"
  return (
    <Row
      icon={mine ? <User className="size-4" aria-label="You decided" /> : <MagicWand className="text-muted-foreground size-4" aria-label="Chosen for you" />}
      trailing={
        <>
          {a.acceptor && d.changeable && !changing && <ChangeButton busy={a.busy} onClick={() => setChanging(true)} />}
          <ProofLink to={proofPath(a.conversation, "decisions", `d-${d.id}`)} />
        </>
      }
    >
      <Brief text={d.question} className="text-muted-foreground text-xs" />
      <Brief text={d.choice} className="mt-0.5 text-sm leading-snug font-medium" />
      {changing && <ChangeForm d={d} a={a} onDone={() => setChanging(false)} />}
    </Row>
  )
}

export function DecisionsSimple({ decisions, a, team }: { decisions: Decision[]; a: Actions; team: number }) {
  const head = decisionsHeadline(decisions)
  const { visible, hidden, open, toggle } = useCapped(decisionsForShortList(decisions), 5)
  return (
    <div className="mx-auto max-w-4xl space-y-4">
      <EvidenceHeadline
        {...head}
        action={
          team > 0 && (
            <Button render={<Link to={conversationPath(a.conversation, "evidence/decisions", true)} />} variant="outline">
              All {decisions.length.toLocaleString("en-US")} decisions
            </Button>
          )
        }
      />
      {visible.length > 0 && (
        <>
          <Rows label="Decisions">
            {visible.map((d) => (
              <DecisionLine key={d.id} d={d} a={a} />
            ))}
          </Rows>
          <MoreButton hidden={hidden} open={open} noun={hidden === 1 ? "decision" : "decisions"} onClick={toggle} />
        </>
      )}
    </div>
  )
}

function DecisionRow({ d, a, me, active }: { d: Decision; a: Actions; me: string; active: boolean }) {
  const [changing, setChanging] = useState(false)
  const kind = decisionKind(d)
  return (
    <TableRow
      id={`d-${d.id}`}
      className={cn(
        "scroll-mt-4",
        active && "bg-accent/50",
        "@max-2xl/main:grid @max-2xl/main:grid-cols-[minmax(0,1fr)_auto] @max-2xl/main:items-center @max-2xl/main:gap-x-3 @max-2xl/main:gap-y-1.5 @max-2xl/main:px-4 @max-2xl/main:py-3",
      )}
    >
      <TableCell className="min-w-40 align-top whitespace-normal @max-2xl/main:contents">
        <p className="text-sm leading-snug [overflow-wrap:anywhere] @max-2xl/main:text-muted-foreground @max-2xl/main:order-1 @max-2xl/main:col-span-2 @max-2xl/main:text-xs">{d.question}</p>
        {d.options.length > 0 && (
          <details className="text-muted-foreground mt-1.5 text-xs @max-2xl/main:order-6 @max-2xl/main:col-span-2 @max-2xl/main:mt-0">
            <summary className="hover:text-foreground select-none">{d.options.length} options</summary>
            <ul className="mt-1 list-disc space-y-0.5 pl-4">
              {d.options.map((o) => (
                <li key={o} className={cn("break-words", o === d.choice && "text-foreground font-medium")}>
                  {o}
                </li>
              ))}
            </ul>
          </details>
        )}
      </TableCell>
      <TableCell className="min-w-48 align-top font-medium whitespace-normal @max-2xl/main:contents">
        <p className="[overflow-wrap:anywhere] @max-2xl/main:order-2 @max-2xl/main:col-span-2">{d.choice}</p>
        {a.acceptor && d.changeable && !changing && (
          <ChangeButton busy={a.busy} className="mt-2 @max-2xl/main:order-5 @max-2xl/main:mt-0" onClick={() => setChanging(true)} />
        )}
        {changing && (
          <div className="@max-2xl/main:order-7 @max-2xl/main:col-span-2">
            <ChangeForm d={d} a={a} onDone={() => setChanging(false)} />
          </div>
        )}
      </TableCell>
      <TableCell className="text-muted-foreground min-w-48 align-top text-sm whitespace-normal [overflow-wrap:anywhere] @max-2xl/main:order-3 @max-2xl/main:col-span-2 @max-2xl/main:block @max-2xl/main:min-w-0 @max-2xl/main:p-0 @max-2xl/main:text-xs">
        {d.reason}
      </TableCell>
      <TableCell className="min-w-32 align-top whitespace-normal @max-2xl/main:order-4 @max-2xl/main:min-w-0 @max-2xl/main:p-0">
        <Decider by={d.by} me={me} />
        {kind === "for-you" && <p className="text-muted-foreground mt-1 text-xs @max-2xl/main:mt-0.5">Chosen for you</p>}
      </TableCell>
    </TableRow>
  )
}

export function DecisionsDetailed({ decisions, a, me }: { decisions: Decision[]; a: Actions; me: string }) {
  const head = decisionsHeadline(decisions)
  const [text, setText] = useState("")
  const active = useAnchor(true)
  const rows = decisions.filter((d) => matches(text, d.question, d.choice, d.reason, d.by, ...d.options))
  return (
    <div className="space-y-4">
      <EvidenceHeadline {...head} />
      {decisions.length > 0 && (
        <>
          <div className="flex flex-wrap items-center gap-3">
            <SearchInput value={text} onChange={setText} label="Search decisions" placeholder="Search decisions" className="w-full sm:w-72" />
            <span className="text-muted-foreground text-sm tabular-nums" aria-live="polite">
              {rows.length.toLocaleString("en-US")} of {decisions.length.toLocaleString("en-US")}
            </span>
          </div>
          {rows.length === 0 ? (
            <p className="text-muted-foreground py-8 text-center text-sm">No decision matches.</p>
          ) : (
            <ScrollRegion label="Decisions" className="rounded-xl border">
              <Table>
                <TableHeader className="@max-2xl/main:hidden">
                  <TableRow>
                    <TableHead>Question</TableHead>
                    <TableHead>Chosen</TableHead>
                    <TableHead>Why</TableHead>
                    <TableHead>Decided by</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {rows.map((d) => (
                    <DecisionRow key={d.id} d={d} a={a} me={me} active={active === `d-${d.id}`} />
                  ))}
                </TableBody>
              </Table>
            </ScrollRegion>
          )}
        </>
      )}
    </div>
  )
}
