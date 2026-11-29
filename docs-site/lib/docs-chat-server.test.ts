import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, test } from "node:test";
import { POST as chatPOST } from "../api/docs-chat";
import { GET as oauthStartGET } from "../api/docs-chat/oauth/start";
import { GET as statusGET } from "../api/docs-chat/status";
import {
  OAUTH_COOKIE_NAME,
  encodeOAuthCookie,
  resetCorpusCache,
  resetOAuthTokenCache,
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
  "GOOGLE_OAUTH_CREDENTIALS_B64",
  "GOOGLE_OAUTH_CREDENTIALS_JSON",
  "GOOGLE_OAUTH_CLIENT_ID",
  "GOOGLE_OAUTH_CLIENT_SECRET",
  "GOOGLE_OAUTH_REFRESH_TOKEN",
  "GOOGLE_OAUTH_ACCESS_TOKEN",
  "GOOGLE_CLOUD_PROJECT",
  "GCLOUD_PROJECT",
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
  resetOAuthTokenCache();
});

afterEach(() => {
  resetCorpusCache();
  resetOAuthTokenCache();
  for (const key of ENV_KEYS) {
    const prev = savedEnv[key];
    if (prev === undefined) {
      delete process.env[key];
    } else {
      process.env[key] = prev;
    }
  }
});

describe("Google OAuth provider resolution & flow", () => {
  test("ignores GEMINI_API_KEY and GOOGLE_API_KEY, defaulting to docs-search without OAuth", () => {
    process.env.GEMINI_API_KEY = "AIza-should-be-ignored";
    process.env.GOOGLE_API_KEY = "AIza-also-ignored";
    const resolved = resolveProvider(process.env);
    assert.equal(resolved.provider, "docs-search");
  });

  test("resolves google-oauth from GOOGLE_OAUTH_CREDENTIALS_B64, env vars, and session cookie", async () => {
    const b64 = Buffer.from(
      JSON.stringify({
        client_id: "cid-b64",
        client_secret: "csec-b64",
        refresh_token: "rtok-b64",
        quota_project_id: "proj-123",
      }),
      "utf8",
    ).toString("base64");
    process.env.GOOGLE_OAUTH_CREDENTIALS_B64 = b64;
    const fromB64 = resolveProvider(process.env);
    assert.equal(fromB64.provider, "google-oauth");
    assert.equal(fromB64.oauth?.quotaProjectId, "proj-123");

    delete process.env.GOOGLE_OAUTH_CREDENTIALS_B64;
    process.env.GOOGLE_OAUTH_CLIENT_ID = "cid-env";
    process.env.GOOGLE_OAUTH_CLIENT_SECRET = "csec-env";
    process.env.GOOGLE_OAUTH_REFRESH_TOKEN = "rtok-env";
    const fromEnv = resolveProvider(process.env);
    assert.equal(fromEnv.provider, "google-oauth");
    assert.equal(fromEnv.oauth?.refreshToken, "rtok-env");

    delete process.env.GOOGLE_OAUTH_CLIENT_ID;
    delete process.env.GOOGLE_OAUTH_CLIENT_SECRET;
    delete process.env.GOOGLE_OAUTH_REFRESH_TOKEN;
    const cookieVal = encodeOAuthCookie({
      accessToken: "ya29.cookie-token",
      expiresAt: Date.now() + 3600_000,
    });
    const req = new Request("https://docs.example.com/api/docs-chat/status", {
      headers: { cookie: `${OAUTH_COOKIE_NAME}=${cookieVal}` },
    });
    const statusRes = await statusGET(req);
    assert.equal(statusRes.status, 200);
    const body = DocsChatStatusSchema.parse(await statusRes.json());
    assert.equal(body.provider, "google-oauth");
  });

  test("exchanges refresh token and calls Gemini with Bearer OAuth header (no API key)", async () => {
    process.env.GOOGLE_OAUTH_CLIENT_ID = "cid-test";
    process.env.GOOGLE_OAUTH_CLIENT_SECRET = "csec-test";
    process.env.GOOGLE_OAUTH_REFRESH_TOKEN = "rtok-test";
    process.env.GOOGLE_CLOUD_PROJECT = "proj-oauth";

    const seenCalls: Array<{ url: string; auth: string | null; apiKey: string | null; project: string | null }> = [];
    const mockFetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const headers = new Headers(init?.headers);
      seenCalls.push({
        url,
        auth: headers.get("authorization"),
        apiKey: headers.get("x-goog-api-key"),
        project: headers.get("x-goog-user-project"),
      });

      if (url === "https://oauth2.googleapis.com/token") {
        return Response.json({ access_token: "ya29.fresh-oauth-token", expires_in: 3600 });
      }
      if (url.includes("generativelanguage.googleapis.com/v1beta/models/")) {
        return Response.json({
          candidates: [
            {
              content: {
                parts: [
                  {
                    text: JSON.stringify({
                      status: "answered",
                      answer: "Verified via Google OAuth.",
                      citations: [
                        {
                          url: "/docs/architecture/context-and-specs",
                          heading: "Context and specs",
                          quote: "All six must-haves must be populated",
                        },
                      ],
                    }),
                  },
                ],
              },
            },
          ],
        });
      }
      throw new Error(`Unexpected fetch URL: ${url}`);
    }) as typeof fetch;

    const reply = await runDocsChat(
      { question: "How does spec verification work?" },
      "https://docs.example.com/api/docs-chat",
      undefined,
      { fetchImpl: mockFetch },
    );

    assert.equal(reply.status, "answered");
    assert.equal(reply.citations.length, 1);
    assert.equal(seenCalls.length, 2);
    assert.equal(seenCalls[0]?.url, "https://oauth2.googleapis.com/token");
    assert.ok(!seenCalls[1]?.url.includes("key="));
    assert.equal(seenCalls[1]?.auth, "Bearer ya29.fresh-oauth-token");
    assert.equal(seenCalls[1]?.apiKey, null);
    assert.equal(seenCalls[1]?.project, "proj-oauth");
  });

  test("GET /api/docs-chat/oauth/start redirects when configured and returns 503 when unset", async () => {
    const missingRes = oauthStartGET(
      new Request("https://docs.example.com/api/docs-chat/oauth/start"),
    );
    assert.equal(missingRes.status, 503);

    process.env.GOOGLE_OAUTH_CLIENT_ID = "cid-start";
    const okRes = oauthStartGET(
      new Request("https://docs.example.com/api/docs-chat/oauth/start"),
    );
    assert.equal(okRes.status, 302);
    const loc = okRes.headers.get("location") ?? "";
    assert.match(loc, /^https:\/\/accounts\.google\.com\/o\/oauth2\/v2\/auth\?/);
    assert.match(loc, /client_id=cid-start/);
    assert.match(okRes.headers.get("set-cookie") ?? "", /t12_docs_oauth_state=/);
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
});
