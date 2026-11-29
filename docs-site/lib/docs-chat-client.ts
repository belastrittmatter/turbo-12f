import { z } from "zod";

export const MAX_HISTORY_TURNS = 6;
export const MAX_TURN_CHARS = 1000;

export const DocsChatStatusSchema = z.object({
  enabled: z.boolean(),
  model: z.string(),
  thinking: z.string(),
  pages: z.number(),
  provider: z.string(),
});

export type DocsChatStatus = z.infer<typeof DocsChatStatusSchema>;

export const DocsChatStageSchema = z.enum(["searching", "thinking", "verifying"]);

export type DocsChatStage = z.infer<typeof DocsChatStageSchema>;

export const DocsChatStatusEventSchema = z.object({
  stage: DocsChatStageSchema,
  model: z.string().optional(),
  thinking: z.string().optional(),
});

export type DocsChatStatusEvent = z.infer<typeof DocsChatStatusEventSchema>;

export const DocsChatCitationSchema = z.object({
  url: z.string(),
  heading: z.string(),
  quote: z.string(),
});

export type DocsChatCitation = z.infer<typeof DocsChatCitationSchema>;

export const DocsChatReplyStatusSchema = z.enum(["answered", "out_of_scope", "not_in_docs"]);

export type DocsChatReplyStatus = z.infer<typeof DocsChatReplyStatusSchema>;

export const DocsChatReplySchema = z.object({
  status: DocsChatReplyStatusSchema,
  answer: z.string(),
  citations: z
    .array(DocsChatCitationSchema)
    .nullish()
    .transform((value) => value ?? []),
  model: z.string(),
  thinking: z.string(),
  durationMs: z.number(),
});

export type DocsChatReply = z.infer<typeof DocsChatReplySchema>;

export interface DocsChatHistoryTurn {
  role: "user" | "assistant";
  content: string;
}

export interface DocsChatRequest {
  question: string;
  currentPage?: string;
  history?: DocsChatHistoryTurn[];
}

export type DocsChatErrorKind = "http" | "server" | "parse" | "stream";

export class DocsChatClientError extends Error {
  readonly status?: number;
  readonly kind: DocsChatErrorKind;

  constructor(message: string, kind: DocsChatErrorKind, status?: number) {
    super(message);
    this.name = "DocsChatClientError";
    this.kind = kind;
    this.status = status;
  }
}

const DocsChatErrorPayloadSchema = z.object({
  error: z.string(),
});

export function isAbortError(error: unknown): boolean {
  if (error instanceof DOMException && error.name === "AbortError") {
    return true;
  }
  return error instanceof Error && error.name === "AbortError";
}

export function resolveDocsChatOrigin(
  rawOrigin: string = process.env.NEXT_PUBLIC_DOCS_CHAT_ORIGIN ?? "",
): string {
  return rawOrigin.trim().replace(/\/+$/, "");
}

export function boundHistory(history: DocsChatHistoryTurn[]): DocsChatHistoryTurn[] {
  const nonEmpty: DocsChatHistoryTurn[] = [];
  for (const turn of history) {
    const trimmed = turn.content.trim();
    if (trimmed.length === 0) {
      continue;
    }
    nonEmpty.push({
      role: turn.role,
      content: trimmed.slice(0, MAX_TURN_CHARS),
    });
  }
  if (nonEmpty.length > MAX_HISTORY_TURNS) {
    return nonEmpty.slice(nonEmpty.length - MAX_HISTORY_TURNS);
  }
  return nonEmpty;
}

function buildUrl(path: string, origin?: string): string {
  const base = resolveDocsChatOrigin(origin);
  return `${base}${path}`;
}

async function readErrorMessage(response: Response): Promise<string> {
  const contentType = response.headers.get("content-type")?.toLowerCase() ?? "";
  try {
    if (contentType.includes("application/json")) {
      const payload: unknown = await response.json();
      const parsed = DocsChatErrorPayloadSchema.safeParse(payload);
      if (parsed.success && parsed.data.error.trim().length > 0) {
        return parsed.data.error.trim();
      }
    } else {
      const text = (await response.text()).trim();
      if (text.length > 0 && !text.startsWith("<")) {
        return text.slice(0, 240);
      }
    }
  } catch {
    return `Request failed with status ${response.status}.`;
  }
  return `Request failed with status ${response.status}.`;
}

async function parseJsonResponse<T>(
  response: Response,
  schema: z.ZodType<T>,
  label: string,
): Promise<T> {
  let raw: unknown;
  try {
    raw = await response.json();
  } catch {
    throw new DocsChatClientError(`${label} returned invalid JSON.`, "parse", response.status);
  }
  const errorCheck = DocsChatErrorPayloadSchema.safeParse(raw);
  if (errorCheck.success && errorCheck.data.error.trim().length > 0) {
    throw new DocsChatClientError(errorCheck.data.error.trim(), "server", response.status);
  }
  const parsed = schema.safeParse(raw);
  if (!parsed.success) {
    throw new DocsChatClientError(
      `${label} response did not match the expected shape.`,
      "parse",
      response.status,
    );
  }
  return parsed.data;
}

export interface FetchDocsChatStatusOptions {
  origin?: string;
  signal?: AbortSignal;
  fetchImpl?: typeof fetch;
}

function shouldFallbackToSameOrigin(err: unknown, options: { origin?: string }): boolean {
  if (options.origin !== undefined || resolveDocsChatOrigin() === "" || isAbortError(err)) {
    return false;
  }
  if (err instanceof DocsChatClientError) {
    return (
      err.kind === "parse" ||
      err.status === 404 ||
      err.status === 405 ||
      (err.status !== undefined && err.status >= 500)
    );
  }
  return err instanceof TypeError || err instanceof Error;
}

export async function fetchDocsChatStatusOnce(
  options: FetchDocsChatStatusOptions = {},
): Promise<DocsChatStatus> {
  const doFetch = options.fetchImpl ?? fetch;
  const response = await doFetch(buildUrl("/api/docs-chat/status", options.origin), {
    method: "GET",
    headers: {
      Accept: "application/json",
    },
    signal: options.signal,
  });

  if (!response.ok) {
    throw new DocsChatClientError(
      await readErrorMessage(response),
      "http",
      response.status,
    );
  }

  return parseJsonResponse(response, DocsChatStatusSchema, "Docs assistant status");
}

export async function fetchDocsChatStatus(
  options: FetchDocsChatStatusOptions = {},
): Promise<DocsChatStatus> {
  try {
    return await fetchDocsChatStatusOnce(options);
  } catch (err) {
    if (shouldFallbackToSameOrigin(err, options)) {
      return await fetchDocsChatStatusOnce({ ...options, origin: "" });
    }
    throw err;
  }
}

export interface AskDocsChatOptions {
  origin?: string;
  signal?: AbortSignal;
  onStatus?: (event: DocsChatStatusEvent) => void;
  fetchImpl?: typeof fetch;
}

interface ParsedSseEvent {
  event: string;
  data: string;
}

function parseSseBlock(block: string): ParsedSseEvent | null {
  const lines = block.split("\n");
  let event = "message";
  const dataLines: string[] = [];

  for (const line of lines) {
    if (line.length === 0 || line.startsWith(":")) {
      continue;
    }
    const colonIndex = line.indexOf(":");
    const field = colonIndex === -1 ? line : line.slice(0, colonIndex);
    const rawValue = colonIndex === -1 ? "" : line.slice(colonIndex + 1);
    const value = rawValue.startsWith(" ") ? rawValue.slice(1) : rawValue;

    if (field === "event") {
      event = value || "message";
    } else if (field === "data") {
      dataLines.push(value);
    }
  }

  if (dataLines.length === 0) {
    return null;
  }

  return {
    event,
    data: dataLines.join("\n"),
  };
}

function consumeSseBlocks(
  buffer: string,
  flush: boolean,
): { blocks: ParsedSseEvent[]; rest: string } {
  const trailingCr = !flush && buffer.endsWith("\r");
  const head = trailingCr ? buffer.slice(0, -1) : buffer;
  const normalized = head.replace(/\r\n/g, "\n").replace(/\r/g, "\n");

  const blocks: ParsedSseEvent[] = [];
  let cursor = 0;

  while (true) {
    const boundary = normalized.indexOf("\n\n", cursor);
    if (boundary === -1) {
      break;
    }
    const rawBlock = normalized.slice(cursor, boundary);
    cursor = boundary + 2;
    const parsed = parseSseBlock(rawBlock);
    if (parsed) {
      blocks.push(parsed);
    }
  }

  const tail = normalized.slice(cursor);
  if (flush) {
    if (tail.trim().length > 0) {
      const parsed = parseSseBlock(tail);
      if (parsed) {
        blocks.push(parsed);
      }
    }
    return { blocks, rest: "" };
  }

  return {
    blocks,
    rest: trailingCr ? `${tail}\r` : tail,
  };
}

function handleSseEvent(
  frame: ParsedSseEvent,
  statusCode: number,
  onStatus?: (event: DocsChatStatusEvent) => void,
): DocsChatReply | null {
  let payload: unknown;
  try {
    payload = JSON.parse(frame.data);
  } catch {
    throw new DocsChatClientError(
      `Invalid JSON in docs assistant "${frame.event}" event.`,
      "parse",
      statusCode,
    );
  }

  if (frame.event === "status") {
    const parsed = DocsChatStatusEventSchema.safeParse(payload);
    if (parsed.success) {
      onStatus?.(parsed.data);
    }
    return null;
  }

  if (frame.event === "error") {
    const parsed = DocsChatErrorPayloadSchema.safeParse(payload);
    const message =
      parsed.success && parsed.data.error.trim().length > 0
        ? parsed.data.error.trim()
        : "Docs assistant returned an error.";
    throw new DocsChatClientError(message, "server", statusCode);
  }

  if (frame.event === "result") {
    const errorCheck = DocsChatErrorPayloadSchema.safeParse(payload);
    if (errorCheck.success && errorCheck.data.error.trim().length > 0) {
      throw new DocsChatClientError(errorCheck.data.error.trim(), "server", statusCode);
    }
    const parsed = DocsChatReplySchema.safeParse(payload);
    if (!parsed.success) {
      throw new DocsChatClientError(
        "Docs assistant reply did not match the expected shape.",
        "parse",
        statusCode,
      );
    }
    return parsed.data;
  }

  return null;
}

function dispatchSseBlocks(
  blocks: ParsedSseEvent[],
  statusCode: number,
  onStatus?: (event: DocsChatStatusEvent) => void,
): DocsChatReply | null {
  for (const block of blocks) {
    const reply = handleSseEvent(block, statusCode, onStatus);
    if (reply) {
      return reply;
    }
  }
  return null;
}

async function readSseReply(
  response: Response,
  onStatus?: (event: DocsChatStatusEvent) => void,
): Promise<DocsChatReply> {
  if (!response.body) {
    const text = await response.text();
    const { blocks } = consumeSseBlocks(text, true);
    const reply = dispatchSseBlocks(blocks, response.status, onStatus);
    if (reply) {
      return reply;
    }
    throw new DocsChatClientError(
      "Docs assistant stream ended before returning a reply.",
      "stream",
      response.status,
    );
  }

  const reader = response.body.getReader();
  const decoder = new TextDecoder("utf-8");
  let buffer = "";

  try {
    while (true) {
      const { value, done } = await reader.read();
      if (done) {
        buffer += decoder.decode();
        const { blocks } = consumeSseBlocks(buffer, true);
        const reply = dispatchSseBlocks(blocks, response.status, onStatus);
        if (reply) {
          return reply;
        }
        break;
      }

      buffer += decoder.decode(value, { stream: true });
      const { blocks, rest } = consumeSseBlocks(buffer, false);
      buffer = rest;
      const reply = dispatchSseBlocks(blocks, response.status, onStatus);
      if (reply) {
        return reply;
      }
    }
  } finally {
    await reader.cancel().catch(() => undefined);
  }

  throw new DocsChatClientError(
    "Docs assistant stream ended before returning a reply.",
    "stream",
    response.status,
  );
}

async function askDocsChatOnce(
  request: DocsChatRequest,
  options: AskDocsChatOptions = {},
): Promise<DocsChatReply> {
  const doFetch = options.fetchImpl ?? fetch;
  const body: DocsChatRequest = {
    question: request.question,
  };
  if (request.currentPage) {
    body.currentPage = request.currentPage;
  }
  if (request.history && request.history.length > 0) {
    const bounded = boundHistory(request.history);
    if (bounded.length > 0) {
      body.history = bounded;
    }
  }

  const response = await doFetch(buildUrl("/api/docs-chat", options.origin), {
    method: "POST",
    headers: {
      Accept: "text/event-stream, application/json",
      "Content-Type": "application/json",
    },
    body: JSON.stringify(body),
    signal: options.signal,
  });

  if (!response.ok) {
    throw new DocsChatClientError(
      await readErrorMessage(response),
      "http",
      response.status,
    );
  }

  const contentType = response.headers.get("content-type")?.toLowerCase() ?? "";
  if (contentType.includes("application/json")) {
    return parseJsonResponse(response, DocsChatReplySchema, "Docs assistant");
  }

  return readSseReply(response, options.onStatus);
}

export async function askDocsChat(
  request: DocsChatRequest,
  options: AskDocsChatOptions = {},
): Promise<DocsChatReply> {
  try {
    return await askDocsChatOnce(request, options);
  } catch (err) {
    if (shouldFallbackToSameOrigin(err, options)) {
      return await askDocsChatOnce(request, { ...options, origin: "" });
    }
    throw err;
  }
}
