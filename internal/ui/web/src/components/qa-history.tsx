import { CaretDown, CheckCircle, Question } from "@phosphor-icons/react"
import { useState } from "react"

import type { ContextQuestion, GivenAnswer } from "@/api/types"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/optics/collapsible"
import { formatTime } from "@/lib/format"
import { cn } from "@/lib/utils"

export const optionLetter = (index: number): string => String.fromCharCode(65 + index)

export const optionValue = (o: { value?: string; label: string }): string => o.value || o.label

/** Splits a multi-select answer ("a; b") into its parts; any other answer is one part. */
export const answerParts = (answer: string): string[] =>
  answer
    .split(/;\s*/)
    .map((p) => p.trim())
    .filter(Boolean)

/** The indexes of the options an answer picked, and what is left of the answer once those are taken out. */
export function matchOptions(q: ContextQuestion | undefined, answer: string): { chosen: number[]; custom: string } {
  const options = q?.options ?? []
  const clean = answer.trim()
  if (options.length === 0 || !clean) return { chosen: [], custom: clean }
  const whole = options.findIndex((o) => optionValue(o).trim().toLowerCase() === clean.toLowerCase() || o.label.trim().toLowerCase() === clean.toLowerCase())
  if (whole >= 0) return { chosen: [whole], custom: "" }
  const chosen: number[] = []
  const rest: string[] = []
  for (const part of answerParts(clean)) {
    const at = options.findIndex((o) => optionValue(o).trim().toLowerCase() === part.toLowerCase() || o.label.trim().toLowerCase() === part.toLowerCase())
    if (at >= 0 && !chosen.includes(at)) chosen.push(at)
    else rest.push(part)
  }
  if (chosen.length === 0) return { chosen: [], custom: clean }
  return { chosen, custom: rest.join("; ") }
}

type Row = {
  n: number
  question: ContextQuestion | undefined
  text: string
  answer: string | null
}

function QAHistoryRow({ row, detailed }: { row: Row; detailed: boolean }) {
  const options = row.question?.options ?? []
  const { chosen, custom } = row.answer === null ? { chosen: [], custom: "" } : matchOptions(row.question, row.answer)
  const others = options.filter((_, i) => !chosen.includes(i))
  return (
    <li className="grid gap-1 py-2.5 first:pt-0 last:pb-0">
      <p className="text-muted-foreground text-xs leading-snug text-pretty">{row.text}</p>
      {row.answer === null ? (
        detailed && options.length > 0 && <p className="text-muted-foreground text-xs text-pretty">Options: {options.map((o) => o.label).join(" · ")}</p>
      ) : (
        <p data-picked={chosen.length > 0 ? "true" : undefined} className="text-sm leading-snug font-medium text-pretty whitespace-pre-wrap">
          {[...chosen.map((i) => options[i]!.label), ...(custom ? [custom] : [])].join("; ") || row.answer}
        </p>
      )}
      {detailed && row.answer !== null && others.length > 0 && (
        <p className="text-muted-foreground/80 text-xs text-pretty">Not chosen: {others.map((o) => o.label).join(" · ")}</p>
      )}
    </li>
  )
}

/**
 * A batch of questions in the history, folded to one line: how many were answered (or asked), by whom and when.
 * Opening it lists each question with the answer given; the detailed view adds the options that were not chosen.
 */
export function QABlock({
  questions,
  answers,
  byId,
  writer,
  ts,
  detailed = false,
}: {
  questions?: ContextQuestion[]
  answers?: GivenAnswer[]
  byId: Map<string, ContextQuestion>
  writer?: string
  ts?: number
  detailed?: boolean
}) {
  const [open, setOpen] = useState(false)
  const rows: Row[] = answers
    ? answers.map((a, i) => ({
        n: i + 1,
        question: (a.id ? byId.get(a.id) : undefined) ?? questions?.find((q) => q.text === a.question),
        text: a.question,
        answer: a.answer,
      }))
    : (questions ?? []).map((q, i) => ({ n: i + 1, question: q, text: q.text, answer: null }))
  if (rows.length === 0) return null
  const Icon = answers ? CheckCircle : Question
  return (
    <section aria-label={answers ? "Questions and answers" : "Questions asked"} className="w-full">
      <Collapsible open={open} onOpenChange={setOpen} className="bg-card/60 rounded-lg border">
        <CollapsibleTrigger className="hover:bg-accent/50 focus-visible:ring-ring/50 flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-left outline-none focus-visible:ring-2">
          <Icon className={cn("size-4 shrink-0", answers ? "text-success" : "text-muted-foreground")} weight={answers ? "fill" : "regular"} aria-hidden />
          <span className="text-sm font-medium">
            {rows.length} {rows.length === 1 ? "question" : "questions"} {answers ? "answered" : "asked"}
          </span>
          <span className="text-muted-foreground ml-auto flex min-w-0 items-center gap-2 text-xs">
            {answers && writer && (
              <span className="truncate">
                {writer}
                {ts && ts > 0 ? <time dateTime={new Date(ts * 1000).toISOString()}> · {formatTime(ts)}</time> : null}
              </span>
            )}
            <CaretDown className={cn("size-3.5 shrink-0 transition-transform motion-reduce:transition-none", open && "rotate-180")} aria-hidden />
          </span>
        </CollapsibleTrigger>
        <CollapsibleContent>
          <ol className="divide-y border-t px-3 py-3" aria-label={answers ? "Answers" : "Questions"}>
            {rows.map((row) => (
              <QAHistoryRow key={row.n} row={row} detailed={detailed} />
            ))}
          </ol>
        </CollapsibleContent>
      </Collapsible>
    </section>
  )
}
