import assert from "node:assert/strict";
import { describe, test } from "node:test";
import {
  askDocsChat,
  boundHistory,
  DocsChatClientError,
  fetchDocsChatStatus,
  isAbortError,
  MAX_HISTORY_TURNS,
  MAX_TURN_CHARS,
  resolveDocsChatOrigin,
  type DocsChatHistoryTurn,
  type DocsChatReply,
  type DocsChatStatusEvent,
} from "./docs-chat-client";

function sseStreamResponse(
  chunks: string[],
  init: ResponseInit = {},
): Response {
  const encoder = new TextEncoder();
  const stream = new ReadableStream<Uint8Array>({
    async start(controller) {
      for (const chunk of chunks) {
        controller.enqueue(encoder.encode(chunk));
        await Promise.resolve();
      }
      controller.close();
    },
  });
  const headers = new Headers(init.headers);
  if (!headers.has("Content-Type")) {
    headers.set("Content-Type", "text/event-stream; charset=utf-8");
  }
  return new Response(stream, {
    status: init.status ?? 200,
    headers,
  });
}

describe("resolveDocsChatOrigin", () => {
  test("returns empty string for blank input and trims trailing slashes", () => {
    assert.equal(resolveDocsChatOrigin(""), "");
    assert.equal(resolveDocsChatOrigin("   "), "");
    assert.equal(resolveDocsChatOrigin("https://docs.example.com/"), "https://docs.example.com");
    assert.equal(resolveDocsChatOrigin("  http://127.0.0.1:8790///  "), "http://127.0.0.1:8790");
  });
});

describe("fetchDocsChatStatus", () => {
  test("requests status from configured origin and parses payload", async () => {
    let requestedUrl = "";
    let requestedMethod = "";
    const fetchMock = (async (input: RequestInfo | URL, init?: RequestInit) => {
      requestedUrl = typeof input === "string" ? input : input.toString();
      requestedMethod = init?.method ?? "";
      return Response.json({
        enabled: true,
        model: "gemini-4-hydrogen",
        thinking: "medium",
        pages: 27,
        provider: "agy",
      });
    }) as typeof fetch;

    const status = await fetchDocsChatStatus({
      origin: "http://127.0.0.1:8790/",
      fetchImpl: fetchMock,
    });

    assert.equal(requestedUrl, "http://127.0.0.1:8790/api/docs-chat/status");
    assert.equal(requestedMethod, "GET");
    assert.deepEqual(status, {
      enabled: true,
      model: "gemini-4-hydrogen",
      thinking: "medium",
      pages: 27,
      provider: "agy",
    });
  });

  test("throws DocsChatClientError on HTTP failure", async () => {
    const fetchMock = (async () =>
      Response.json({ error: "docs assistant disabled" }, { status: 503 })) as typeof fetch;

    await assert.rejects(
      () => fetchDocsChatStatus({ origin: "", fetchImpl: fetchMock }),
      (err: unknown) => {
        assert.ok(err instanceof DocsChatClientError);
        assert.equal(err.kind, "http");
        assert.equal(err.status, 503);
        assert.equal(err.message, "docs assistant disabled");
        return true;
      },
    );
  });
});

describe("askDocsChat", () => {
  test("parses multi-chunk SSE frames with split CRLF boundaries and status updates", async () => {
    let capturedHeaders: Headers | undefined;
    let capturedBody: unknown;
    let capturedUrl = "";

    const reply: DocsChatReply = {
      status: "answered",
      answer: "Run `factory/bin/t12 ui` to start the local web app.",
      citations: [
        {
          url: "/docs/guides/quickstart/",
          heading: "Start the app",
          quote: "factory/bin/t12 ui listens on port 8790.",
        },
      ],
      model: "gemini-4-hydrogen",
      thinking: "medium",
      durationMs: 1420,
    };

    const splitResultPayload = `event: result\ndata: ${JSON.stringify(reply)}\n\n`;
    const chunks = [
      ": keepalive\r",
      "\n\r\nevent: status\r\ndata: {\"stage\":\"searching\"",
      "}\r\n\r\n",
      "event: status\ndata: {\"stage\":\"thinking\",\"model\":\"gemini-4-hydrogen\",\"thinking\":\"medium\"}\n\n",
      "event: status\ndata: {\"stage\":\"verifying\"}\n\n",
      splitResultPayload.slice(0, 48),
      splitResultPayload.slice(48),
    ];

    const fetchMock = (async (input: RequestInfo | URL, init?: RequestInit) => {
      capturedUrl = typeof input === "string" ? input : input.toString();
      capturedHeaders = new Headers(init?.headers);
      capturedBody = JSON.parse(String(init?.body ?? "{}"));
      return sseStreamResponse(chunks);
    }) as typeof fetch;

    const statuses: DocsChatStatusEvent[] = [];
    const result = await askDocsChat(
      {
        question: "How do I start t12 ui?",
        currentPage: "/docs/",
        history: [{ role: "user", content: "hi" }],
      },
      {
        origin: "",
        onStatus: (ev) => statuses.push(ev),
        fetchImpl: fetchMock,
      },
    );

    assert.equal(capturedUrl, "/api/docs-chat");
    assert.equal(capturedHeaders?.get("Content-Type"), "application/json");
    assert.equal(capturedHeaders?.get("Accept"), "text/event-stream, application/json");
    assert.deepEqual(capturedBody, {
      question: "How do I start t12 ui?",
      currentPage: "/docs/",
      history: [{ role: "user", content: "hi" }],
    });
    assert.deepEqual(statuses, [
      { stage: "searching" },
      { stage: "thinking", model: "gemini-4-hydrogen", thinking: "medium" },
      { stage: "verifying" },
    ]);
    assert.deepEqual(result, reply);
  });

  test("surfaces SSE error events as DocsChatClientError", async () => {
    const fetchMock = (async () =>
      sseStreamResponse([
        "event: status\ndata: {\"stage\":\"searching\"}\n\n",
        "event: error\ndata: {\"error\":\"model quota exceeded\"}\n\n",
      ])) as typeof fetch;

    await assert.rejects(
      () => askDocsChat({ question: "test" }, { fetchImpl: fetchMock }),
      (err: unknown) => {
        assert.ok(err instanceof DocsChatClientError);
        assert.equal(err.kind, "server");
        assert.equal(err.message, "model quota exceeded");
        return true;
      },
    );
  });

  test("falls back cleanly to application/json responses and normalizes null citations", async () => {
    const fetchMock = (async () =>
      Response.json({
        status: "not_in_docs",
        answer: "I could not find that in the documentation.",
        citations: null,
        model: "gemini-4-hydrogen",
        thinking: "medium",
        durationMs: 350,
      })) as typeof fetch;

    const result = await askDocsChat({ question: "unknown topic" }, { fetchImpl: fetchMock });

    assert.deepEqual(result, {
      status: "not_in_docs",
      answer: "I could not find that in the documentation.",
      citations: [],
      model: "gemini-4-hydrogen",
      thinking: "medium",
      durationMs: 350,
    });
  });

  test("handles HTTP error responses cleanly", async () => {
    const fetchMock = (async () =>
      new Response("Service Unavailable", {
        status: 503,
        headers: { "Content-Type": "text/plain" },
      })) as typeof fetch;

    await assert.rejects(
      () => askDocsChat({ question: "test" }, { fetchImpl: fetchMock }),
      (err: unknown) => {
        assert.ok(err instanceof DocsChatClientError);
        assert.equal(err.kind, "http");
        assert.equal(err.status, 503);
        assert.equal(err.message, "Service Unavailable");
        return true;
      },
    );
  });

  test("rejects with AbortError when aborted mid-stream", async () => {
    const controller = new AbortController();
    const fetchMock = (async (_input: RequestInfo | URL, init?: RequestInit) => {
      const encoder = new TextEncoder();
      const stream = new ReadableStream<Uint8Array>({
        start(streamController) {
          streamController.enqueue(encoder.encode("event: status\ndata: {\"stage\":\"searching\"}\n\n"));
          init?.signal?.addEventListener("abort", () => {
            streamController.error(new DOMException("The operation was aborted.", "AbortError"));
          });
        },
      });
      return new Response(stream, {
        status: 200,
        headers: { "Content-Type": "text/event-stream" },
      });
    }) as typeof fetch;

    await assert.rejects(
      () =>
        askDocsChat(
          { question: "abort me" },
          {
            signal: controller.signal,
            onStatus: () => controller.abort(),
            fetchImpl: fetchMock,
          },
        ),
      (err: unknown) => {
        assert.equal(isAbortError(err), true);
        return true;
      },
    );
  });

  test("fails when SSE stream ends without a result event", async () => {
    const fetchMock = (async () =>
      sseStreamResponse(["event: status\ndata: {\"stage\":\"searching\"}\n\n"])) as typeof fetch;

    await assert.rejects(
      () => askDocsChat({ question: "incomplete" }, { fetchImpl: fetchMock }),
      (err: unknown) => {
        assert.ok(err instanceof DocsChatClientError);
        assert.equal(err.kind, "stream");
        return true;
      },
    );
  });

  test("flushes a trailing SSE result frame without a closing blank line", async () => {
    const reply: DocsChatReply = {
      status: "answered",
      answer: "Use `t12 preview` to inspect a built product.",
      citations: [],
      model: "gemini-4-hydrogen",
      thinking: "medium",
      durationMs: 410,
    };
    const fetchMock = (async () =>
      sseStreamResponse([`event: result\ndata: ${JSON.stringify(reply)}`])) as typeof fetch;

    const result = await askDocsChat({ question: "preview" }, { fetchImpl: fetchMock });
    assert.deepEqual(result, reply);
  });

  test("bounds sent history to the latest 6 non-empty turns at 1000 chars each", async () => {
    const longHistory: DocsChatHistoryTurn[] = [];
    for (let i = 1; i <= 10; i += 1) {
      longHistory.push({
        role: i % 2 === 1 ? "user" : "assistant",
        content: `turn-${i}-${"x".repeat(5000)}`,
      });
    }
    const direct = boundHistory([
      ...longHistory,
      { role: "user", content: "   " },
    ]);
    assert.equal(direct.length, MAX_HISTORY_TURNS);
    assert.equal(direct[0].content.startsWith("turn-5-"), true);
    assert.equal(direct[0].content.length, MAX_TURN_CHARS);

    let sentBody = "";
    const reply: DocsChatReply = {
      status: "answered",
      answer: "Bounded cleanly.",
      citations: [],
      model: "gemini-4-hydrogen",
      thinking: "medium",
      durationMs: 120,
    };
    const fetchMock = (async (_input: RequestInfo | URL, init?: RequestInit) => {
      sentBody = String(init?.body ?? "");
      return new Response(JSON.stringify(reply), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    }) as typeof fetch;

    await askDocsChat({ question: "follow up", history: longHistory }, { fetchImpl: fetchMock });
    const decoded = JSON.parse(sentBody) as { history?: DocsChatHistoryTurn[] };
    assert.equal(decoded.history?.length, MAX_HISTORY_TURNS);
    assert.equal(decoded.history?.[0]?.content.startsWith("turn-5-"), true);
    assert.equal(decoded.history?.[0]?.content.length, MAX_TURN_CHARS);
  });
});
