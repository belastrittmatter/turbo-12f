"use client";

import {
  ArrowLeftIcon,
  CheckIcon,
  CopyIcon,
  ExternalLinkIcon,
  MessageSquareIcon,
  PanelLeftIcon,
  PlusIcon,
  Trash2Icon,
} from "lucide-react";
import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import { DocsChatPanel, formatModelLabel } from "@/components/docs-chat-panel";
import { useDocsChatContext } from "@/components/docs-chat-provider";
import { Button } from "@/components/optics/button";
import {
  Sheet,
  SheetPopup,
  SheetTitle,
  SheetTrigger,
} from "@/components/optics/sheet";
import {
  buildTranscriptMarkdown,
  WORKSPACE_PROMPT_GROUPS,
} from "@/lib/docs-chat-prompts";
import { cn } from "@/lib/utils";

function WorkspaceSidebar({ onThreadAction }: { onThreadAction?: () => void }) {
  const {
    threads,
    activeThreadId,
    backendStatus,
    createThread,
    selectThread,
    deleteThread,
    submitQuestion,
    setInput,
  } = useDocsChatContext();

  const isReady = backendStatus.kind === "ready";

  return (
    <div className="flex h-full min-h-0 flex-col bg-card text-card-foreground">
      <div className="border-b border-border p-3">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            createThread();
            onThreadAction?.();
          }}
          className="w-full justify-start gap-2 bg-background font-medium"
        >
          <PlusIcon className="size-3.5" />
          <span>New conversation</span>
        </Button>
      </div>

      <div className="min-h-0 flex-1 space-y-5 overflow-y-auto p-3">
        <div>
          <p className="mb-2 px-2 font-mono text-[0.6875rem] uppercase tracking-[0.08em] text-muted-foreground">
            Session threads
          </p>
          <div className="space-y-1">
            {threads.map((thread) => {
              const isActive = thread.id === activeThreadId;
              const canDelete = threads.length > 1 || thread.turns.length > 0;
              return (
                <div
                  key={thread.id}
                  className={cn(
                    "group flex items-center gap-1 rounded-lg px-2 py-1.5 transition-colors",
                    isActive
                      ? "bg-accent text-foreground"
                      : "text-muted-foreground hover:bg-muted/60 hover:text-foreground",
                  )}
                >
                  <button
                    type="button"
                    onClick={() => {
                      selectThread(thread.id);
                      onThreadAction?.();
                    }}
                    className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 text-left text-xs"
                  >
                    <MessageSquareIcon className="size-3.5 shrink-0 opacity-70" aria-hidden />
                    <span className={cn("min-w-0 flex-1 truncate", isActive && "font-medium")}>
                      {thread.title}
                    </span>
                    {thread.turns.length > 0 && (
                      <span className="shrink-0 font-mono text-[0.6875rem] text-muted-foreground tabular-nums">
                        {thread.turns.length}
                      </span>
                    )}
                  </button>
                  {canDelete && (
                    <button
                      type="button"
                      onClick={() => deleteThread(thread.id)}
                      aria-label={`Delete thread ${thread.title}`}
                      className="inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100 hover:bg-background hover:text-foreground focus-visible:opacity-100"
                    >
                      <Trash2Icon className="size-3" aria-hidden />
                    </button>
                  )}
                </div>
              );
            })}
          </div>
        </div>

        <div>
          <p className="mb-2 px-2 font-mono text-[0.6875rem] uppercase tracking-[0.08em] text-muted-foreground">
            Starter topics
          </p>
          <div className="space-y-1">
            {WORKSPACE_PROMPT_GROUPS.map((group) => (
              <button
                key={group.id}
                type="button"
                onClick={() => {
                  if (isReady) {
                    submitQuestion(group.prompt);
                  } else {
                    setInput(group.prompt);
                  }
                  onThreadAction?.();
                }}
                className="flex w-full cursor-pointer flex-col gap-0.5 rounded-lg px-2 py-1.5 text-left transition-colors hover:bg-muted/60"
              >
                <span className="text-xs font-medium text-foreground">{group.topic}</span>
                <span className="line-clamp-1 text-[0.6875rem] text-muted-foreground">
                  {group.description}
                </span>
              </button>
            ))}
          </div>
        </div>
      </div>

      <div className="border-t border-border p-3">
        <p className="mb-2 px-2 font-mono text-[0.6875rem] uppercase tracking-[0.08em] text-muted-foreground">
          Agent resources
        </p>
        <div className="space-y-1 text-xs">
          <Link
            href="/docs/reference/llms-and-agents"
            className="flex items-center justify-between rounded-md px-2 py-1 text-muted-foreground transition-colors hover:bg-muted/60 hover:text-foreground"
          >
            <span>LLMs & AGENTS.md guide</span>
            <ExternalLinkIcon className="size-3 opacity-60" aria-hidden />
          </Link>
          <div className="flex flex-wrap gap-1.5 px-2 pt-1">
            <a
              href="/llms.txt"
              target="_blank"
              rel="noreferrer noopener"
              className="rounded border border-border bg-background px-1.5 py-0.5 font-mono text-[0.6875rem] text-muted-foreground hover:text-foreground"
            >
              /llms.txt
            </a>
            <a
              href="/llms-full.txt"
              target="_blank"
              rel="noreferrer noopener"
              className="rounded border border-border bg-background px-1.5 py-0.5 font-mono text-[0.6875rem] text-muted-foreground hover:text-foreground"
            >
              /llms-full.txt
            </a>
            <a
              href="/agents.md"
              target="_blank"
              rel="noreferrer noopener"
              className="rounded border border-border bg-background px-1.5 py-0.5 font-mono text-[0.6875rem] text-muted-foreground hover:text-foreground"
            >
              /agents.md
            </a>
          </div>
        </div>
      </div>
    </div>
  );
}

export function DocsChatWorkspace() {
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [copiedTranscript, setCopiedTranscript] = useState(false);
  const {
    threads,
    activeThreadId,
    turns,
    input,
    setInput,
    backendStatus,
    requestState,
    submitQuestion,
    handleStop,
    handleRetry,
    handleClear,
    createThread,
    refreshStatus,
  } = useDocsChatContext();

  const activeThread =
    threads.find((thread) => thread.id === activeThreadId) ?? threads[0];
  const isReady = backendStatus.kind === "ready";
  const isChecking = backendStatus.kind === "checking";

  useEffect(() => {
    if (!copiedTranscript) {
      return;
    }
    const timer = window.setTimeout(() => setCopiedTranscript(false), 2000);
    return () => window.clearTimeout(timer);
  }, [copiedTranscript]);

  const handleCopyTranscript = useCallback(async () => {
    const markdown = buildTranscriptMarkdown(turns);
    if (!markdown || typeof window === "undefined") {
      return;
    }
    try {
      await navigator.clipboard.writeText(markdown);
      setCopiedTranscript(true);
    } catch {
      return;
    }
  }, [turns]);

  const handleNavigate = useCallback(() => {
    setDrawerOpen(false);
  }, []);

  const activeModelName = formatModelLabel(
    requestState.kind === "streaming" && requestState.model
      ? requestState.model
      : isReady
        ? backendStatus.status.model
        : undefined,
  );

  return (
    <div className="flex h-[calc(100dvh-var(--fd-nav-height,3.5rem))] min-h-0 w-full overflow-hidden bg-background">
      <aside className="hidden w-[272px] shrink-0 border-r border-border lg:block">
        <WorkspaceSidebar />
      </aside>

      <section className="flex min-w-0 flex-1 flex-col bg-background">
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-border px-4 py-2.5 sm:px-6">
          <div className="flex min-w-0 items-center gap-2.5">
            <Sheet open={drawerOpen} onOpenChange={setDrawerOpen}>
              <SheetTrigger
                render={
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    aria-label="Open conversations drawer"
                    className="lg:hidden"
                  />
                }
              >
                <PanelLeftIcon className="size-4" />
              </SheetTrigger>
              <SheetPopup side="left" showCloseButton={false} className="w-72 gap-0 p-0">
                <SheetTitle className="sr-only">Conversations</SheetTitle>
                <WorkspaceSidebar onThreadAction={() => setDrawerOpen(false)} />
              </SheetPopup>
            </Sheet>

            <div className="flex min-w-0 items-center gap-2">
              <span
                aria-hidden
                className={cn(
                  "size-2 shrink-0 rounded-full",
                  isReady && "bg-emerald-500",
                  isChecking && "animate-pulse bg-amber-500",
                  !isReady && !isChecking && "bg-muted-foreground/50",
                )}
              />
              <span className="truncate text-sm font-semibold text-foreground">
                {activeThread?.title ?? "Docs assistant"}
              </span>
              <span className="hidden rounded-md border border-border bg-card px-2 py-0.5 font-mono text-[0.6875rem] text-muted-foreground tabular-nums sm:inline-flex">
                {isReady
                  ? `${activeModelName} · ${backendStatus.status.pages} pages`
                  : isChecking
                    ? "Connecting..."
                    : "Backend offline"}
              </span>
            </div>
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            {turns.length > 0 && (
              <Button
                type="button"
                variant="ghost"
                size="xs"
                onClick={handleClear}
                aria-label="Clear conversation"
                className="gap-1.5 text-xs text-muted-foreground hover:text-foreground"
              >
                <Trash2Icon className="size-3.5" />
                <span className="hidden sm:inline">Clear</span>
              </Button>
            )}
            <Button
              type="button"
              variant="ghost"
              size="xs"
              disabled={turns.length === 0}
              onClick={handleCopyTranscript}
              className="gap-1.5 text-xs"
            >
              {copiedTranscript ? (
                <>
                  <CheckIcon className="size-3.5 text-emerald-600 dark:text-emerald-400" />
                  <span>Copied</span>
                </>
              ) : (
                <>
                  <CopyIcon className="size-3.5" />
                  <span className="hidden sm:inline">Copy transcript</span>
                </>
              )}
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="xs"
              onClick={createThread}
              className="gap-1.5 text-xs lg:hidden"
            >
              <PlusIcon className="size-3.5" />
              <span>New</span>
            </Button>
            <Link
              href="/docs"
              className="inline-flex h-7 items-center gap-1.5 rounded-md border border-border bg-card px-2.5 text-xs font-medium text-foreground transition-colors hover:bg-accent"
            >
              <ArrowLeftIcon className="size-3" aria-hidden />
              <span>Docs</span>
            </Link>
          </div>
        </div>

        <DocsChatPanel
          variant="page"
          title="Docs assistant"
          subtitle="Docs only"
          turns={turns}
          requestState={requestState}
          backendStatus={backendStatus}
          input={input}
          onInputChange={setInput}
          onSubmitQuestion={submitQuestion}
          onStop={handleStop}
          onRetry={handleRetry}
          onClear={handleClear}
          onRefreshStatus={refreshStatus}
          onNavigate={handleNavigate}
        />
      </section>
    </div>
  );
}
