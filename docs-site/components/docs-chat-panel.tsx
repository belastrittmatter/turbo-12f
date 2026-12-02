"use client";

import {
  AlertCircleIcon,
  ArrowUpIcon,
  ArrowUpRightIcon,
  BookOpenIcon,
  BrainIcon,
  CheckIcon,
  FileTextIcon,
  Loader2Icon,
  Maximize2Icon,
  RefreshCwIcon,
  RotateCcwIcon,
  SquareIcon,
  Trash2Icon,
  XIcon,
} from "lucide-react";
import Link from "next/link";
import { useEffect, useId, useMemo, useRef, type ReactNode } from "react";
import { DocsChatMarkdown, formatQuotePreview, isSafeHref } from "@/components/docs-chat-markdown";
import {
  AIMessage,
  AIMessageActions,
  AIMessageContent,
  AIMessageCopyButton,
} from "@/components/optics/ai-elements/message";
import {
  Chat,
  ChatContent,
  ChatFooter,
  ChatScrollButton,
  ChatTurn,
  ChatViewport,
} from "@/components/optics/ai-elements/chat";
import {
  Sources,
  SourcesContent,
  SourcesTrigger,
} from "@/components/optics/ai-elements/sources";
import { Badge } from "@/components/optics/badge";
import { Button } from "@/components/optics/button";
import { TraceIcon, TraceLine, TraceTitle } from "@/components/optics/trace";
import {
  MAX_QUESTION_LENGTH,
  type BackendStatusState,
  type ConversationTurn,
  type RequestState,
  type SubmitQuestionOptions,
} from "@/hooks/use-docs-chat";
import type {
  DocsChatCitation,
  DocsChatReplyStatus,
  DocsChatStage,
} from "@/lib/docs-chat-client";
import {
  getPageContextLabel,
  getStarterPrompts,
  WORKSPACE_PROMPT_GROUPS,
} from "@/lib/docs-chat-prompts";
import { cn } from "@/lib/utils";

const CHAR_COUNTER_THRESHOLD = 1600;
const DEFAULT_MODEL_LABEL = "Gemini 4 Hydrogen";

const PIPELINE_STEPS: readonly { readonly id: DocsChatStage; readonly label: string }[] = [
  { id: "searching", label: "Search docs" },
  { id: "thinking", label: "Reason" },
  { id: "verifying", label: "Verify citations" },
];

const REPLY_STATUS_BADGE: Record<
  Exclude<DocsChatReplyStatus, "answered">,
  { label: string; variant: "outline" | "secondary" }
> = {
  out_of_scope: { label: "Outside docs scope", variant: "outline" },
  not_in_docs: { label: "Not in docs", variant: "secondary" },
};

export function formatModelLabel(rawModel?: string): string {
  const trimmed = rawModel?.trim() ?? "";
  if (trimmed.length === 0 || trimmed.toLowerCase() === "gemini-4-hydrogen") {
    return DEFAULT_MODEL_LABEL;
  }
  if (trimmed.toLowerCase().startsWith("gemini-")) {
    return trimmed
      .split("-")
      .map((part) => (part.length > 0 ? part[0].toUpperCase() + part.slice(1) : part))
      .join(" ");
  }
  return trimmed;
}

const STATUS_WORD: Record<BackendStatusState["kind"], string> = {
  idle: "Starting",
  checking: "Connecting",
  ready: "Online",
  unavailable: "Offline",
};

/** Backend status as a dot and a word; the word is what screen readers and forced colours get. */
export function BackendStatusMark({ status }: { status: BackendStatusState }) {
  return (
    <span className="inline-flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
      <span
        aria-hidden
        className={cn(
          "size-2 rounded-full",
          status.kind === "ready" && "bg-success",
          status.kind === "checking" && "bg-warning motion-safe:animate-pulse",
          status.kind === "unavailable" && "bg-danger",
          status.kind === "idle" && "bg-muted-foreground",
        )}
      />
      {STATUS_WORD[status.kind]}
    </span>
  );
}

function getStageIndex(stage: DocsChatStage): number {
  switch (stage) {
    case "searching":
      return 0;
    case "thinking":
      return 1;
    case "verifying":
      return 2;
    default: {
      const _exhaustive: never = stage;
      return _exhaustive;
    }
  }
}

function formatStageLabel(
  request: Extract<RequestState, { kind: "streaming" }>,
  backendStatus: BackendStatusState,
): string {
  switch (request.stage) {
    case "searching":
      return "Searching indexed docs...";
    case "thinking": {
      const fallbackModel = backendStatus.kind === "ready" ? backendStatus.status.model : undefined;
      const fallbackThinking =
        backendStatus.kind === "ready" ? backendStatus.status.thinking : undefined;
      const modelName = formatModelLabel(request.model ?? fallbackModel);
      const thinkingLevel = (request.thinking ?? fallbackThinking ?? "").trim();
      return thinkingLevel.length > 0
        ? `Reasoning with ${modelName} (${thinkingLevel})...`
        : `Reasoning with ${modelName}...`;
    }
    case "verifying":
      return "Verifying citations against pages...";
    default: {
      const _exhaustive: never = request.stage;
      return _exhaustive;
    }
  }
}

function deduplicateCitations(citations: readonly DocsChatCitation[]): DocsChatCitation[] {
  const seen = new Set<string>();
  const unique: DocsChatCitation[] = [];
  for (const citation of citations) {
    const key = citation.url.trim();
    if (key.length === 0 || seen.has(key)) {
      continue;
    }
    seen.add(key);
    unique.push(citation);
  }
  return unique;
}

function isInternalHref(href: string): boolean {
  return href.startsWith("/") && !href.startsWith("//") && !href.includes("\\");
}

function UserTurn({ question }: { question: string }) {
  return (
    <ChatTurn>
      <AIMessage from="user">
        <AIMessageContent bubbleVariant="tinted" className="text-sm leading-relaxed">
          {question}
        </AIMessageContent>
      </AIMessage>
    </ChatTurn>
  );
}

function SourcePill({
  citation,
  index,
  onNavigate,
}: {
  citation: DocsChatCitation;
  index: number;
  onNavigate: () => void;
}) {
  const label = citation.heading.trim() || citation.url;
  const pillClass =
    "group inline-flex max-w-full items-center gap-1.5 rounded-lg border border-border bg-card px-2.5 py-1 text-xs text-foreground transition-colors hover:border-primary/40 hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40";
  const inner = (
    <>
      <span className="inline-flex size-4 shrink-0 items-center justify-center rounded bg-muted font-mono text-[0.6875rem] font-medium text-muted-foreground tabular-nums">
        {index + 1}
      </span>
      <span className="truncate font-medium">{label}</span>
      <ArrowUpRightIcon
        className="size-3 shrink-0 text-muted-foreground transition-transform group-hover:translate-x-0.5 group-hover:-translate-y-0.5 group-hover:text-foreground"
        aria-hidden
      />
    </>
  );

  if (isInternalHref(citation.url)) {
    return (
      <Link href={citation.url} onClick={onNavigate} className={pillClass}>
        {inner}
      </Link>
    );
  }
  if (isSafeHref(citation.url)) {
    return (
      <a
        href={citation.url}
        target="_blank"
        rel="noreferrer noopener"
        className={pillClass}
      >
        {inner}
      </a>
    );
  }
  return <span className={pillClass}>{inner}</span>;
}

function CitationRow({
  citation,
  onNavigate,
}: {
  citation: DocsChatCitation;
  onNavigate: () => void;
}) {
  const title = citation.heading.trim() || citation.url;
  const quote = formatQuotePreview(citation.quote);
  const content = (
    <>
      <TraceLine>
        <TraceIcon>
          <FileTextIcon />
        </TraceIcon>
        <TraceTitle>{title}</TraceTitle>
      </TraceLine>
      {quote.length > 0 && (
        <span className="line-clamp-2 pl-6 text-xs text-muted-foreground/80 wrap-break-word">
          {quote}
        </span>
      )}
    </>
  );

  if (isInternalHref(citation.url)) {
    return (
      <Link
        href={citation.url}
        onClick={onNavigate}
        className="group/source flex min-w-0 flex-col gap-0.5 rounded-md outline-none focus-visible:ring-[2px] focus-visible:ring-ring/30"
      >
        {content}
      </Link>
    );
  }

  return <div className="flex min-w-0 flex-col gap-0.5">{content}</div>;
}

function OfflineNotice({
  message,
  compact = false,
  onRefreshStatus,
  onNavigate,
}: {
  message: string;
  compact?: boolean;
  onRefreshStatus?: () => void;
  onNavigate: () => void;
}) {
  return (
    <div
      className={cn(
        "rounded-xl border border-border bg-card text-left text-xs/relaxed text-muted-foreground",
        compact ? "mb-2 px-3 py-2.5" : "w-full max-w-md p-4",
      )}
    >
      <div className="flex items-start justify-between gap-2">
        <p className="font-medium text-foreground">Live docs backend offline</p>
        {onRefreshStatus && (
          <Button
            type="button"
            variant="ghost"
            size="xs"
            onClick={onRefreshStatus}
            className="h-6 shrink-0 px-2 text-xs"
          >
            <RefreshCwIcon className="size-3" />
            Retry
          </Button>
        )}
      </div>
      {message.trim().length > 0 && <p className="mt-1">{message}</p>}
      <p className="mt-1.5">
        If hosted on Vercel, check{" "}
        <code className="rounded border border-border bg-muted px-1 py-0.5 font-mono text-[0.85em] text-foreground">
          /api/docs-chat/status
        </code>
        . Locally, serve the built site with{" "}
        <code className="rounded border border-border bg-muted px-1 py-0.5 font-mono text-[0.85em] text-foreground">
          t12 ui --serve-dir
        </code>{" "}
        to enable streaming answers, or read{" "}
        <Link
          href="/docs/reference/llms-and-agents"
          onClick={onNavigate}
          className="font-medium text-primary underline underline-offset-4 hover:opacity-80"
        >
          llms.txt & AGENTS.md
        </Link>{" "}
        and{" "}
        <Link
          href="/docs/getting-started/hosting-ui"
          onClick={onNavigate}
          className="font-medium text-primary underline underline-offset-4 hover:opacity-80"
        >
          hosting guide
        </Link>
        .
      </p>
    </div>
  );
}

function StreamingProgress({
  request,
  backendStatus,
  onStop,
}: {
  request: Extract<RequestState, { kind: "streaming" }>;
  backendStatus: BackendStatusState;
  onStop: () => void;
}) {
  const activeStep = getStageIndex(request.stage);

  return (
    <div className="flex flex-col gap-2.5 rounded-xl border border-border bg-card px-3.5 py-3">
      <div className="flex min-w-0 items-center justify-between gap-2">
        <TraceLine status="running" className="min-w-0 flex-1">
          <TraceIcon>
            <BrainIcon />
          </TraceIcon>
          <TraceTitle>{formatStageLabel(request, backendStatus)}</TraceTitle>
        </TraceLine>
        <Button type="button" variant="outline" size="xs" onClick={onStop} className="shrink-0">
          <SquareIcon className="size-2.5 fill-current" />
          Stop
        </Button>
      </div>
      <div className="flex flex-wrap items-center gap-1.5" aria-label="Answer progress steps">
        {PIPELINE_STEPS.map((step, index) => {
          const isDone = index < activeStep;
          const isActive = index === activeStep;
          return (
            <span
              key={step.id}
              className={cn(
                "inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-[0.6875rem] font-medium",
                isDone &&
                  "border-emerald-500/30 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300",
                isActive && "border-primary/40 bg-accent text-foreground",
                !isDone && !isActive && "border-border/70 bg-background text-muted-foreground/70",
              )}
            >
              {isDone ? (
                <CheckIcon className="size-2.5" aria-hidden />
              ) : isActive ? (
                <Loader2Icon className="size-2.5 animate-spin" aria-hidden />
              ) : null}
              <span>{step.label}</span>
            </span>
          );
        })}
      </div>
    </div>
  );
}

function AssistantReplyTurn({
  turn,
  onNavigate,
  onAskAgain,
  canAskAgain,
}: {
  turn: ConversationTurn;
  onNavigate: () => void;
  onAskAgain: (question: string) => void;
  canAskAgain: boolean;
}) {
  const statusBadge =
    turn.reply.status === "answered" ? null : REPLY_STATUS_BADGE[turn.reply.status];
  const uniqueSources = useMemo(
    () => deduplicateCitations(turn.reply.citations),
    [turn.reply.citations],
  );
  const durationLabel =
    turn.reply.durationMs > 0 ? `${(turn.reply.durationMs / 1000).toFixed(1)}s` : null;

  return (
    <>
      <UserTurn question={turn.question} />
      <ChatTurn>
        <AIMessage from="assistant" className="w-full max-w-full flex-col gap-1.5">
          <AIMessageContent className="w-full max-w-full">
            {statusBadge && (
              <Badge variant={statusBadge.variant} className="w-fit">
                {statusBadge.label}
              </Badge>
            )}
            <DocsChatMarkdown content={turn.reply.answer} onNavigate={onNavigate} />
            {uniqueSources.length > 0 && (
              <div className="flex flex-wrap gap-1.5 pt-1" aria-label="Cited pages">
                {uniqueSources.map((citation, index) => (
                  <SourcePill
                    key={`${citation.url}-${index}`}
                    citation={citation}
                    index={index}
                    onNavigate={onNavigate}
                  />
                ))}
              </div>
            )}
            {turn.reply.citations.length > 0 && (
              <Sources>
                <SourcesTrigger count={turn.reply.citations.length}>
                  <TraceLine>
                    <TraceIcon>
                      <FileTextIcon />
                    </TraceIcon>
                    <TraceTitle>
                      Inspect {turn.reply.citations.length}{" "}
                      {turn.reply.citations.length === 1 ? "quoted passage" : "quoted passages"}
                    </TraceTitle>
                  </TraceLine>
                </SourcesTrigger>
                <SourcesContent>
                  {turn.reply.citations.map((citation, index) => (
                    <CitationRow
                      key={`${citation.url}-${index}`}
                      citation={citation}
                      onNavigate={onNavigate}
                    />
                  ))}
                </SourcesContent>
              </Sources>
            )}
          </AIMessageContent>
          <AIMessageActions className="flex w-full items-center gap-1 pt-0.5 text-xs text-muted-foreground">
            <AIMessageCopyButton value={turn.reply.answer} />
            <Button
              type="button"
              variant="ghost"
              size="xs"
              disabled={!canAskAgain}
              onClick={() => onAskAgain(turn.question)}
              aria-label="Ask question again"
              className="h-7 gap-1 px-2 text-xs text-muted-foreground hover:text-foreground"
            >
              <RotateCcwIcon className="size-3" />
              <span>Retry</span>
            </Button>
            {durationLabel && (
              <span className="ml-auto font-mono text-[0.6875rem] text-muted-foreground/75 tabular-nums">
                {durationLabel}
              </span>
            )}
          </AIMessageActions>
        </AIMessage>
      </ChatTurn>
    </>
  );
}

export interface DocsChatPanelProps {
  title: ReactNode;
  subtitle: ReactNode;
  variant?: "compact" | "page";
  pathname?: string | null;
  expandHref?: string;
  turns: ConversationTurn[];
  requestState: RequestState;
  backendStatus: BackendStatusState;
  input: string;
  onInputChange: (value: string) => void;
  onSubmitQuestion: (question: string, options?: SubmitQuestionOptions) => void;
  onStop: () => void;
  onRetry: () => void;
  onClear: () => void;
  onClose?: () => void;
  onRefreshStatus?: () => void;
  onNavigate: () => void;
}

export function DocsChatPanel({
  title,
  subtitle,
  variant = "compact",
  pathname = null,
  expandHref,
  turns,
  requestState,
  backendStatus,
  input,
  onInputChange,
  onSubmitQuestion,
  onStop,
  onRetry,
  onClear,
  onClose,
  onRefreshStatus,
  onNavigate,
}: DocsChatPanelProps) {
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const composerId = useId();
  const isPage = variant === "page";
  const isStreaming = requestState.kind === "streaming";
  const isUnavailable = backendStatus.kind === "unavailable";
  const isReady = backendStatus.kind === "ready";
  const isChecking = backendStatus.kind === "checking";
  const composerDisabled = isStreaming || isUnavailable;
  const trimmedInput = input.trim();
  const canSubmit =
    isReady && !isStreaming && trimmedInput.length > 0 && input.length <= MAX_QUESTION_LENGTH;
  const showClear = turns.length > 0 || requestState.kind !== "idle";
  const unavailableMessage = backendStatus.kind === "unavailable" ? backendStatus.message : "";
  const pageLabel = useMemo(() => getPageContextLabel(pathname), [pathname]);
  const contextualPrompts = useMemo(() => getStarterPrompts(pathname), [pathname]);

  useEffect(() => {
    // field-sizing: content grows the composer natively; this measures it where that is unsupported.
    const element = textareaRef.current;
    if (!element || CSS.supports("field-sizing", "content")) {
      return;
    }
    element.style.height = "auto";
    element.style.height = `${element.scrollHeight}px`;
  }, [input]);

  const handlePromptPick = (prompt: string) => {
    if (isReady && !isStreaming) {
      onSubmitQuestion(prompt);
      return;
    }
    onInputChange(prompt);
    textareaRef.current?.focus();
  };

  return (
    <div
      className={cn(
        "flex h-full min-h-0 min-w-0 flex-1 flex-col",
        isPage ? "bg-background text-foreground" : "bg-popover text-popover-foreground",
      )}
    >
      {!isPage && (
        <>
          <header className="flex shrink-0 items-center justify-between gap-3 border-b border-border px-4 py-3">
            <div className="flex min-w-0 flex-1 items-center gap-2.5">
              <BackendStatusMark status={backendStatus} />
              <div className="min-w-0 flex-1">
                {title}
                {subtitle}
              </div>
            </div>
            <div className="flex shrink-0 items-center gap-1">
              {expandHref && (
                <Link
                  href={expandHref}
                  onClick={() => onClose?.()}
                  aria-label="Open full-page assistant"
                  className="inline-flex size-7 items-center justify-center rounded-md text-muted-foreground transition-colors hover:bg-accent hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                >
                  <Maximize2Icon className="size-3.5" aria-hidden />
                </Link>
              )}
              {showClear && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  onClick={onClear}
                  aria-label="Clear conversation"
                >
                  <Trash2Icon />
                </Button>
              )}
              {onClose && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  onClick={onClose}
                  aria-label="Close docs assistant"
                >
                  <XIcon />
                </Button>
              )}
            </div>
          </header>
          {pageLabel && (
            <div className="flex shrink-0 items-center gap-1.5 border-b border-border/70 bg-muted/40 px-4 py-1.5 text-xs text-muted-foreground">
              <FileTextIcon className="size-3 shrink-0" aria-hidden />
              <span className="truncate">
                Reading <span className="font-medium text-foreground">{pageLabel}</span>
              </span>
            </div>
          )}
        </>
      )}

      <Chat className="min-h-0 flex-1">
        <ChatViewport>
          {turns.length === 0 && requestState.kind === "idle" ? (
            isPage ? (
              <div className="mx-auto flex min-h-full w-full max-w-2xl flex-col justify-center px-6 py-10">
                <h2 className="text-2xl font-semibold tracking-[-0.03em] text-balance text-foreground">
                  Ask the turbo-12f docs
                </h2>
                <p className="mt-1.5 text-sm text-pretty text-muted-foreground">
                  Every answer links the pages it comes from.
                </p>
                <hr className="docs-plum-divider my-6" />

                {isUnavailable && (
                  <div className="mb-6">
                    <OfflineNotice
                      message={unavailableMessage}
                      onRefreshStatus={onRefreshStatus}
                      onNavigate={onNavigate}
                    />
                  </div>
                )}

                <ul className="grid gap-px overflow-hidden rounded-xl border border-border bg-border sm:grid-cols-2">
                  {WORKSPACE_PROMPT_GROUPS.map((group) => (
                    <li key={group.id} className="grid">
                      <button
                        type="button"
                        onClick={() => handlePromptPick(group.prompt)}
                        className="group flex cursor-pointer flex-col gap-1 bg-card p-4 text-left transition-colors hover:bg-accent focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
                      >
                        <span className="flex items-center justify-between gap-2 text-sm font-medium text-foreground">
                          {group.topic}
                          <ArrowUpRightIcon
                            className="size-3.5 shrink-0 text-muted-foreground group-hover:text-primary"
                            aria-hidden
                          />
                        </span>
                        <span className="text-xs text-pretty text-muted-foreground">
                          {group.prompt}
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
              </div>
            ) : isUnavailable ? (
              <div className="flex h-full min-h-full flex-col items-center justify-center p-4">
                <OfflineNotice
                  message={unavailableMessage}
                  onRefreshStatus={onRefreshStatus}
                  onNavigate={onNavigate}
                />
              </div>
            ) : (
              <div className="flex h-full min-h-full flex-col items-center justify-center p-5 text-center">
                <div className="mb-3 flex size-10 items-center justify-center rounded-xl border border-border bg-card text-primary">
                  {isChecking ? (
                    <Loader2Icon className="size-4 animate-spin" aria-hidden />
                  ) : (
                    <BookOpenIcon className="size-4" aria-hidden />
                  )}
                </div>
                <p className="text-base font-semibold tracking-tight text-foreground">
                  Ask turbo-12f docs
                </p>
                <p className="mt-1 max-w-xs text-xs leading-relaxed text-muted-foreground">
                  Grounded answers from the indexed documentation with verifiable page citations.
                </p>
                <div className="mt-5 flex w-full max-w-sm flex-col gap-1.5">
                  {contextualPrompts.map((prompt) => (
                    <button
                      key={prompt}
                      type="button"
                      disabled={!isReady}
                      onClick={() => handlePromptPick(prompt)}
                      className="group flex cursor-pointer items-center justify-between gap-2 rounded-xl border border-border bg-card px-3 py-2 text-left text-xs text-foreground transition-colors hover:border-primary/40 hover:bg-accent/50 disabled:cursor-not-allowed disabled:opacity-60"
                    >
                      <span className="min-w-0 flex-1 wrap-break-word">{prompt}</span>
                      <ArrowUpRightIcon
                        className="size-3.5 shrink-0 text-muted-foreground group-hover:text-foreground"
                        aria-hidden
                      />
                    </button>
                  ))}
                </div>
              </div>
            )
          ) : (
            <ChatContent
              className={cn("gap-5", isPage ? "mx-auto w-full max-w-3xl px-4 py-6 sm:px-6" : "p-4")}
            >
              {turns.map((turn) => (
                <AssistantReplyTurn
                  key={turn.id}
                  turn={turn}
                  onNavigate={onNavigate}
                  onAskAgain={(question) => onSubmitQuestion(question)}
                  canAskAgain={isReady && !isStreaming}
                />
              ))}

              {requestState.kind === "streaming" && (
                <>
                  <UserTurn question={requestState.question} />
                  <ChatTurn>
                    <AIMessage from="assistant" className="w-full max-w-full">
                      <AIMessageContent className="w-full max-w-full">
                        <StreamingProgress
                          request={requestState}
                          backendStatus={backendStatus}
                          onStop={onStop}
                        />
                      </AIMessageContent>
                    </AIMessage>
                  </ChatTurn>
                </>
              )}

              {requestState.kind === "error" && (
                <>
                  <UserTurn question={requestState.question} />
                  <ChatTurn>
                    <div
                      role="alert"
                      className="flex min-w-0 flex-col gap-2 rounded-xl border border-destructive/30 bg-destructive/10 p-3 text-xs text-destructive"
                    >
                      <div className="flex items-start gap-2">
                        <AlertCircleIcon className="mt-0.5 size-3.5 shrink-0" />
                        <span className="min-w-0 flex-1 wrap-break-word">
                          {requestState.message}
                        </span>
                      </div>
                      <div className="flex justify-end">
                        <Button type="button" variant="outline" size="xs" onClick={onRetry}>
                          <RotateCcwIcon className="size-3" />
                          Retry
                        </Button>
                      </div>
                    </div>
                  </ChatTurn>
                </>
              )}
            </ChatContent>
          )}
        </ChatViewport>
        <ChatScrollButton />
      </Chat>

      <ChatFooter
        className={cn(
          "border-t border-border",
          isPage ? "bg-background px-4 py-3 sm:px-6" : "bg-popover px-3 pt-2.5 pb-3",
        )}
      >
        <div className={cn("min-w-0", isPage && "mx-auto w-full max-w-3xl")}>
          {isUnavailable && turns.length > 0 && (
            <OfflineNotice
              message={unavailableMessage}
              compact
              onRefreshStatus={onRefreshStatus}
              onNavigate={onNavigate}
            />
          )}
          <form
            onSubmit={(event) => {
              event.preventDefault();
              if (canSubmit) {
                onSubmitQuestion(trimmedInput, { clearInput: true });
              }
            }}
            className="flex min-w-0 flex-col rounded-2xl border border-input bg-card px-3.5 pt-2.5 pb-2 transition-colors focus-within:border-ring has-[textarea:focus-visible]:outline-2 has-[textarea:focus-visible]:outline-offset-2 has-[textarea:focus-visible]:outline-ring"
          >
            <label htmlFor={composerId} className="sr-only">
              Ask a question about the turbo-12f docs
            </label>
            <textarea
              id={composerId}
              ref={textareaRef}
              value={input}
              onChange={(event) => onInputChange(event.target.value)}
              onKeyDown={(event) => {
                if (event.key !== "Enter" || event.shiftKey) {
                  return;
                }
                event.preventDefault();
                // An IME uses Enter to confirm a character; Safari reports that keystroke as keyCode 229.
                if (event.nativeEvent.isComposing || event.keyCode === 229) {
                  return;
                }
                event.currentTarget.form?.requestSubmit();
              }}
              maxLength={MAX_QUESTION_LENGTH}
              disabled={composerDisabled}
              rows={isPage ? 2 : 1}
              placeholder={
                isUnavailable
                  ? "The assistant is offline"
                  : "Ask about commands, architecture or config"
              }
              className="max-h-[10lh] min-h-[2lh] w-full resize-none bg-transparent text-sm leading-relaxed text-foreground outline-none [field-sizing:content] placeholder:text-muted-foreground disabled:cursor-not-allowed"
            />
            <div className="mt-1.5 flex min-w-0 items-center justify-between gap-2 pt-1">
              <span className="truncate text-xs text-muted-foreground" aria-live="polite">
                {isChecking
                  ? "Connecting…"
                  : isStreaming
                    ? "Writing a cited answer…"
                    : "Enter to send, Shift+Enter for a new line"}
              </span>
              <div className="flex shrink-0 items-center gap-2">
                {input.length >= CHAR_COUNTER_THRESHOLD && (
                  <span
                    className={cn(
                      "font-mono text-xs tabular-nums",
                      input.length >= MAX_QUESTION_LENGTH
                        ? "font-medium text-danger"
                        : "text-muted-foreground",
                    )}
                  >
                    {input.length}/{MAX_QUESTION_LENGTH}
                  </span>
                )}
                {isStreaming ? (
                  <Button
                    type="button"
                    size="icon-sm"
                    variant="outline"
                    onClick={onStop}
                    aria-label="Stop generation"
                    className="rounded-full"
                  >
                    <SquareIcon className="size-3 fill-current" />
                  </Button>
                ) : (
                  <Button
                    type="submit"
                    size="icon-sm"
                    disabled={!canSubmit}
                    aria-label="Send question"
                    className="rounded-full"
                  >
                    <ArrowUpIcon className="size-4" />
                  </Button>
                )}
              </div>
            </div>
          </form>
        </div>
      </ChatFooter>
    </div>
  );
}
