import { CheckCircle, MagicWand, Pause, Play, Sparkle, Stop } from "@phosphor-icons/react"
import { useReducedMotion } from "motion/react"
import { useLayoutEffect, useRef, useState, type FormEvent } from "react"

import type { Form } from "@/api/client"
import { useLive } from "@/api/live"
import type { ConversationPage } from "@/api/types"
import { type Agent } from "@/components/agent-tile"
import { FailedBanner } from "@/components/banners"
import { BrandMark } from "@/components/brand"
import { Confirm } from "@/components/confirm"
import { ConfirmedPlanCard, DeliveryWorkspace, JourneyBar, LiveActivityCard } from "@/components/conversation-workspace"
import { GitHubProjectCard } from "@/components/github-project-card"
import { InteractiveQuestionCard } from "@/components/interactive-question-card"
import { Markdown } from "@/components/markdown"
import { MockUIStudio } from "@/components/mock-ui-studio"
import { NeedsYou } from "@/components/needs-you"
import { Loaded, PageSkeleton } from "@/components/page"
import { PromptBar } from "@/components/prompt-bar"
import { RepoNameCard } from "@/components/repo-name-card"
import { Bubble, BubbleContent } from "@/components/optics/bubble"
import { Button } from "@/components/optics/button"
import { Card } from "@/components/optics/card"
import { MessageAvatar } from "@/components/optics/message"
import { Spinner } from "@/components/optics/spinner"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/optics/tooltip"
import { InfoTip } from "@/components/ui-kit"
import { Input } from "@/components/optics/input"
import { Label } from "@/components/optics/label"
import { ChainOfThought, ChainOfThoughtContent, ChainOfThoughtHeader, ChainOfThoughtStep } from "@/components/optics/ai-elements/chain-of-thought"
import { Chat, ChatContent, ChatFooter, ChatScrollButton, ChatTurn, ChatViewport } from "@/components/optics/ai-elements/chat"
import { AIMessage, AIMessageContent } from "@/components/optics/ai-elements/message"
import { useMessageScroller, useMessageScrollerVisibility } from "@/components/optics/message-scroller"
import { ImagePreviewDialog, MessageImages, type PreviewImage } from "@/components/image-attachments"
import { IssuePicker, mergeDraftIssue, type SelectedIssue } from "@/components/issue-picker"
import { DEFAULT_MAX_ISSUES, resolveSources, revalidateIssueDraft } from "@/lib/github-issue"
import { buildTurnFormData } from "@/lib/image-attach"
import { formatTime } from "@/lib/format"
import { RequestFrame } from "@/components/request-frame"
import { useApp } from "@/lib/store"
import { plainTitle } from "@/lib/text"
import { useActions, type RunAction } from "@/lib/use-actions"
import { useRequestPage } from "@/lib/use-request"
import { fetchHome } from "@/lib/home"
import { refreshProducts } from "@/lib/products"
import { cn } from "@/lib/utils"

type Message = ConversationPage["messages"][number]

const turnPrefix = "turn-"

function Clamped({ children, fade }: { children: string; fade: string }) {
  const ref = useRef<HTMLDivElement>(null)
  const [long, setLong] = useState(false)
  const [open, setOpen] = useState(false)

  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => setLong(el.scrollHeight > 360)
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(el)
    return () => observer.disconnect()
  }, [children])

  return (
    <div>
      <div ref={ref} className={cn("relative", long && !open && "max-h-80 overflow-hidden")}>
        <Markdown className="text-sm [&_p]:my-1.5 [&_p]:leading-6 [&_li]:leading-6 [&_p:first-child]:mt-0 [&_p:last-child]:mb-0 [&_h1]:text-2xl [&_h2]:text-base">{children}</Markdown>
        {long && !open && <div aria-hidden className={cn("pointer-events-none absolute inset-x-0 bottom-0 h-16 bg-gradient-to-t to-transparent", fade)} />}
      </div>
      {long && (
        <button
          type="button"
          onClick={() => setOpen((v) => !v)}
          aria-expanded={open}
          className="text-muted-foreground hover:text-foreground focus-visible:ring-ring/50 mt-2 rounded text-xs font-medium underline underline-offset-4 outline-none focus-visible:ring-2"
        >
          {open ? "Show less" : "Show the whole message"}
        </button>
      )}
    </div>
  )
}

function FactoryAvatar() {
  return (
    <MessageAvatar className="self-start bg-transparent">
      <BrandMark className="size-7" />
    </MessageAvatar>
  )
}

function cleanFactoryMessage(text: string, hasInlinePlan: boolean, stripQuestions = false): string {
  let cleaned = text
  if (hasInlinePlan) {
    cleaned = cleaned.replace(/\n*The plan is ready\. Read it in plain words in [^\n]+\. If it is right, confirm it and we start\./g, "")
  }
  if (stripQuestions) {
    const withoutWall = cleaned.replace(/\n*To start, I still need:[\s\S]*$/m, "").trim()
    if (withoutWall.length > 0) {
      cleaned = withoutWall
    }
  }
  return cleaned.trim() || text
}

function Turn({ m, hasInlinePlan, stripQuestions = false, onPreview }: { m: Message; hasInlinePlan: boolean; stripQuestions?: boolean; onPreview: (img: PreviewImage) => void }) {
  if (m.from === "person") {
    const hasImages = Boolean(m.images && m.images.length > 0)
    return (
      <AIMessage from="user">
        <MessageAvatar className="bg-secondary text-secondary-foreground size-7 min-w-7 self-start text-xs font-semibold uppercase" aria-hidden>
          {m.writer.slice(0, 1)}
        </MessageAvatar>
        <AIMessageContent
          className="min-w-0 max-w-full"
          header={
            <span>
              {m.writer}
              {m.ts > 0 && <time dateTime={new Date(m.ts * 1000).toISOString()}> · {formatTime(m.ts)}</time>}
            </span>
          }
        >
          {m.text && <Clamped fade="from-muted">{m.text}</Clamped>}
          {hasImages && m.images && <MessageImages images={m.images} hasText={Boolean(m.text)} onPreview={onPreview} />}
        </AIMessageContent>
      </AIMessage>
    )
  }
  return (
    <AIMessage from="assistant">
      <FactoryAvatar />
      <AIMessageContent header={m.writer}>
        <Bubble variant="outline">
          <BubbleContent>
            <Clamped fade="from-background">{cleanFactoryMessage(m.text, hasInlinePlan, stripQuestions)}</Clamped>
          </BubbleContent>
        </Bubble>
      </AIMessageContent>
    </AIMessage>
  )
}

function Working({ d }: { d: ConversationPage }) {
  const answering = d.job === "ask" || !d.busy
  return (
    <AIMessage from="assistant">
      <FactoryAvatar />
      <AIMessageContent header="The factory">
        <ChainOfThought defaultOpen role="status">
          <ChainOfThoughtHeader status="active">{answering ? "Working on your answer" : "Working on this"}</ChainOfThoughtHeader>
          {answering && (
            <ChainOfThoughtContent>
              <ChainOfThoughtStep label="Read your message" status="complete" />
              <ChainOfThoughtStep label="Write the reply" status={d.pending ? "active" : "complete"} />
              <ChainOfThoughtStep label="Check the plan" status={d.pending ? "pending" : "active"} />
            </ChainOfThoughtContent>
          )}
        </ChainOfThought>
      </AIMessageContent>
    </AIMessage>
  )
}

function NotReady({ reason }: { reason: string }) {
  return (
    <AIMessage from="assistant">
      <FactoryAvatar />
      <AIMessageContent header="The factory">
        <ChainOfThought defaultOpen>
          <ChainOfThoughtHeader status="pending">Almost ready — a few details left</ChainOfThoughtHeader>
          <ChainOfThoughtContent>
            <ChainOfThoughtStep label="Check the plan" status="pending" />
            <p className="text-muted-foreground pl-7 text-sm text-pretty first-letter:uppercase">{reason}.</p>
            <p className="text-muted-foreground pl-7 text-xs text-pretty">
              Reply in the box below (or use Decide for me / Accept suggestions if shown) to finish the plan.
            </p>
          </ChainOfThoughtContent>
        </ChainOfThought>
      </AIMessageContent>
    </AIMessage>
  )
}

function Plan({
  d,
  id,
  pending,
  run,
  name,
  onNameChange,
}: {
  d: ConversationPage
  id: string
  pending: boolean
  run: RunAction
  name: string
  onNameChange: (v: string) => void
}) {
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const form: Form = d.needsName ? { name } : {}
    if (d.access.run) form.autostart = "1"
    const notice = d.access.run ? "Confirmed. Setting up the project and starting the build." : "Confirmed. The work has started."
    if (await run(`/api/c/${id}/confirm`, form, notice)) {
      void Promise.all([fetchHome().catch(() => undefined), refreshProducts()])
    }
  }
  return (
    <Card className="border-foreground/20 gap-5 p-6 ring-2 ring-foreground/5 sm:p-7" aria-labelledby="plan-title">
      <div className="flex items-center gap-2">
        <Sparkle className="size-4" aria-hidden />
        <h2 id="plan-title" className="font-serif text-2xl tracking-tight">
          The plan in plain words
        </h2>
        <InfoTip label="The plan in plain words">The factory's plan, written without jargon. Read it and confirm only if it matches what you want.</InfoTip>
      </div>
      <Markdown>{d.plain ?? ""}</Markdown>
      {d.access.acceptor ? (
        <div className="space-y-2">
          <form onSubmit={submit} className="bg-muted/50 flex flex-col gap-4 rounded-xl border p-4 sm:flex-row sm:items-end">
            {d.needsName && (
              <div className="grid flex-1 gap-1.5">
                <Label htmlFor="product-name">Name the product (lower-case, dashes)</Label>
                <Input
                  id="product-name"
                  value={name}
                  onChange={(e) => onNameChange(e.target.value)}
                  required
                  pattern="[a-z0-9][a-z0-9\-]{1,40}"
                  placeholder="bakery-blog"
                  autoComplete="off"
                  className="font-mono"
                />
              </div>
            )}
            <Button type="submit" size="lg" className="h-10 px-5 text-sm" disabled={pending}>
              <CheckCircle aria-hidden /> {d.access.run ? "Confirm & start build" : "This is right: start"}
            </Button>
          </form>
          <p className="text-muted-foreground text-xs">Need changes? Reply in the chat box below before confirming.</p>
        </div>
      ) : (
        <p className="text-muted-foreground text-sm">The person who accepts this conversation confirms the plan.</p>
      )}
    </Card>
  )
}

function MessageNav({ messages }: { messages: Message[] }) {
  const reduce = useReducedMotion() ?? false
  const { scrollToMessage } = useMessageScroller()
  const { visibleMessageIds } = useMessageScrollerVisibility()
  const people = messages.flatMap((m, i) => (m.from === "person" ? [{ m, i }] : []))
  if (people.length < 2) return null

  const top = visibleMessageIds.find((v) => v.startsWith(turnPrefix))
  const topIndex = top ? Number(top.slice(turnPrefix.length)) : -1
  let active = topIndex >= 0 ? (people[0]?.i ?? -1) : -1
  for (const p of people) if (p.i <= topIndex) active = p.i

  return (
    <nav aria-label="Your messages" className="absolute top-1/2 left-0 z-10 flex max-h-full -translate-y-1/2 flex-col items-center gap-0.5 overflow-y-auto py-2 [scrollbar-width:none]">
      {people.map(({ m, i }, n) => {
        const reply = messages.slice(i + 1, people[n + 1]?.i ?? messages.length).find((r) => r.from === "factory")
        const current = i === active
        return (
          <Tooltip key={i}>
            <TooltipTrigger
              render={
                <button
                  type="button"
                  aria-label={`Message ${n + 1} of ${people.length}: ${plainTitle(m.text).slice(0, 80)}`}
                  aria-current={current ? "true" : undefined}
                  onClick={() => scrollToMessage(`${turnPrefix}${i}`, { align: "start", behavior: reduce ? "auto" : "smooth" })}
                  className="group/dot focus-visible:ring-ring/50 grid size-5 place-items-center rounded-full outline-none focus-visible:ring-2"
                />
              }
            >
              <span
                aria-hidden
                className={cn(
                  "rounded-full transition-all",
                  current ? "bg-foreground size-2" : "bg-muted-foreground/40 group-hover/dot:bg-muted-foreground size-1.5",
                )}
              />
            </TooltipTrigger>
            <TooltipContent side="right" align="center" className="w-72">
              <p className="line-clamp-2 font-semibold">{plainTitle(m.text)}</p>
              {reply && <p className="text-muted-foreground line-clamp-3">{plainTitle(reply.text)}</p>}
              <p className="text-muted-foreground flex justify-between gap-3 text-[0.7rem]">
                <span>
                  {n + 1} of {people.length}
                </span>
                {m.ts > 0 && <time dateTime={new Date(m.ts * 1000).toISOString()}>{formatTime(m.ts)}</time>}
              </p>
            </TooltipContent>
          </Tooltip>
        )
      })}
    </nav>
  )
}

function WorkControls({ d, id, interrupted, pending, run }: { d: ConversationPage; id: string; interrupted: boolean; pending: boolean; run: RunAction }) {
  const me = useApp((s) => (s.session?.signedIn ? s.session.email : ""))
  const who = (by: string) => (by === me ? "you" : by)
  if (d.job) {
    const allowed = d.job === "run" ? d.access.run : d.access.editor
    const what = d.job === "run" ? "The build is running." : "The factory is working on your answer."
    return (
      <div role="status" className="bg-card mb-2 flex flex-wrap items-center gap-2 rounded-xl border px-3 py-2 text-sm">
        <Spinner size="size-4" className="shrink-0" aria-hidden />
        <span className="flex-1 text-pretty">{what}</span>
        {allowed && (
          <div className="flex gap-2">
            <Button type="button" variant="outline" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/pause`, {}, "Paused. Resume goes on from here.")}>
              <Pause aria-hidden /> Pause
            </Button>
            <Confirm
              trigger={
                <Button type="button" variant="outline" size="sm" disabled={pending}>
                  <Stop aria-hidden /> Stop
                </Button>
              }
              title={d.job === "run" ? "Stop the build?" : "Stop this answer?"}
              description={
                d.job === "run"
                  ? "The build ends now and cannot be resumed. Press Build it again later to start it from where the lanes stand."
                  : "The factory stops writing this reply. You can send a new message afterwards."
              }
              confirmLabel="Stop"
              destructive
              disabled={pending}
              onConfirm={() => run(`/api/c/${id}/stop`, {}, "Stopped.")}
            />
          </div>
        )}
      </div>
    )
  }
  if (d.paused) {
    const allowed = d.paused.job === "run" ? d.access.run : d.access.editor
    const ending = d.working
    return (
      <div role="status" className="bg-card mb-2 flex flex-wrap items-center gap-2 rounded-xl border border-dashed px-3 py-2 text-sm">
        <Pause className="size-4 shrink-0" aria-hidden />
        <span className="flex-1 text-pretty">
          {d.paused.job === "run" ? "The build" : "The answer"} was paused by {who(d.paused.by)} at {formatTime(d.paused.at)}.
        </span>
        {allowed && (
          <Button type="button" size="sm" disabled={pending || ending} onClick={() => void run(`/api/c/${id}/resume`, {}, "Resumed.")}>
            <Play aria-hidden /> {ending ? "Pausing…" : "Resume"}
          </Button>
        )}
      </div>
    )
  }
  if (d.stopped) {
    return (
      <div role="status" className="text-muted-foreground mb-2 flex items-center gap-2 px-1 text-sm">
        <Stop className="size-4 shrink-0" aria-hidden />
        <span className="text-pretty">
          {d.stopped.job === "run" ? "The build was stopped" : "The answer was stopped"} by {who(d.stopped.by)} at {formatTime(d.stopped.at)}.
          {d.stopped.job === "run" ? " Press Build it to start it again." : " Send a new message to go on."}
        </span>
      </div>
    )
  }
  if (interrupted) {
    return (
      <div role="status" className="bg-card mb-2 flex flex-wrap items-center gap-2 rounded-xl border border-dashed px-3 py-2 text-sm">
        <Stop className="size-4 shrink-0" aria-hidden />
        <span className="flex-1 text-pretty">The factory stopped before it answered.</span>
        {d.access.editor && (
          <Button type="button" size="sm" disabled={pending} onClick={() => void run(`/api/c/${id}/resume`, {}, "Resumed.")}>
            <Play aria-hidden /> Resume
          </Button>
        )}
      </div>
    )
  }
  return null
}

type ComposerAction =
  | { kind: "decide" }
  | { kind: "accept" }
  | { kind: "human"; hint: string }
  | { kind: "none" }

function composerAction(d: ConversationPage): ComposerAction {
  if (d.canDecide) return { kind: "decide" }
  if (d.hasSuggestions) return { kind: "accept" }
  if (d.gate.open && d.messages.some((m) => m.from === "factory")) {
    return { kind: "human", hint: "Only you can decide what remains. Answer in your own words above." }
  }
  return { kind: "none" }
}

function IssueEditor({
  d,
  id,
  pending,
  run,
  cap: initialCap,
  onClose,
}: {
  d: ConversationPage
  id: string
  pending: boolean
  run: RunAction
  cap: number
  onClose: () => void
}) {
  const attached = resolveSources(d.sources, d.source)
  const repoSlug = d.repository?.slug
  const [serverCaps, setServerCaps] = useState<Record<string, number>>({})
  const cap = (repoSlug ? serverCaps[repoSlug.toLowerCase()] : undefined) ?? initialCap
  const blocked = pending || d.busy

  const [issues, setIssues] = useState<SelectedIssue[]>(attached)
  const [draft, setDraft] = useState("")
  const [note, setNote] = useState("")
  const [error, setError] = useState<string | null>(null)
  const inFlight = useRef(false)

  const save = async (e: FormEvent) => {
    e.preventDefault()
    if (inFlight.current || blocked) return
    const merged = mergeDraftIssue(issues, draft, repoSlug, cap)
    if (merged.error !== null) {
      setError(merged.error)
      return
    }
    inFlight.current = true
    try {
      const form: Form = {}
      if (merged.issues.length > 0) {
        form.issue = merged.issues.map((i) => i.ref)
      }
      const trimmedNote = note.trim()
      if (trimmedNote) {
        form.note = trimmedNote
      }
      const notice = merged.issues.length === 0 ? "Cleared attached issues." : "Updated attached issues."
      const ok = await run(`/api/c/${id}/issues`, form, notice)
      if (ok) {
        setDraft("")
        setNote("")
        setError(null)
        onClose()
      }
    } finally {
      inFlight.current = false
    }
  }

  return (
    <Card className="mb-2 gap-3 p-3">
      <form onSubmit={(e) => void save(e)} className="grid gap-3">
        <IssuePicker
          repo={repoSlug}
          issues={issues}
          onChange={(next) => {
            setIssues(next)
            setError(null)
          }}
          onCapChange={(repo, nextCap) => {
            setServerCaps((prev) => ({ ...prev, [repo.toLowerCase()]: nextCap }))
          }}
          draftValue={draft}
          onDraftChange={(next) => {
            setDraft(next)
            setError((cur) => revalidateIssueDraft(next, cur, repoSlug))
          }}
          maxIssues={cap}
          inputId="edit-conversation-issue"
          label="Attached GitHub issues"
          externalError={error}
          disabled={blocked}
        />
        <div className="grid gap-1.5">
          <Label htmlFor="edit-issues-note" className="text-muted-foreground text-xs font-medium">
            Note for the Context creator (optional)
          </Label>
          <Input
            id="edit-issues-note"
            value={note}
            disabled={blocked}
            onChange={(e) => setNote(e.target.value)}
            placeholder="Explain why you added, removed, or replaced these issues"
            autoComplete="off"
          />
        </div>
        <div className="flex flex-wrap items-center justify-end gap-2">
          <Button type="button" variant="ghost" size="sm" disabled={blocked} onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" size="sm" disabled={blocked}>
            Save issues
          </Button>
        </div>
      </form>
    </Card>
  )
}

function Conversation({
  d,
  id,
  detailed,
  pending,
  run,
  onRefetch,
}: {
  d: ConversationPage
  id: string
  detailed: boolean
  pending: boolean
  run: RunAction
  onRefetch: () => void
}) {
  const [preview, setPreview] = useState<PreviewImage | null>(null)
  const [editingIssues, setEditingIssues] = useState(false)
  const [productNameDraft, setProductNameDraft] = useState<string | null>(null)
  const [skipMockUI, setSkipMockUI] = useState(false)
  const productName = productNameDraft ?? d.suggestedRepoName ?? ""
  const setProductName = (v: string) => setProductNameDraft(v)
  const { data: liveAgent } = useLive<Agent>("/api/agent", 15000)
  const operator = useApp((s) => s.session?.signedIn === true && s.session.operator)
  const askHalted = d.paused?.job === "ask" || d.stopped?.job === "ask"
  const working = d.job === "ask" || (d.busy && !askHalted)
  const anyWorking = working || d.busy || d.building || Boolean(d.activity)
  const interrupted = d.pending && !d.busy && d.job === "" && !d.paused && !d.stopped
  const navShown = d.messages.filter((m) => m.from === "person").length >= 2
  const composer = !d.confirmed && d.access.editor
  const blocked = pending || d.busy
  const action = composerAction(d)
  const attachedIssues = resolveSources(d.sources, d.source)
  const issueCap = d.maxIssues && d.maxIssues > 0 ? d.maxIssues : DEFAULT_MAX_ISSUES
  const hasInlinePlan = Boolean(d.plain || d.confirmedPlain)
  const showDraftRepoCard = !d.bound && !d.confirmed && !d.product && d.access.editor
  const mockUIGatePassed = !d.mockUI || d.mockUI.approved || skipMockUI
  const showPlanCard = Boolean(d.plain) && mockUIGatePassed
  const activeQuestions = d.questions ?? []
  const stripActiveQuestionWall = !d.busy && !working && !d.plain && activeQuestions.length > 0
  const lastFactoryIdx = d.messages.reduce((acc, m, i) => (m.from !== "person" ? i : acc), -1)

  const sendQuick = (form: { text: string; decide?: string }, notice: string) => {
    void run(`/api/c/${id}/answer`, buildTurnFormData(form, []), notice)
  }

  const canRetryConfirm = Boolean(d.failed && !d.confirmed && d.plain && d.access.acceptor)
  const canRetryAnswer = Boolean(d.failed && !d.confirmed && d.pending && d.access.editor)
  const retryLabel = canRetryConfirm ? "Retry confirm & setup" : canRetryAnswer ? "Retry answer" : undefined
  const onRetryFailed =
    canRetryConfirm || canRetryAnswer
      ? () => {
          if (canRetryConfirm) {
            if (d.needsName && !productName.trim()) {
              document.getElementById("product-name")?.focus()
              return
            }
            const form: Form = d.needsName ? { name: productName } : {}
            if (d.access.run) form.autostart = "1"
            void run(`/api/c/${id}/confirm`, form, "Retrying setup and build.")
            return
          }
          void run(`/api/c/${id}/resume`, {}, "Retrying your answer.")
        }
      : undefined

  if (!composer) {
    return (
      <div className="mx-auto w-full max-w-4xl space-y-4 pb-18">
        <JourneyBar d={d} />
        <WorkControls d={d} id={id} interrupted={interrupted} pending={pending} run={run} />
        <FailedBanner
          failed={d.failed}
          phase={d.confirmed ? "confirm" : d.plain ? "confirm" : "ask"}
          details={d.activity?.lines}
          onRetry={onRetryFailed}
          retryLabel={retryLabel}
          retryDisabled={blocked}
        />
        <FailedBanner
          failed={d.buildFailed ?? ""}
          lead="The build stopped with an error"
          phase="build"
          details={d.activity?.lines}
          onRetry={d.access.run && d.bound && !anyWorking ? () => void run(`/api/c/${id}/build`, {}, "The build has started.") : undefined}
          retryLabel="Retry build"
          retryDisabled={pending}
        />
        <LiveActivityCard d={d} />
        <NeedsYou id={id} lanes={d.lanes} access={d.access} working={anyWorking} pending={pending} run={run} />
        <DeliveryWorkspace d={d} id={id} detailed={detailed} pending={pending} working={anyWorking} run={run} onRefetch={onRefetch} />
        {(Boolean(d.confirmed) || Boolean(d.githubProject)) && (
          <GitHubProjectCard
            id={id}
            project={d.githubProject}
            canManage={d.access.acceptor || d.access.editor}
            disabled={blocked}
            run={run}
          />
        )}
        <ConfirmedPlanCard d={d} />
        {!d.confirmed && !d.busy && d.plain && d.mockUI && (
          <MockUIStudio
            id={id}
            mockUI={d.mockUI}
            repoSlug={productName || d.suggestedRepoName || "preview"}
            canApprove={d.access.acceptor}
            disabled={blocked}
            run={run}
            onSendFeedback={(txt) => sendQuick({ text: txt }, "Sent UI feedback.")}
            onSkipToPlan={() => setSkipMockUI(true)}
          />
        )}
        {!d.confirmed && !d.busy && (showPlanCard ? (
          <Plan d={d} id={id} pending={pending} run={run} name={productName} onNameChange={setProductName} />
        ) : (
          !d.plain && !working && !interrupted && d.gate.reason && <NotReady reason={d.gate.reason} />
        ))}
        {d.messages.length > 0 && (
          <Card className="gap-4 p-4 sm:p-5">
            <h2 className="text-muted-foreground text-xs font-medium uppercase tracking-wider">Conversation transcript</h2>
            <div className="space-y-4">
              {d.messages.map((m, i) => (
                <Turn key={`${m.turn}-${i}`} m={m} hasInlinePlan={hasInlinePlan} onPreview={setPreview} />
              ))}
            </div>
          </Card>
        )}
        {detailed && d.draft && (
          <p className="text-muted-foreground text-sm">
            The draft's files (srs.md, the change folder): <code className="bg-muted rounded px-1.5 py-0.5 font-mono text-xs">{d.draft}</code>
          </p>
        )}
        <ImagePreviewDialog image={preview} onClose={() => setPreview(null)} />
      </div>
    )
  }

  return (
    <div className="@container flex min-h-0 w-full flex-1 flex-col">
      <div className="mx-auto w-full max-w-3xl shrink-0">
        <JourneyBar d={d} />
      </div>
      <Chat className="mx-auto max-w-3xl flex-1">
        <div className="relative flex min-h-0 flex-1 flex-col">
          <MessageNav messages={d.messages} />
          <ChatViewport aria-label="Conversation">
            <ChatContent className={cn("py-4 pr-1 pl-0", navShown && "pl-7")}>
              {d.messages.map((m, i) => (
                <ChatTurn key={`${m.turn}-${i}`} messageId={`${turnPrefix}${i}`} scrollAnchor={m.from === "person"}>
                  <Turn
                    m={m}
                    hasInlinePlan={hasInlinePlan}
                    stripQuestions={stripActiveQuestionWall && i === lastFactoryIdx}
                    onPreview={setPreview}
                  />
                </ChatTurn>
              ))}
              {working && d.activity?.action !== "confirm" && (
                <ChatTurn messageId="working">
                  <Working d={d} />
                </ChatTurn>
              )}
              <ChatTurn messageId="last" className="space-y-4 empty:hidden">
                {showDraftRepoCard && (
                  <RepoNameCard
                    id={id}
                    suggestedName={d.suggestedRepoName || "new-project"}
                    confirmed={Boolean(d.repoConfirmed)}
                    githubOwner={d.githubOwner}
                    value={productName}
                    onValueChange={setProductName}
                    disabled={blocked}
                    run={run}
                  />
                )}
                <LiveActivityCard d={d} />
                <FailedBanner
                  failed={d.failed}
                  phase={d.plain ? "confirm" : "ask"}
                  details={d.activity?.lines}
                  onRetry={onRetryFailed}
                  retryLabel={retryLabel}
                  retryDisabled={blocked}
                />
                {!d.busy && d.plain && d.mockUI && (
                  <MockUIStudio
                    id={id}
                    mockUI={d.mockUI}
                    repoSlug={productName || d.suggestedRepoName || "preview"}
                    canApprove={d.access.acceptor}
                    disabled={blocked}
                    run={run}
                    onSendFeedback={(txt) => sendQuick({ text: txt }, "Sent UI feedback.")}
                    onSkipToPlan={() => setSkipMockUI(true)}
                  />
                )}
                {!d.busy && !d.plain && d.mockUI && d.mockUI.screens.length > 0 && (
                  <MockUIStudio
                    id={id}
                    mockUI={d.mockUI}
                    repoSlug={productName || d.suggestedRepoName || "preview"}
                    canApprove={false}
                    earlyPreview
                    disabled={blocked}
                    run={run}
                    onSendFeedback={(txt) => sendQuick({ text: txt }, "Sent UI feedback.")}
                    onSkipToPlan={() => setSkipMockUI(true)}
                  />
                )}
                {!d.busy &&
                  (showPlanCard ? (
                    <Plan d={d} id={id} pending={pending} run={run} name={productName} onNameChange={setProductName} />
                  ) : (
                    !d.plain && !working && !interrupted && d.gate.reason && <NotReady reason={d.gate.reason} />
                  ))}
                {!d.busy && !working && !d.plain && activeQuestions.length > 0 && (
                  <InteractiveQuestionCard
                    key={`${d.messages.length}-${activeQuestions[0]?.text ?? ""}`}
                    questions={activeQuestions}
                    mustHaves={d.mustHaves}
                    canDecide={d.canDecide}
                    hasSuggestions={d.hasSuggestions}
                    disabled={blocked}
                    onSubmitAnswer={(txt) => sendQuick({ text: txt }, "Answer sent.")}
                    onDecideForMe={() => sendQuick({ text: "", decide: "1" }, "The factory will decide.")}
                    onAcceptAll={() => sendQuick({ text: "yes" }, "Sent.")}
                  />
                )}
                <NeedsYou id={id} lanes={d.lanes} access={d.access} working={anyWorking} pending={pending} run={run} />
                <DeliveryWorkspace d={d} id={id} detailed={detailed} pending={pending} working={anyWorking} run={run} onRefetch={onRefetch} />
                {detailed && d.draft && (
                  <p className="text-muted-foreground text-sm">
                    The draft's files (srs.md, the change folder): <code className="bg-muted rounded px-1.5 py-0.5 font-mono text-xs">{d.draft}</code>
                  </p>
                )}
              </ChatTurn>
            </ChatContent>
          </ChatViewport>
        </div>
        <ChatScrollButton />
        <ChatFooter className="px-0 pb-18 @min-[53rem]:pb-3">
          <WorkControls d={d} id={id} interrupted={interrupted} pending={pending} run={run} />
          <>
            {editingIssues && (
              <IssueEditor
                key={attachedIssues.map((i) => i.ref).join(",")}
                d={d}
                id={id}
                pending={pending}
                run={run}
                cap={issueCap}
                onClose={() => setEditingIssues(false)}
              />
            )}
            <PromptBar
              mode="reply"
              operator={operator}
              agent={liveAgent}
              lockedProduct={d.product}
              disabled={blocked}
              onPreview={setPreview}
              note={action.kind === "human" ? action.hint : null}
              onEditIssues={() => setEditingIssues((o) => !o)}
              issueCount={attachedIssues.length}
              issueCap={issueCap}
              replyActions={
                <>
                  {action.kind === "decide" && (
                    <Button
                      type="button"
                      variant="secondary"
                      size="sm"
                      disabled={blocked}
                      onClick={() => sendQuick({ text: "", decide: "1" }, "The factory will decide.")}
                    >
                      <MagicWand aria-hidden /> Decide for me
                    </Button>
                  )}
                  {action.kind === "accept" && (
                    <Button
                      type="button"
                      variant="secondary"
                      size="sm"
                      disabled={blocked}
                      onClick={() => sendQuick({ text: "yes" }, "Sent.")}
                    >
                      <CheckCircle aria-hidden /> Accept suggestions
                    </Button>
                  )}
                </>
              }
              onSubmitReply={({ text, images }) => run(`/api/c/${id}/answer`, buildTurnFormData({ text }, images), "Sent.")}
            />
          </>
        </ChatFooter>
      </Chat>
      <ImagePreviewDialog image={preview} onClose={() => setPreview(null)} />
    </div>
  )
}

export function ConversationTab() {
  const { id, detailed, page } = useRequestPage<ConversationPage>("")
  const { pending, run } = useActions(page.refetch)
  const fill = Boolean(page.data && !page.data.confirmed && page.data.access.editor)

  return (
    <RequestFrame id={id} tab="" page={page} fill={fill}>
      <Loaded page={page} skeleton={<PageSkeleton rows={3} />}>
        {(d) => <Conversation d={d} id={id} detailed={detailed} pending={pending} run={run} onRefetch={page.refetch} />}
      </Loaded>
    </RequestFrame>
  )
}
