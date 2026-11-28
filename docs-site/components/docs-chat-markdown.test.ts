import assert from "node:assert/strict";
import { describe, test } from "node:test";
import {
  buildTranscriptMarkdown,
  getPageContextLabel,
  getStarterPrompts,
} from "../lib/docs-chat-prompts";
import { formatQuotePreview, isSafeHref, parseMarkdownBlocks } from "./docs-chat-markdown";

describe("parseMarkdownBlocks", () => {
  test("parses paragraphs, fenced code blocks, headings, bullet lists, and numbered lists", () => {
    const source = [
      "### Start the server",
      "",
      "Run the command below:",
      "",
      "```sh",
      "factory/bin/t12 ui",
      "```",
      "",
      "- Step one",
      "- Step two",
      "",
      "1. First",
      "2. Second",
    ].join("\n");

    assert.deepEqual(parseMarkdownBlocks(source), [
      { kind: "heading", text: "Start the server" },
      { kind: "paragraph", text: "Run the command below:" },
      { kind: "code", language: "sh", content: "factory/bin/t12 ui" },
      { kind: "list", ordered: false, items: ["Step one", "Step two"] },
      { kind: "list", ordered: true, items: ["First", "Second"] },
    ]);
  });

  test("parses pipe tables and blockquotes alongside paragraphs", () => {
    const source = [
      "> Always pass `--request <id>` for v2 verbs.",
      "",
      "| Flag | Default | Purpose |",
      "| --- | --- | --- |",
      "| `--home` | `~/t12/home` | Override state home |",
      "| `--port` | `8790` | Bind HTTP listener |",
    ].join("\n");

    assert.deepEqual(parseMarkdownBlocks(source), [
      { kind: "blockquote", lines: ["Always pass `--request <id>` for v2 verbs."] },
      {
        kind: "table",
        headers: ["Flag", "Default", "Purpose"],
        rows: [
          ["`--home`", "`~/t12/home`", "Override state home"],
          ["`--port`", "`8790`", "Bind HTTP listener"],
        ],
      },
    ]);
  });
});

describe("isSafeHref", () => {
  test("allows relative paths and http(s) URLs while rejecting script schemes", () => {
    assert.equal(isSafeHref("/docs/guides/quickstart/"), true);
    assert.equal(isSafeHref("https://example.com/docs"), true);
    assert.equal(isSafeHref("//evil.example.com"), false);
    assert.equal(isSafeHref("/\\evil.example.com"), false);
    assert.equal(isSafeHref("javascript:alert(1)"), false);
    assert.equal(isSafeHref("data:text/html,<script>"), false);
  });
});

describe("formatQuotePreview", () => {
  test("strips fenced code markers, inline backticks, bold wrappers, and links into single-line text", () => {
    const raw =
      "Start with **t12 ui** (`~/t12/home`) per [hosting](/docs/getting-started/hosting-ui):\n\n```sh\nfactory/bin/t12 ui\n```";
    assert.equal(
      formatQuotePreview(raw),
      "Start with t12 ui (~/t12/home) per hosting: factory/bin/t12 ui",
    );
  });
});

describe("docs-chat-prompts", () => {
  test("resolves page context labels and section starter prompts", () => {
    assert.equal(getPageContextLabel("/chat/"), null);
    assert.equal(getPageContextLabel("/"), null);
    assert.equal(getPageContextLabel("/docs/architecture/request-lifecycle/"), "Request lifecycle");
    assert.equal(getPageContextLabel("/docs/reference/llms-and-agents/"), "LLMs and agents");
    assert.equal(getStarterPrompts("/docs/reference/cli/").length, 3);
    assert.equal(getStarterPrompts(null).length, 3);
  });

  test("formats conversation transcripts as markdown with sources", () => {
    const md = buildTranscriptMarkdown([
      {
        id: "t1",
        question: "How do I start t12 ui?",
        reply: {
          status: "answered",
          answer: "Run `factory/bin/t12 ui`.",
          citations: [{ url: "/docs/reference/cli", heading: "CLI reference", quote: "t12 ui" }],
          model: "gemini-4-hydrogen",
          thinking: "medium",
          durationMs: 920,
        },
      },
    ]);
    assert.ok(md.includes("## How do I start t12 ui?"));
    assert.ok(md.includes("- [CLI reference](/docs/reference/cli)"));
  });
});
