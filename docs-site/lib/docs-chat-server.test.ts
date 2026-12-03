import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, test } from "node:test";
import { POST as chatPOST } from "../api/docs-chat";
import { GET as statusGET } from "../api/docs-chat/status";
import {
  resetCorpusCache,
  resolveProvider,
  runDocsChat,
} from "../api/_lib";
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
  "GITHUB_TOKEN",
  "T12_GH_TOKEN",
  "T12_DOCS_DATABASE_URL",
  "DATABASE_URL",
  "T12_AGY_OAUTH",
  "T12_WORKFLOW_REPO",
  "T12_WORKFLOW_FILE",
  "T12_DOCS_CHAT_WORKFLOW_FILE",
  "T12_WORKFLOW_REF",
  "VERCEL_GIT_COMMIT_REF",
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

describe("agy OAuth worker provider resolution & dispatch", () => {
  test("ignores GEMINI_API_KEY and selects agy when GITHUB_TOKEN and DATABASE_URL are set", () => {
    process.env.GEMINI_API_KEY = "AIza-ignored";
    process.env.GOOGLE_API_KEY = "AIza-also-ignored";
    assert.equal(resolveProvider(process.env).provider, "docs-search");

    process.env.GITHUB_TOKEN = "ghp_test_token";
    process.env.DATABASE_URL = "postgresql://user:pass@ep-test.neon.tech/neondb";
    process.env.T12_WORKFLOW_REF = "staging";

    const cfg = resolveProvider(process.env);
    assert.equal(cfg.provider, "agy");
    assert.equal(cfg.model, "gemini-4-hydrogen");
    assert.equal(cfg.thinking, "medium");
    assert.equal(cfg.agy?.workflowRef, "staging");
    assert.equal(cfg.agy?.workflowFile, "t12-worker.yml");

    process.env.T12_AGY_OAUTH = "0";
    assert.equal(resolveProvider(process.env).provider, "docs-search");
  });

  test("prefers T12_DOCS_DATABASE_URL over DATABASE_URL when both are set", () => {
    process.env.GITHUB_TOKEN = "ghp_test_token";
    process.env.DATABASE_URL = "postgresql://user:pass@ep-factory.neon.tech/neondb";
    process.env.T12_DOCS_DATABASE_URL = "postgresql://user:pass@ep-docs.neon.tech/neondb";

    const cfg = resolveProvider(process.env);
    assert.equal(cfg.provider, "agy");
    assert.equal(cfg.agy?.databaseUrl, "postgresql://user:pass@ep-docs.neon.tech/neondb");
  });

  test("stores job in Neon, dispatches t12-worker.yml with action docs-chat, polls result, and verifies citations", async () => {
    process.env.GITHUB_TOKEN = "ghp_test_agy";
    process.env.DATABASE_URL = "postgresql://user:pass@ep-test.neon.tech/neondb";
    process.env.T12_WORKFLOW_REPO = "cone-labs/turbo-12f";
    process.env.T12_WORKFLOW_REF = "staging";

    const neonCalls: Array<{ query: string; params: unknown[] }> = [];
    let dispatchPayload: Record<string, unknown> | null = null;
    let pollCount = 0;

    const mockFetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url === "https://ep-test.neon.tech/sql") {
        const headers = new Headers(init?.headers);
        assert.equal(headers.get("neon-connection-string"), process.env.DATABASE_URL);
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          query: string;
          params: unknown[];
        };
        neonCalls.push(body);

        if (body.query.startsWith("INSERT INTO documents")) {
          return Response.json({ rows: [] });
        }
        if (body.query.startsWith("SELECT doc::text FROM documents")) {
          pollCount += 1;
          if (pollCount === 1) {
            return Response.json({
              rows: [[JSON.stringify({ status: "running" })]],
            });
          }
          return Response.json({
            rows: [
              [
                JSON.stringify({
                  status: "done",
                  rawText: JSON.stringify({
                    status: "answered",
                    answer: "Answered via agy OAuth worker.",
                    citations: [
                      {
                        url: "/docs/architecture/context-and-specs",
                        heading: "Context and specs",
                        quote: "All six must-haves must be populated",
                      },
                    ],
                  }),
                }),
              ],
            ],
          });
        }
      }

      if (
        url ===
        "https://api.github.com/repos/cone-labs/turbo-12f/actions/workflows/t12-worker.yml/dispatches"
      ) {
        const headers = new Headers(init?.headers);
        assert.equal(headers.get("authorization"), "Bearer ghp_test_agy");
        dispatchPayload = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
        return new Response(null, { status: 204 });
      }

      throw new Error(`Unexpected fetch URL: ${url}`);
    }) as typeof fetch;

    const reply = await runDocsChat(
      { question: "How does Context verify specs?" },
      "https://docs.example.com/api/docs-chat",
      undefined,
      {
        fetchImpl: mockFetch,
        pollIntervalMs: 0,
        maxWaitMs: 5000,
      },
    );

    assert.equal(reply.status, "answered");
    assert.match(reply.answer, /Answered via agy OAuth worker/);
    assert.equal(reply.citations.length, 1);
    assert.equal(reply.citations[0]?.url, "/docs/architecture/context-and-specs");

    assert.ok(dispatchPayload);
    const inputs = (dispatchPayload as { ref: string; inputs: Record<string, string> }).inputs;
    assert.equal((dispatchPayload as { ref: string }).ref, "staging");
    assert.equal(inputs.action, "docs-chat");
    assert.ok(inputs.job_key.startsWith("dc-"));
    assert.equal(neonCalls[0]?.params[0], inputs.job_key);
    assert.equal(pollCount, 2);
  });

  test("returns grounded search fallback if agy worker is still warming up past maxWaitMs", async () => {
    process.env.GITHUB_TOKEN = "ghp_test_agy";
    process.env.DATABASE_URL = "postgresql://user:pass@ep-test.neon.tech/neondb";

    const mockFetch = (async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url === "https://ep-test.neon.tech/sql") {
        return Response.json({ rows: [[JSON.stringify({ status: "queued" })]] });
      }
      if (url.includes("/actions/workflows/")) {
        return new Response(null, { status: 204 });
      }
      throw new Error(`Unexpected URL: ${url}`);
    }) as typeof fetch;

    const reply = await runDocsChat(
      { question: "How do parallel lanes merge?" },
      "https://docs.example.com/api/docs-chat",
      undefined,
      {
        fetchImpl: mockFetch,
        pollIntervalMs: 1,
        maxWaitMs: 0,
      },
    );

    assert.equal(reply.status, "answered");
    assert.match(reply.answer, /warming up/i);
    assert.ok(reply.citations.length >= 1);
  });

  test("auto-creates documents table and retries upsert when Neon reports missing relation", async () => {
    process.env.GITHUB_TOKEN = "ghp_test_agy";
    process.env.DATABASE_URL = "postgresql://user:pass@ep-test.neon.tech/neondb";

    const sqlQueries: string[] = [];
    let insertAttempts = 0;

    const mockFetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url === "https://ep-test.neon.tech/sql") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { query: string };
        sqlQueries.push(body.query);
        if (body.query.startsWith("INSERT INTO documents")) {
          insertAttempts += 1;
          if (insertAttempts === 1) {
            return new Response('relation "documents" does not exist', { status: 400 });
          }
          return Response.json({ rows: [] });
        }
        if (body.query.startsWith("CREATE TABLE IF NOT EXISTS documents")) {
          return Response.json({ rows: [] });
        }
        if (body.query.startsWith("SELECT doc::text FROM documents")) {
          return Response.json({
            rows: [
              [
                JSON.stringify({
                  status: "done",
                  rawText: JSON.stringify({
                    status: "answered",
                    answer: "Bootstrapped table and answered.",
                    citations: [
                      {
                        url: "/docs/architecture/overview",
                        heading: "Overview",
                        quote: "How turbo-12f stacks",
                      },
                    ],
                  }),
                }),
              ],
            ],
          });
        }
      }
      if (url.includes("/actions/workflows/")) {
        return new Response(null, { status: 204 });
      }
      throw new Error(`Unexpected URL: ${url}`);
    }) as typeof fetch;

    const reply = await runDocsChat(
      { question: "How does turbo-12f stack packages?" },
      "https://docs.example.com/api/docs-chat",
      undefined,
      {
        fetchImpl: mockFetch,
        pollIntervalMs: 0,
        maxWaitMs: 5000,
      },
    );

    assert.equal(insertAttempts, 2);
    assert.ok(sqlQueries.some((q) => q.startsWith("CREATE TABLE IF NOT EXISTS documents")));
    assert.equal(reply.status, "answered");
    assert.match(reply.answer, /Bootstrapped table and answered/);
  });
});

describe("serverless docs-chat API", () => {
  test("GET /api/docs-chat/status reports indexed pages and grounded fallback provider", async () => {
    const res = await statusGET(new Request("https://docs.example.com/api/docs-chat/status"));
    assert.equal(res.status, 200);
    const body = DocsChatStatusSchema.parse(await res.json());
    assert.equal(body.enabled, true);
    assert.ok(body.pages >= 20, `expected >= 20 indexed pages, got ${body.pages}`);
    assert.equal(body.provider, "docs-search");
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

  test("fetchDocsChatStatus falls back to same-origin when env origin returns 500", async () => {
    process.env.NEXT_PUBLIC_DOCS_CHAT_ORIGIN = "https://broken-external.example.com";
    const visitedUrls: string[] = [];

    const mockFetch = (async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      visitedUrls.push(url);
      if (url.startsWith("https://broken-external.example.com")) {
        return Response.json({ error: "External backend crashed" }, { status: 500 });
      }
      if (url === "/api/docs-chat/status") {
        return Response.json({
          enabled: true,
          model: "gemini-4-hydrogen",
          thinking: "medium",
          pages: 30,
          provider: "agy",
        });
      }
      throw new Error(`Unexpected URL: ${url}`);
    }) as typeof fetch;

    const status = await fetchDocsChatStatus({ fetchImpl: mockFetch });
    assert.equal(status.provider, "agy");
    assert.deepEqual(visitedUrls, [
      "https://broken-external.example.com/api/docs-chat/status",
      "/api/docs-chat/status",
    ]);
  });
});
