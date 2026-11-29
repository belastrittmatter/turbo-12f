import { CheckCircle, Question } from "@phosphor-icons/react"

import type { ContextQuestion, GivenAnswer } from "@/api/types"
import { Badge } from "@/components/optics/badge"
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

type Row = { n: number; question: ContextQuestion | undefined; text: string; answer: string | null }

function QAHistoryRow({ row }: { row: Row }) {
  const options = row.question?.options ?? []
  const { chosen, custom } = row.answer === null ? { chosen: [], custom: "" } : matchOptions(row.question, row.answer)
  return (
    <li className="grid gap-2">
      <div className="flex items-start gap-2.5">
        <span className="bg-muted text-muted-foreground mt-0.5 grid h-5 min-w-7 shrink-0 place-items-center rounded-md px-1 text-[0.6875rem] font-semibold tabular-nums">Q{row.n}</span>
        <p className="text-sm leading-snug font-medium text-pretty">{row.text}</p>
      </div>
      {options.length > 0 && (
        <ul className="ml-9 grid gap-1 sm:grid-cols-2" aria-label="Options">
          {options.map((o, i) => {
            const picked = chosen.includes(i)
            return (
              <li
                key={`${i}-${o.label}`}
                data-picked={picked ? "true" : undefined}
                className={cn(
                  "flex items-start gap-2 rounded-lg border px-2.5 py-1.5 text-xs",
                  picked ? "border-primary/50 bg-primary/10 text-foreground" : "text-muted-foreground bg-transparent",
                )}
              >
                <span className={cn("grid size-4 shrink-0 place-items-center rounded text-[0.625rem] font-semibold", picked ? "bg-primary text-primary-foreground" : "bg-muted")}>{optionLetter(i)}</span>
                <span className="min-w-0 flex-1 text-pretty">{o.label}</span>
                {picked && <CheckCircle className="text-primary size-3.5 shrink-0" weight="fill" aria-label="Chosen" />}
              </li>
            )
          })}
        </ul>
      )}
      <div className="ml-9">
        {row.answer === null ? (
          <p className="text-muted-foreground text-xs">Answered in the reply below, not question by question.</p>
        ) : options.length === 0 || custom ? (
          <p className="bg-muted/50 rounded-lg border px-2.5 py-1.5 text-sm whitespace-pre-wrap text-pretty">
            {options.length > 0 && <span className="text-muted-foreground mr-1.5 text-xs">Own answer:</span>}
            {custom || row.answer}
          </p>
        ) : null}
      </div>
    </li>
  )
}

/**
 * A batch of questions in the history. With `answers` it is the person's reply (question, options with the chosen ones
 * highlighted, answer, who and when); without them it lists what was asked.
 */
export function QABlock({
  questions,
  answers,
  byId,
  writer,
  ts,
}: {
  questions?: ContextQuestion[]
  answers?: GivenAnswer[]
  byId: Map<string, ContextQuestion>
  writer?: string
  ts?: number
}) {
  const rows: Row[] = answers
    ? answers.map((a, i) => ({ n: i + 1, question: (a.id ? byId.get(a.id) : undefined) ?? questions?.find((q) => q.text === a.question), text: a.question, answer: a.answer }))
    : (questions ?? []).map((q, i) => ({ n: i + 1, question: q, text: q.text, answer: null }))
  if (rows.length === 0) return null
  return (
    <section aria-label={answers ? "Questions and answers" : "Questions asked"} className="bg-card w-full rounded-xl border border-l-4 border-l-primary/60 p-3.5 sm:p-4">
      <header className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <span className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium tracking-wider uppercase">
          <Question className="size-3.5" aria-hidden /> {answers ? "Questions & answers" : "Questions asked"}
          <Badge variant="outline" className="text-[0.6875rem] normal-case">
            {rows.length} {rows.length === 1 ? "question" : "questions"}
          </Badge>
        </span>
        {answers && writer && (
          <span className="text-muted-foreground text-xs">
            Answered by {writer}
            {ts && ts > 0 ? <time dateTime={new Date(ts * 1000).toISOString()}> · {formatTime(ts)}</time> : null}
          </span>
        )}
      </header>
      <ol className="grid gap-4">
        {rows.map((row) => (
          <QAHistoryRow key={row.n} row={row} />
        ))}
      </ol>
    </section>
  )
}
