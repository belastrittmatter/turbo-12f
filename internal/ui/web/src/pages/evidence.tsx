import { Brain, CheckCircle, ChatsCircle, ClipboardText, FlowArrow, MagicWand, Pulse, Rows, SquaresFour, Star } from "@phosphor-icons/react"
import { useEffect, useState } from "react"
import { useParams } from "react-router"

import type { ConversationPage, ProgressPage, QuestionEntry, QuestionsPage, TracePage } from "@/api/types"
import { ActivityLog } from "@/components/activity-log"
import { BusyBanner, FailedBanner } from "@/components/banners"
import { FactoryDiagram } from "@/components/factory-diagram"
import { LaneGrid } from "@/components/lane-grid"
import { LaneSummaryCard } from "@/components/lane-summary"
import { Markdown } from "@/components/markdown"
import { Loaded, PageSkeleton } from "@/components/page"
import { Badge } from "@/components/optics/badge"
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from "@/components/optics/empty"
import { PartRow } from "@/components/part-row"
import { RequestFrame } from "@/components/request-frame"
import { StepLabel } from "@/components/step-name"
import { Chips, ClampText, SearchInput, Tile } from "@/components/ui-kit"
import { matches } from "@/lib/format"
import { apiPath } from "@/lib/request-tabs"
import { usePage } from "@/lib/use-page"
import { useRequestPage } from "@/lib/use-request"
import { cn } from "@/lib/utils"

const tips = {
  questions: "Every question the factory asked, the options it offered, and what was chosen.",
  plan: "What the factory planned to build, in plain words, and how far each part has come.",
  mustHaves: "The things the factory needs to know before it starts, and what it understood.",
  parts: "The parts of the plan and where each one stands.",
  flow: "Live map of the conversation from prompt to release. Drag to pan, zoom or open fullscreen, and click any node for details.",
  grid: "Every part against every step. Hover an icon for the step and its result.",
  lanes: "Each part with the steps it went through. Open a part to see what each step did.",
  events: "Every event on this conversation in order. Search or filter, and open a line for its details.",
}

type StatusFilter = "all" | "open" | "answered" | "decided"

const statusText: Record<string, string> = {
  answered: "Answered",
  replied: "Answered in your own words",
  decided: "Decided for you",
  open: "Waiting for an answer",
}

const statusClass: Record<string, string> = {
  answered: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
  replied: "bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
  decided: "bg-blue-500/10 text-blue-700 dark:text-blue-300",
  open: "bg-amber-500/15 text-amber-800 dark:text-amber-300",
}

function filterOf(q: QuestionEntry): StatusFilter {
  if (q.status === "open") return "open"
  if (q.status === "decided") return "decided"
  return "answered"
}

function QuestionCard({ q, index }: { q: QuestionEntry; index: number }) {
  const chosen = q.options.some((o) => o.chosen)
  const customAnswer = q.answer !== "" && !chosen && q.status !== "decided"
  return (
    <li className="bg-card flex flex-col gap-3 rounded-xl border p-5 shadow-xs">
      <div className="text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
        <span className="font-mono tabular-nums">Q{index + 1}</span>
        <StepLabel id={q.asker} className="text-xs" />
        {q.turn ? <span>Round {q.turn}</span> : null}
        {q.lane && <span className="font-mono">{q.lane}</span>}
        <Badge variant="outline" className={cn("ml-auto h-6 gap-1 border-transparent px-2.5 text-xs", statusClass[q.status])}>
          {q.status === "decided" ? <MagicWand aria-hidden /> : q.status === "open" ? null : <CheckCircle weight="fill" aria-hidden />}
          {statusText[q.status] ?? q.status}
        </Badge>
      </div>
      <ClampText text={q.text} title="Question" lines={4} className="font-serif text-xl leading-snug tracking-tight" />
      {q.why && <ClampText text={q.why} title="Why it was asked" lines={3} className="text-muted-foreground text-sm" />}
      {q.options.length > 0 && (
        <ul className="grid gap-2 sm:grid-cols-2" aria-label="Options">
          {q.options.map((o) => (
            <li
              key={o.label}
              className={cn("flex min-w-0 items-start gap-2.5 rounded-lg border px-3 py-2 text-sm", o.chosen ? "border-emerald-500/50 bg-emerald-500/5" : "bg-background")}
              aria-current={o.chosen ? "true" : undefined}
            >
              <span aria-hidden className={cn("mt-0.5 grid size-4 shrink-0 place-items-center rounded-full border", o.chosen ? "border-emerald-600 bg-emerald-600 text-white" : "border-muted-foreground/40")}>
                {o.chosen && <CheckCircle className="size-4" weight="fill" />}
              </span>
              <span className="min-w-0 flex-1">
                <span className={cn("block break-words", o.chosen && "font-medium")}>{o.label}</span>
                {o.description && <span className="text-muted-foreground block text-xs break-words">{o.description}</span>}
              </span>
              {o.recommended && (
                <Badge variant="secondary" className="h-5 shrink-0 gap-1 px-1.5 text-[0.6875rem]">
                  <Star weight="fill" aria-hidden /> Suggested
                </Badge>
              )}
              {o.chosen && <span className="sr-only">Chosen</span>}
            </li>
          ))}
        </ul>
      )}
      {customAnswer && (
        <div className="rounded-lg border border-emerald-500/50 bg-emerald-500/5 px-3 py-2">
          <p className="text-muted-foreground text-xs">{q.status === "replied" ? "Your reply" : "Answer"}</p>
          <ClampText text={q.answer} title="Answer" lines={4} className="text-sm" />
        </div>
      )}
      {q.status === "decided" && (
        <p className="text-muted-foreground text-sm">
          The factory chose for you{q.recommended ? <>: <span className="text-foreground font-medium">{q.recommended}</span></> : "."}
        </p>
      )}
    </li>
  )
}

export function QuestionsTab() {
  const { id, page } = useRequestPage<QuestionsPage>("questions")
  const [q, setQ] = useState("")
  const [status, setStatus] = useState<StatusFilter>("all")

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const counts = { all: d.questions.length, open: 0, answered: 0, decided: 0 }
          for (const x of d.questions) counts[filterOf(x)]++
          const rows = d.questions
            .map((x, i) => ({ x, i }))
            .filter(({ x }) => (status === "all" || filterOf(x) === status) && matches(q, x.text, x.why ?? "", x.answer, ...x.options.map((o) => o.label)))
          return (
            <div className="space-y-4">
              {d.busy && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
              <FailedBanner failed={d.failed} />
              {d.questions.length === 0 ? (
                <Empty className="border">
                  <EmptyHeader>
                    <EmptyMedia variant="icon">
                      <ChatsCircle />
                    </EmptyMedia>
                    <EmptyTitle>No questions yet</EmptyTitle>
                    <EmptyDescription>When the factory needs to know something, the question and the answer are kept here.</EmptyDescription>
                  </EmptyHeader>
                </Empty>
              ) : (
                <>
                  <div className="flex flex-wrap items-center gap-3">
                    <SearchInput value={q} onChange={setQ} label="Search questions" placeholder="Search questions" className="w-full sm:w-72" />
                    <Chips
                      label="Question status"
                      value={status}
                      onChange={setStatus}
                      options={[
                        { value: "all", label: `All (${counts.all})` },
                        { value: "open", label: `Open (${counts.open})` },
                        { value: "answered", label: `Answered (${counts.answered})` },
                        { value: "decided", label: `Decided for you (${counts.decided})` },
                      ]}
                    />
                  </div>
                  {rows.length === 0 ? (
                    <p className="text-muted-foreground py-8 text-center text-sm">No question matches.</p>
                  ) : (
                    <ol className="grid gap-4 xl:grid-cols-2" aria-label="Questions">
                      {rows.map(({ x, i }) => (
                        <QuestionCard key={x.id} q={x} index={i} />
                      ))}
                    </ol>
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

export function PlanTab() {
  const { id, page } = useRequestPage<ConversationPage>("conversation")
  const progress = usePage<ProgressPage>(apiPath(id, "progress", false), 5000)

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => {
          const text = d.confirmedPlain ?? d.plain
          const given = d.mustHaves?.filter((m) => m.given) ?? []
          return (
            <div className="grid items-start gap-4 xl:grid-cols-[minmax(0,1fr)_24rem]">
              <Tile
                id="plan"
                info={tips.plan}
                title="The plan in plain words"
                icon={<ClipboardText aria-hidden />}
                action={
                  <Badge variant={d.confirmed ? "secondary" : "outline"} className="h-6 px-2.5 text-xs">
                    {d.confirmed ? "Confirmed" : "Draft"}
                  </Badge>
                }
              >
                {text ? (
                  <Markdown className="text-sm [&_p]:my-1.5 [&_p]:leading-6 [&_li]:leading-6 [&_h1]:text-2xl [&_h2]:text-base">{text}</Markdown>
                ) : (
                  <p className="text-muted-foreground text-sm">There is no plan yet. It appears here once the factory has the answers it needs.</p>
                )}
              </Tile>
              <div className="space-y-4">
                {given.length > 0 && (
                  <Tile id="musthaves" info={tips.mustHaves} title="What the factory understood" icon={<CheckCircle aria-hidden />}>
                    <dl className="divide-y">
                      {given.map((m) => (
                        <div key={m.key} className="py-2 first:pt-0 last:pb-0">
                          <dt className="text-muted-foreground text-xs">{m.label}</dt>
                          <dd className="text-sm">{m.summary ? <ClampText text={m.summary} title={m.label} lines={3} /> : "Given"}</dd>
                        </div>
                      ))}
                    </dl>
                  </Tile>
                )}
                <Tile id="parts" info={tips.parts} title="Parts" icon={<SquaresFour aria-hidden />}>
                  <Loaded page={progress} skeleton={<PageSkeleton rows={2} />}>
                    {(p) =>
                      p.lanes.length === 0 ? (
                        <p className="text-muted-foreground text-sm">The parts are listed once the plan is confirmed and the factory splits the work.</p>
                      ) : (
                        <ul className="space-y-2">
                          {p.lanes.map((l) => (
                            <PartRow key={l.lane} title={l.title} lane={l.lane} state={l.state} reason={l.reason} />
                          ))}
                        </ul>
                      )
                    }
                  </Loaded>
                </Tile>
              </div>
            </div>
          )
        }}
      </Loaded>
    </RequestFrame>
  )
}

function Lanes({ id, bump }: { id: string; bump: number }) {
  const page = usePage<TracePage>(apiPath(id, "trace", true), 5000)
  const refetch = page.refetch

  useEffect(() => {
    if (bump > 0) refetch()
  }, [bump, refetch])

  return (
    <Loaded page={page} skeleton={<PageSkeleton rows={2} />}>
      {(d) => (
        <Tile id="lanes" info={tips.lanes} title="Parts, step by step" icon={<Rows aria-hidden />}>
          {d.lanes.length === 0 ? (
            <p className="text-muted-foreground text-sm">Nothing has run yet.</p>
          ) : (
            <div className="space-y-3">
              {d.lanes.map((l) => (
                <LaneSummaryCard key={l.lane} lane={l} />
              ))}
            </div>
          )}
        </Tile>
      )}
    </Loaded>
  )
}

export function FactoryTab() {
  const { id, detailed, page } = useRequestPage<ProgressPage>("progress")
  const [bump, setBump] = useState(0)
  const refetchPage = page.refetch
  const handleSeqAdvance = () => {
    refetchPage()
    setBump((n) => n + 1)
  }

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={4} />}>
        {(d) => (
          <div className="space-y-4">
            {(d.busy || d.building) && <BusyBanner>The factory is working on this. This page refreshes by itself.</BusyBanner>}
            <FailedBanner failed={d.failed} />
            <Tile id="flow" info={tips.flow} title="Live pipeline" icon={<FlowArrow aria-hidden />}>
              <FactoryDiagram id={id} detailed={detailed} onSeqAdvance={handleSeqAdvance} />
            </Tile>
            <Tile id="grid" info={tips.grid} title="Parts by step" icon={<Brain aria-hidden />}>
              <LaneGrid steps={d.steps} lanes={d.lanes} />
            </Tile>
            <Lanes id={id} bump={bump} />
          </div>
        )}
      </Loaded>
    </RequestFrame>
  )
}

export function LogsTab() {
  const { id = "" } = useParams()
  const page = usePage<TracePage>(apiPath(id, "trace", true), 5000)

  return (
    <RequestFrame id={id} page={page}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => (
          <Tile id="events" info={tips.events} title="Every event" icon={<Pulse aria-hidden />}>
            <ActivityLog events={d.events} pageSize={80} />
          </Tile>
        )}
      </Loaded>
    </RequestFrame>
  )
}
