"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { z } from "zod";
import {
  askDocsChat,
  boundHistory,
  DocsChatReplySchema,
  fetchDocsChatStatus,
  isAbortError,
  type DocsChatHistoryTurn,
  type DocsChatReply,
  type DocsChatStage,
  type DocsChatStatus,
} from "@/lib/docs-chat-client";

export const MAX_QUESTION_LENGTH = 2000;
const STORAGE_KEY = "t12-docs-chat-threads-v1";
const MAX_STORED_THREADS = 20;
const DEFAULT_THREAD_TITLE = "New conversation";

export interface ConversationTurn {
  id: string;
  question: string;
  reply: DocsChatReply;
}

export interface ChatThread {
  id: string;
  title: string;
  updatedAt: number;
  turns: ConversationTurn[];
}

export interface UseDocsChatOptions {
  autoCheckStatus?: boolean;
}

export type BackendStatusState =
  | { kind: "idle" }
  | { kind: "checking" }
  | { kind: "ready"; status: DocsChatStatus }
  | { kind: "unavailable"; message: string };

export type RequestState =
  | { kind: "idle" }
  | {
      kind: "streaming";
      question: string;
      stage: DocsChatStage;
      model?: string;
      thinking?: string;
    }
  | { kind: "error"; question: string; message: string };

export interface SubmitQuestionOptions {
  clearInput?: boolean;
  restoreInputOnStop?: boolean;
}

const ConversationTurnSchema = z.object({
  id: z.string(),
  question: z.string(),
  reply: DocsChatReplySchema,
});

const ChatThreadSchema = z.object({
  id: z.string(),
  title: z.string(),
  updatedAt: z.number(),
  turns: z.array(ConversationTurnSchema),
});

const StoredThreadsSchema = z.object({
  activeThreadId: z.string(),
  threads: z.array(ChatThreadSchema).min(1),
});

function createThreadId(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return `thread-${crypto.randomUUID()}`;
  }
  return `thread-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

function makeEmptyThread(now: number = Date.now()): ChatThread {
  return {
    id: createThreadId(),
    title: DEFAULT_THREAD_TITLE,
    updatedAt: now,
    turns: [],
  };
}

function formatThreadTitle(question: string): string {
  const singleLine = question.replace(/\s+/g, " ").trim();
  if (singleLine.length <= 52) {
    return singleLine;
  }
  return `${singleLine.slice(0, 49).trimEnd()}...`;
}

function buildHistory(turns: ConversationTurn[]): DocsChatHistoryTurn[] {
  const history: DocsChatHistoryTurn[] = [];
  for (const turn of turns) {
    history.push({ role: "user", content: turn.question });
    history.push({ role: "assistant", content: turn.reply.answer });
  }
  return boundHistory(history);
}

export function useDocsChat(pathname: string | null, options: UseDocsChatOptions = {}) {
  const { autoCheckStatus = false } = options;
  const initialThreadRef = useRef<ChatThread | null>(null);
  if (initialThreadRef.current === null) {
    initialThreadRef.current = makeEmptyThread(0);
  }

  const [open, setOpen] = useState(false);
  const [threads, setThreads] = useState<ChatThread[]>(() => [initialThreadRef.current!]);
  const [activeThreadId, setActiveThreadId] = useState<string>(() => initialThreadRef.current!.id);
  const [input, setInput] = useState("");
  const [backendStatus, setBackendStatus] = useState<BackendStatusState>({ kind: "idle" });
  const [requestState, setRequestState] = useState<RequestState>({ kind: "idle" });
  const [statusEpoch, setStatusEpoch] = useState(0);

  const hydratedRef = useRef(false);
  const statusReadyRef = useRef(false);
  const chatAbortRef = useRef<AbortController | null>(null);
  const turnCounterRef = useRef(0);

  const activeThread = useMemo(
    () => threads.find((thread) => thread.id === activeThreadId) ?? threads[0],
    [threads, activeThreadId],
  );
  const resolvedActiveThreadId = activeThread?.id ?? activeThreadId;
  const turns = useMemo(() => activeThread?.turns ?? [], [activeThread]);

  useEffect(() => {
    try {
      const raw = window.sessionStorage.getItem(STORAGE_KEY);
      if (raw) {
        const parsed = StoredThreadsSchema.safeParse(JSON.parse(raw));
        if (parsed.success) {
          const loadedThreads = parsed.data.threads.slice(0, MAX_STORED_THREADS);
          const hasActive = loadedThreads.some((t) => t.id === parsed.data.activeThreadId);
          setThreads(loadedThreads);
          setActiveThreadId(hasActive ? parsed.data.activeThreadId : loadedThreads[0].id);
        }
      }
    } catch {
      hydratedRef.current = true;
    } finally {
      hydratedRef.current = true;
    }
  }, []);

  useEffect(() => {
    if (!hydratedRef.current) {
      return;
    }
    try {
      window.sessionStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({
          activeThreadId: resolvedActiveThreadId,
          threads: threads.slice(0, MAX_STORED_THREADS),
        }),
      );
    } catch {
      return;
    }
  }, [threads, resolvedActiveThreadId]);

  useEffect(() => {
    return () => {
      chatAbortRef.current?.abort();
    };
  }, []);

  const shouldCheckStatus = open || autoCheckStatus;

  useEffect(() => {
    if (!shouldCheckStatus) {
      setBackendStatus((current) => (current.kind === "checking" ? { kind: "idle" } : current));
      return;
    }
    if (statusReadyRef.current) {
      return;
    }

    const controller = new AbortController();
    setBackendStatus({ kind: "checking" });

    void fetchDocsChatStatus({ signal: controller.signal })
      .then((status) => {
        if (controller.signal.aborted) {
          return;
        }
        if (!status.enabled) {
          statusReadyRef.current = false;
          setBackendStatus({ kind: "unavailable", message: "Docs assistant is disabled." });
          return;
        }
        statusReadyRef.current = true;
        setBackendStatus({ kind: "ready", status });
      })
      .catch((error: unknown) => {
        if (controller.signal.aborted || isAbortError(error)) {
          return;
        }
        statusReadyRef.current = false;
        setBackendStatus({
          kind: "unavailable",
          message: error instanceof Error ? error.message : "Docs assistant is unavailable.",
        });
      });

    return () => {
      controller.abort();
    };
  }, [shouldCheckStatus, statusEpoch]);

  const refreshStatus = useCallback(() => {
    statusReadyRef.current = false;
    setStatusEpoch((previous) => previous + 1);
  }, []);

  const submitQuestion = useCallback(
    async (rawQuestion: string, submitOptions: SubmitQuestionOptions = {}) => {
      const { clearInput = false, restoreInputOnStop = true } = submitOptions;
      const question = rawQuestion.trim();
      if (
        question.length === 0 ||
        question.length > MAX_QUESTION_LENGTH ||
        chatAbortRef.current !== null ||
        backendStatus.kind !== "ready"
      ) {
        return;
      }

      if (clearInput) {
        setInput("");
      }

      const targetThreadId = resolvedActiveThreadId;
      const controller = new AbortController();
      chatAbortRef.current = controller;

      setRequestState({ kind: "streaming", question, stage: "searching" });
      const history = buildHistory(turns);

      try {
        const reply = await askDocsChat(
          {
            question,
            currentPage: pathname || undefined,
            history,
          },
          {
            signal: controller.signal,
            onStatus: (statusEvent) => {
              if (chatAbortRef.current !== controller) {
                return;
              }
              setRequestState((current) => {
                if (current.kind !== "streaming") {
                  return current;
                }
                return {
                  kind: "streaming",
                  question: current.question,
                  stage: statusEvent.stage,
                  model: statusEvent.model ?? current.model,
                  thinking: statusEvent.thinking ?? current.thinking,
                };
              });
            },
          },
        );

        if (chatAbortRef.current !== controller) {
          return;
        }
        turnCounterRef.current += 1;
        const nextTurn: ConversationTurn = {
          id: `turn-${Date.now()}-${turnCounterRef.current}`,
          question,
          reply,
        };
        const now = Date.now();
        setThreads((previous) =>
          previous.map((thread) => {
            if (thread.id !== targetThreadId) {
              return thread;
            }
            return {
              ...thread,
              title: thread.turns.length === 0 ? formatThreadTitle(question) : thread.title,
              updatedAt: now,
              turns: [...thread.turns, nextTurn],
            };
          }),
        );
        setRequestState({ kind: "idle" });
      } catch (error: unknown) {
        if (chatAbortRef.current !== controller) {
          return;
        }
        if (controller.signal.aborted || isAbortError(error)) {
          setRequestState({ kind: "idle" });
          if (restoreInputOnStop) {
            setInput((current) => (current.trim().length === 0 ? question : current));
          }
          return;
        }
        setRequestState({
          kind: "error",
          question,
          message: error instanceof Error ? error.message : "Unable to reach the docs assistant.",
        });
      } finally {
        if (chatAbortRef.current === controller) {
          chatAbortRef.current = null;
        }
      }
    },
    [backendStatus.kind, pathname, resolvedActiveThreadId, turns],
  );

  const abortActiveStream = useCallback(() => {
    const active = chatAbortRef.current;
    chatAbortRef.current = null;
    active?.abort();
    setRequestState({ kind: "idle" });
  }, []);

  const handleStop = useCallback(() => {
    chatAbortRef.current?.abort();
  }, []);

  const handleRetry = useCallback(() => {
    if (requestState.kind === "error") {
      void submitQuestion(requestState.question, { restoreInputOnStop: false });
    }
  }, [requestState, submitQuestion]);

  const handleClear = useCallback(() => {
    abortActiveStream();
    const now = Date.now();
    setThreads((previous) =>
      previous.map((thread) =>
        thread.id === resolvedActiveThreadId
          ? { ...thread, title: DEFAULT_THREAD_TITLE, updatedAt: now, turns: [] }
          : thread,
      ),
    );
  }, [abortActiveStream, resolvedActiveThreadId]);

  const createThread = useCallback(() => {
    if (turns.length === 0 && requestState.kind === "idle") {
      return;
    }
    abortActiveStream();
    const fresh = makeEmptyThread(Date.now());
    setThreads((previous) => [fresh, ...previous].slice(0, MAX_STORED_THREADS));
    setActiveThreadId(fresh.id);
    setInput("");
  }, [abortActiveStream, requestState.kind, turns.length]);

  const selectThread = useCallback(
    (threadId: string) => {
      if (threadId === resolvedActiveThreadId) {
        return;
      }
      abortActiveStream();
      setActiveThreadId(threadId);
    },
    [abortActiveStream, resolvedActiveThreadId],
  );

  const deleteThread = useCallback(
    (threadId: string) => {
      if (threadId === resolvedActiveThreadId) {
        abortActiveStream();
      }
      setThreads((previous) => {
        const remaining = previous.filter((thread) => thread.id !== threadId);
        if (remaining.length === 0) {
          const fresh = makeEmptyThread(Date.now());
          setActiveThreadId(fresh.id);
          return [fresh];
        }
        if (threadId === resolvedActiveThreadId) {
          setActiveThreadId(remaining[0].id);
        }
        return remaining;
      });
    },
    [abortActiveStream, resolvedActiveThreadId],
  );

  return {
    open,
    setOpen,
    turns,
    threads,
    activeThreadId: resolvedActiveThreadId,
    createThread,
    selectThread,
    deleteThread,
    refreshStatus,
    input,
    setInput,
    backendStatus,
    requestState,
    submitQuestion,
    handleStop,
    handleRetry,
    handleClear,
  };
}
