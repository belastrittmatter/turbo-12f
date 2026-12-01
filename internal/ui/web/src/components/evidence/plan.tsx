import { CheckCircle } from "@phosphor-icons/react"
import { useState } from "react"
import { Link } from "react-router"

import type { Lane, MustHaveStatus } from "@/api/types"
import { proofPath, useCapped } from "@/components/evidence/anchor"
import { EvidenceHeadline, MoreButton, ProofLink, Row, Rows, Section } from "@/components/evidence/frame"
import { planHeadline } from "@/components/evidence/summary"
import { Markdown } from "@/components/markdown"
import { Button } from "@/components/optics/button"
import { stateInfo, toneClasses } from "@/components/status"
import { conversationPath } from "@/lib/request-tabs"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

export type PlanData = { confirmed: boolean; text: string | null; understood: MustHaveStatus[]; lanes: Lane[] }

function PartLine({ lane, conversation, detailed }: { lane: Lane; conversation: string; detailed: boolean }) {
  const info = stateInfo(lane.state)
  const attention = info.tone === "danger" ? "failed" : lane.state === "Waiting for your OK" ? "needs-you" : undefined
  const ready = info.tone === "success"
  return (
    <Row
      edge={attention}
      icon={<info.icon className={cn("size-4", toneClasses[info.tone].text)} weight={ready ? "fill" : "bold"} aria-label={lane.state} />}
      trailing={attention || detailed ? <ProofLink to={proofPath(conversation, "factory", `part-${lane.lane}`)}>{attention ? "See why" : "Steps"}</ProofLink> : null}
    >
      <p className="text-sm leading-snug font-medium break-words">{lane.title}</p>
      {(!ready || detailed) && (
        <p className="text-muted-foreground mt-0.5 flex flex-wrap items-baseline gap-x-2 text-xs">
          {!ready && <span className={cn("font-medium", toneClasses[info.tone].text)}>{lane.state}</span>}
          {detailed && (
            <Tip label="Part id">
              <span className="font-mono">{lane.lane}</span>
            </Tip>
          )}
        </p>
      )}
      {lane.reason && !ready && <p className="text-muted-foreground mt-0.5 text-xs break-words">{lane.reason}</p>}
    </Row>
  )
}

function PlanText({ text, confirmed, collapsed }: { text: string; confirmed: boolean; collapsed: boolean }) {
  const [open, setOpen] = useState(false)
  const clipped = collapsed && !open
  return (
    <Section
      title="The plan in plain words"
      action={
        <span className={cn("inline-flex items-center gap-1.5 text-xs font-medium", confirmed ? toneClasses.success.text : toneClasses.warn.text)}>
          {confirmed ? <CheckCircle className="size-3.5" weight="fill" aria-hidden /> : null}
          {confirmed ? "Confirmed" : "Draft"}
        </span>
      }
    >
      <div className="bg-card relative overflow-hidden rounded-xl border px-5 py-4">
        <div className={cn("max-w-prose", clipped && "max-h-64 overflow-hidden")}>
          <Markdown className="text-sm [&_h1]:text-xl [&_h2]:text-base [&_li]:leading-6 [&_p]:my-1.5 [&_p]:leading-6">{text}</Markdown>
        </div>
        {clipped && <div aria-hidden className="from-card pointer-events-none absolute inset-x-0 bottom-12 h-16 bg-gradient-to-t to-transparent" />}
        {collapsed && (
          <Button variant="ghost" size="sm" className="text-muted-foreground mt-2" onClick={() => setOpen((o) => !o)} aria-expanded={open}>
            {open ? "Show less" : "Read the whole plan"}
          </Button>
        )}
      </div>
    </Section>
  )
}

/** What the factory took from the conversation, one line per must-have. Detailed only: the plan above already says it in full. */
function Understood({ items }: { items: MustHaveStatus[] }) {
  return (
    <Section title="What the factory understood" count={items.length}>
      <dl className="bg-card grid gap-px overflow-hidden rounded-xl border sm:grid-cols-2">
        {items.map((m) => (
          <div key={m.key} className="bg-card px-5 py-3">
            <dt className="text-muted-foreground text-xs">{m.label}</dt>
            <dd className="mt-0.5 text-sm break-words">{m.summary || "Given"}</dd>
          </div>
        ))}
      </dl>
    </Section>
  )
}

export function PlanView({ conversation, detailed, plan }: { conversation: string; detailed: boolean; plan: PlanData }) {
  const head = planHeadline(plan.lanes, plan.confirmed)
  const lanes = plan.lanes.toSorted((a, b) => stateInfo(a.state).rank - stateInfo(b.state).rank)
  const { visible, hidden, open, toggle } = useCapped(lanes, detailed ? lanes.length : 5)
  const confirm = !plan.confirmed && plan.lanes.length === 0
  return (
    <div className={cn("mx-auto space-y-6", detailed ? "max-w-5xl" : "max-w-4xl")}>
      <EvidenceHeadline
        {...head}
        action={
          confirm && (
            <Button render={<Link to={conversationPath(conversation, "")} />} size="lg">
              Review and confirm
            </Button>
          )
        }
      />
      {lanes.length > 0 && (
        <Section title="Parts" count={lanes.length}>
          <Rows label="Parts">
            {visible.map((l) => (
              <PartLine key={l.lane} lane={l} conversation={conversation} detailed={detailed} />
            ))}
          </Rows>
          {!detailed && <MoreButton hidden={hidden} open={open} noun={hidden === 1 ? "part" : "parts"} onClick={toggle} />}
        </Section>
      )}
      {plan.text ? <PlanText text={plan.text} confirmed={plan.confirmed} collapsed={!detailed} /> : lanes.length > 0 && <p className="text-muted-foreground text-sm">There is no written plan.</p>}
      {detailed && plan.understood.length > 0 && <Understood items={plan.understood} />}
    </div>
  )
}
