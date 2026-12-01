import { CaretDown, CaretRight, CaretUp } from "@phosphor-icons/react"
import type { ReactNode } from "react"
import { Link } from "react-router"

import type { Attention, Headline } from "@/components/evidence/summary"
import { Button } from "@/components/optics/button"
import { cn } from "@/lib/utils"
import { Tip } from "@/components/optics/tooltip"

const edge: Record<Attention, string | null> = {
  none: null,
  "needs-you": "kerb",
  failed: "kerb-danger",
  finished: null,
}

/**
 * The first thing every evidence tab says: the answer in one sentence, a line of context and the one thing to do next.
 * A striped edge marks a tab that needs a person (orchid) or has a failed gate (red); a chequered line closes a tab that is finished.
 */
export function EvidenceHeadline({ headline, sub, attention, action }: Headline & { action?: ReactNode }) {
  const stripe = edge[attention]
  return (
    <header className={cn("relative flex flex-wrap items-end justify-between gap-x-8 gap-y-3 pb-4", stripe && "pl-5")}>
      {stripe && <span aria-hidden className={cn("absolute inset-y-0.5 left-0 w-1 rounded-full", stripe)} />}
      <div className="min-w-0 max-w-3xl">
        <h2 className="text-2xl leading-tight font-semibold tracking-tight text-balance md:text-3xl">{headline}</h2>
        {sub && <p className="text-muted-foreground mt-2 text-sm text-pretty">{sub}</p>}
      </div>
      {action}
      {attention === "finished" && <span aria-hidden className="chequered absolute inset-x-0 bottom-0 h-2 [mask-image:linear-gradient(to_right,black,transparent_60%)]" />}
    </header>
  )
}

/** A titled group of rows. The count says how many; `action` is the one thing to do with the group. */
export function Section({ title, count, action, children }: { title: string; count?: number; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="space-y-2">
      <div className="flex items-center justify-between gap-3">
        <h3 className="text-sm font-semibold">
          {title}
          {count !== undefined && <span className="text-muted-foreground ml-2 font-normal tabular-nums">{count.toLocaleString("en-US")}</span>}
        </h3>
        {action}
      </div>
      {children}
    </section>
  )
}

/** The rows of one section, in one bordered surface. */
export function Rows({ label, children, className }: { label: string; children: ReactNode; className?: string }) {
  return (
    <ul aria-label={label} className={cn("bg-card divide-y overflow-hidden rounded-xl border", className)}>
      {children}
    </ul>
  )
}

/** One row: an icon, the content, what to do next. `edge` is the kerb on the row's left side; `active` marks the row an address points at. */
export function Row({ id, edge, active, icon, trailing, children }: { id?: string; edge?: "needs-you" | "failed"; active?: boolean; icon: ReactNode; trailing?: ReactNode; children: ReactNode }) {
  return (
    <li id={id} className={cn("relative flex items-start gap-3 py-3 pr-4 pl-5 scroll-mt-4", active && "bg-accent/50")}>
      {edge && <span aria-hidden className={cn("absolute inset-y-0 left-0 w-1", edge === "failed" ? "kerb-danger" : "kerb")} />}
      <span className="mt-0.5 grid size-5 shrink-0 place-items-center">{icon}</span>
      <div className="min-w-0 flex-1">{children}</div>
      {trailing && <div className="flex shrink-0 items-center gap-2 self-center">{trailing}</div>}
    </li>
  )
}

/** The quiet button under a capped list: "Show all 11" and back. */
export function MoreButton({ hidden, open, noun, onClick }: { hidden: number; open: boolean; noun: string; onClick: () => void }) {
  if (hidden === 0 && !open) return null
  return (
    <Button variant="ghost" size="sm" onClick={onClick} className="text-muted-foreground">
      {open ? (
        <>
          <CaretUp aria-hidden /> Show fewer
        </>
      ) : (
        <>
          <CaretDown aria-hidden /> Show {hidden.toLocaleString("en-US")} more {noun}
        </>
      )}
    </Button>
  )
}

/** The link from a short answer to its proof. It goes to the detailed view, scrolled to the item. */
export function ProofLink({ to, children = "Details" }: { to: string; children?: ReactNode }) {
  return (
    <Link to={to} className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 inline-flex items-center gap-0.5 rounded text-xs font-medium underline-offset-4 outline-none hover:underline focus-visible:ring-2">
      {children}
      <CaretRight className="size-3" aria-hidden />
    </Link>
  )
}

/** A line or two of a longer text in a short list. The whole text is in the detailed view, one link away. */
export function Brief({ text, lines = 2, className }: { text: string; lines?: 1 | 2 | 3; className?: string }) {
  return (
    <Tip label={text}>
      <p className={cn("break-words text-pretty", lines === 1 ? "line-clamp-1" : lines === 2 ? "line-clamp-2" : "line-clamp-3", className)}>{text}</p>
    </Tip>
  )
}
