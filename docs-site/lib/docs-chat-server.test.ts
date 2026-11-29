import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, test } from "node:test";
import { POST as chatPOST } from "../api/docs-chat";
import { GET as statusGET } from "../api/docs-chat/status";
import { resetCorpusCache } from "../api/_lib";
import {
  askDocsChat,
  DocsChatReplySchema,
  DocsChatStatusSchema,
  fetchDocsChatStatus,
  type DocsChatStatusEvent,
} from "./docs-chat-client";

const ENV_KEYS = [
  "NEXT_PUBLIC_DOCS_CHAT_ORIGIN",
  "GEMINI_API_KEY",
  "GOOGLE_API_KEY",
  "OPENROUTER_API_KEY",
  "OPENAI_API_KEY",
  "DOCS_CHAT_API_KEY",
  "DOCS_CHAT_BASE_URL",
  "DOCS_CHAT_MODEL",
] as const;

let savedEnv: Record<string, string | undefined> = {};

beforeEach(() => {
  savedEnv = {};
  for (const key of ENV_KEYS) {
    savedEnv[key] = process.env[key];
    delete process.env[key];
  }
});

afterEach(() => {
  resetCorpusCache();
  for (const key of ENV_KEYS) {
    const prev = savedEnv[key];
    if (prev === undefined) {
      delete process.env[key];
    } else {
      process.env[key] = prev;
    }
  }
});

describe("serverless docs-chat API", () => {
  test("GET /api/docs-chat/status reports indexed pages and grounded fallback provider", async () => {
    const res = await statusGET(new Request("https://docs.example.com/api/docs-chat/status"));
    assert.equal(res.status, 200);
    const body = DocsChatStatusSchema.parse(await res.json());
    assert.equal(body.enabled, true);
    assert.ok(body.pages >= 20, `expected >= 20 indexed pages, got ${body.pages}`);
    assert.ok(body.provider.length > 0);
  });

  test("POST /api/docs-chat streams status events and verified /docs citations over SSE", async () => {
    const req = new Request("https://docs.example.com/api/docs-chat", {
      method: "POST",
      headers: {
        Accept: "text/event-stream",
        "Content-Type": "application/json",
      },
      body: JSON.stringify({
        question: "How does turbo-12f verify specifications and context gates?",
        currentPage: "/docs/architecture/context-and-specs",
      }),
    });

    const res = await chatPOST(req);
    assert.equal(res.status, 200);
    assert.match(res.headers.get("content-type") ?? "", /text\/event-stream/);

    const stages: DocsChatStatusEvent[] = [];
    const reply = await askDocsChat(
      { question: "ignored" },
      {
        onStatus: (ev) => stages.push(ev),
        fetchImpl: (async () => res) as typeof fetch,
      },
    );

    assert.deepEqual(
      stages.map((s) => s.stage),
      ["searching", "thinking", "verifying"],
    );
    assert.equal(reply.status, "answered");
    assert.ok(reply.citations.length >= 1, "expected at least one citation");
    for (const c of reply.citations) {
      assert.ok(c.url.startsWith("/docs"), `invalid citation url: ${c.url}`);
      assert.ok(c.quote.length <= 280);
    }
  });

  test("POST /api/docs-chat rejects empty questions with 400 and supports JSON responses", async () => {
    const badRes = await chatPOST(
      new Request("https://docs.example.com/api/docs-chat", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ question: "   " }),
      }),
    );
    assert.equal(badRes.status, 400);

    const okRes = await chatPOST(
      new Request("https://docs.example.com/api/docs-chat", {
        method: "POST",
        headers: {
          Accept: "application/json",
          "Content-Type": "application/json",
        },
        body: JSON.stringify({ question: "How do parallel lanes merge?" }),
      }),
    );
    assert.equal(okRes.status, 200);
    const parsed = DocsChatReplySchema.parse(await okRes.json());
    assert.equal(parsed.status, "answered");
  });
});

describe("same-origin fallback when NEXT_PUBLIC_DOCS_CHAT_ORIGIN fails", () => {
  test("fetchDocsChatStatus and askDocsChat retry same-origin when env origin returns 404", async () => {
    process.env.NEXT_PUBLIC_DOCS_CHAT_ORIGIN = "https://app-without-chat.example.com";
    const visitedUrls: string[] = [];

    const mockFetch = (async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      visitedUrls.push(url);
      if (url.startsWith("https://app-without-chat.example.com")) {
        return new Response("<html>404</html>", { status: 404, headers: { "Content-Type": "text/html" } });
      }
      if (url === "/api/docs-chat/status") {
        return Response.json({
          enabled: true,
          model: "bm25-grounded",
          thinking: "instant",
          pages: 30,
          provider: "docs-search",
        });
      }
      if (url === "/api/docs-chat") {
        return Response.json({
          status: "answered",
          answer: "Grounded answer.",
          citations: [{ url: "/docs", heading: "Intro", quote: "quote" }],
          model: "bm25-grounded",
          thinking: "instant",
          durationMs: 2,
        });
      }
      throw new Error(`Unexpected URL: ${url}`);
    }) as typeof fetch;

    const status = await fetchDocsChatStatus({ fetchImpl: mockFetch });
    assert.equal(status.provider, "docs-search");

    const reply = await askDocsChat(
      { question: "What is turbo-12f?" },
      { fetchImpl: mockFetch },
    );
    assert.equal(reply.status, "answered");
    assert.deepEqual(visitedUrls, [
      "https://app-without-chat.example.com/api/docs-chat/status",
      "/api/docs-chat/status",
      "https://app-without-chat.example.com/api/docs-chat",
      "/api/docs-chat",
    ]);
  });
});
