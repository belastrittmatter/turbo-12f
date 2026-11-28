"use client";

import { CheckIcon, CopyIcon } from "lucide-react";
import Link from "next/link";
import { useEffect, useState, type ReactNode } from "react";
import { cn } from "@/lib/utils";

export type MarkdownBlock =
  | { kind: "code"; language: string; content: string }
  | { kind: "heading"; text: string }
  | { kind: "list"; ordered: boolean; items: string[] }
  | { kind: "table"; headers: string[]; rows: string[][] }
  | { kind: "blockquote"; lines: string[] }
  | { kind: "paragraph"; text: string };

const HEADING_RE = /^#{1,4}\s+(.+)$/;
const BULLET_RE = /^\s*[-*+]\s+(.+)$/;
const ORDERED_RE = /^\s*\d+[.)]\s+(.+)$/;
const BLOCKQUOTE_RE = /^\s*>\s?(.*)$/;
const TABLE_SEPARATOR_RE = /^\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)+\|?$/;
const INLINE_TOKEN_PATTERN =
  /(`[^`\n]+`|\*\*[^*\n]+\*\*|\*(?!\s)[^*\n]+(?<!\s)\*|\[[^\]\n]+\]\([^)\s\n]+\))/g;

function splitTableRow(line: string): string[] {
  const trimmed = line.trim();
  const withoutOuterPipes = trimmed.replace(/^\|/, "").replace(/\|$/, "");
  return withoutOuterPipes.split("|").map((cell) => cell.trim());
}

function isTableStart(lines: string[], index: number): boolean {
  if (index + 1 >= lines.length) {
    return false;
  }
  const header = lines[index].trim();
  const separator = lines[index + 1].trim();
  return header.includes("|") && TABLE_SEPARATOR_RE.test(separator);
}

function normalizeRow(cells: string[], columnCount: number): string[] {
  if (cells.length === columnCount) {
    return cells;
  }
  if (cells.length > columnCount) {
    return cells.slice(0, columnCount);
  }
  return [...cells, ...Array.from({ length: columnCount - cells.length }, () => "")];
}

function collectList(
  lines: string[],
  startIndex: number,
  pattern: RegExp,
): { items: string[]; nextIndex: number } {
  const items: string[] = [];
  let index = startIndex;
  while (index < lines.length) {
    const match = lines[index].match(pattern);
    if (!match) {
      break;
    }
    items.push(match[1]);
    index += 1;
  }
  return { items, nextIndex: index };
}

export function parseMarkdownBlocks(source: string): MarkdownBlock[] {
  const lines = source.replace(/\r\n/g, "\n").replace(/\r/g, "\n").split("\n");
  const blocks: MarkdownBlock[] = [];
  let index = 0;

  while (index < lines.length) {
    const line = lines[index];
    const trimmed = line.trim();

    if (trimmed.length === 0) {
      index += 1;
      continue;
    }

    if (trimmed.startsWith("```")) {
      const language = trimmed.slice(3).trim();
      const codeLines: string[] = [];
      index += 1;
      while (index < lines.length && !lines[index].trim().startsWith("```")) {
        codeLines.push(lines[index]);
        index += 1;
      }
      if (index < lines.length && lines[index].trim().startsWith("```")) {
        index += 1;
      }
      blocks.push({
        kind: "code",
        language,
        content: codeLines.join("\n"),
      });
      continue;
    }

    const headingMatch = trimmed.match(HEADING_RE);
    if (headingMatch) {
      blocks.push({ kind: "heading", text: headingMatch[1] });
      index += 1;
      continue;
    }

    if (isTableStart(lines, index)) {
      const headers = splitTableRow(line);
      const columnCount = headers.length;
      const rows: string[][] = [];
      index += 2;
      while (index < lines.length) {
        const rowLine = lines[index].trim();
        if (
          rowLine.length === 0 ||
          !rowLine.includes("|") ||
          rowLine.startsWith("```") ||
          HEADING_RE.test(rowLine) ||
          BLOCKQUOTE_RE.test(lines[index])
        ) {
          break;
        }
        rows.push(normalizeRow(splitTableRow(lines[index]), columnCount));
        index += 1;
      }
      blocks.push({ kind: "table", headers, rows });
      continue;
    }

    if (BLOCKQUOTE_RE.test(line)) {
      const quoteLines: string[] = [];
      while (index < lines.length) {
        const quoteMatch = lines[index].match(BLOCKQUOTE_RE);
        if (!quoteMatch) {
          break;
        }
        if (quoteMatch[1].trim().length > 0) {
          quoteLines.push(quoteMatch[1].trim());
        }
        index += 1;
      }
      if (quoteLines.length > 0) {
        blocks.push({ kind: "blockquote", lines: quoteLines });
      }
      continue;
    }

    if (BULLET_RE.test(line)) {
      const list = collectList(lines, index, BULLET_RE);
      blocks.push({ kind: "list", ordered: false, items: list.items });
      index = list.nextIndex;
      continue;
    }

    if (ORDERED_RE.test(line)) {
      const list = collectList(lines, index, ORDERED_RE);
      blocks.push({ kind: "list", ordered: true, items: list.items });
      index = list.nextIndex;
      continue;
    }

    const paragraphLines: string[] = [];
    while (index < lines.length) {
      const current = lines[index];
      const currentTrimmed = current.trim();
      if (
        currentTrimmed.length === 0 ||
        currentTrimmed.startsWith("```") ||
        HEADING_RE.test(currentTrimmed) ||
        isTableStart(lines, index) ||
        BLOCKQUOTE_RE.test(current) ||
        BULLET_RE.test(current) ||
        ORDERED_RE.test(current)
      ) {
        break;
      }
      paragraphLines.push(currentTrimmed);
      index += 1;
    }
    blocks.push({ kind: "paragraph", text: paragraphLines.join(" ") });
  }

  return blocks;
}

export function isSafeHref(href: string): boolean {
  if (href.startsWith("/") && !href.startsWith("//") && !href.includes("\\")) {
    return true;
  }
  try {
    const parsed = new URL(href);
    return parsed.protocol === "https:" || parsed.protocol === "http:";
  } catch {
    return false;
  }
}

export function formatQuotePreview(raw: string): string {
  return raw
    .replace(/\r\n/g, "\n")
    .replace(/\r/g, "\n")
    .replace(/^```[^\n]*$/gm, "")
    .replace(/```/g, "")
    .replace(/\[([^\]\n]+)\]\([^)\s\n]+\)/g, "$1")
    .replace(/`([^`\n]+)`/g, "$1")
    .replace(/`+/g, "")
    .replace(/\*\*([^*\n]+)\*\*/g, "$1")
    .replace(/__([^_\n]+)__/g, "$1")
    .replace(/\s+/g, " ")
    .trim();
}

function renderInline(text: string, onNavigate?: () => void): ReactNode[] {
  const nodes: ReactNode[] = [];
  let lastIndex = 0;
  let tokenKey = 0;

  for (const match of text.matchAll(INLINE_TOKEN_PATTERN)) {
    const start = match.index ?? 0;
    if (start > lastIndex) {
      nodes.push(text.slice(lastIndex, start));
    }

    const token = match[0];
    if (token.startsWith("`") && token.endsWith("`")) {
      nodes.push(
        <code
          key={`code-${tokenKey}`}
          className="rounded border border-border bg-muted px-1 py-0.5 font-mono text-[0.82em] text-foreground [overflow-wrap:anywhere]"
        >
          {token.slice(1, -1)}
        </code>,
      );
    } else if (token.startsWith("**") && token.endsWith("**")) {
      nodes.push(
        <strong key={`bold-${tokenKey}`} className="font-semibold text-foreground">
          {renderInline(token.slice(2, -2), onNavigate)}
        </strong>,
      );
    } else if (token.startsWith("*") && token.endsWith("*")) {
      nodes.push(
        <em key={`italic-${tokenKey}`} className="italic">
          {renderInline(token.slice(1, -1), onNavigate)}
        </em>,
      );
    } else {
      const linkMatch = token.match(/^\[([^\]\n]+)\]\(([^)\s\n]+)\)$/);
      if (linkMatch && isSafeHref(linkMatch[2])) {
        const label = linkMatch[1];
        const href = linkMatch[2];
        if (href.startsWith("/")) {
          nodes.push(
            <Link
              key={`link-${tokenKey}`}
              href={href}
              onClick={onNavigate}
              className="font-medium text-primary underline underline-offset-4 hover:opacity-80"
            >
              {label}
            </Link>,
          );
        } else {
          nodes.push(
            <a
              key={`link-${tokenKey}`}
              href={href}
              target="_blank"
              rel="noreferrer noopener"
              className="font-medium text-primary underline underline-offset-4 hover:opacity-80"
            >
              {label}
            </a>,
          );
        }
      } else {
        nodes.push(token);
      }
    }

    tokenKey += 1;
    lastIndex = start + token.length;
  }

  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex));
  }

  return nodes;
}

function CodeBlock({ language, content }: { language: string; content: string }) {
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!copied) {
      return;
    }
    const timer = window.setTimeout(() => setCopied(false), 2000);
    return () => window.clearTimeout(timer);
  }, [copied]);

  const handleCopy = async () => {
    if (typeof window === "undefined") {
      return;
    }
    try {
      await navigator.clipboard.writeText(content);
      setCopied(true);
    } catch {
      return;
    }
  };

  return (
    <div className="min-w-0 overflow-hidden rounded-xl border border-border bg-muted/60">
      <div className="flex items-center justify-between gap-2 border-b border-border bg-muted px-3 py-1.5">
        <span className="font-mono text-[0.6875rem] uppercase tracking-[0.06em] text-muted-foreground">
          {language || "text"}
        </span>
        <button
          type="button"
          onClick={handleCopy}
          aria-label="Copy code"
          className="inline-flex cursor-pointer items-center gap-1 rounded-md px-1.5 py-0.5 text-[0.6875rem] font-medium text-muted-foreground transition-colors hover:bg-background hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
        >
          {copied ? (
            <>
              <CheckIcon className="size-3 text-emerald-600 dark:text-emerald-400" aria-hidden />
              <span>Copied</span>
            </>
          ) : (
            <>
              <CopyIcon className="size-3" aria-hidden />
              <span>Copy</span>
            </>
          )}
        </button>
      </div>
      <pre className="max-w-full overflow-x-auto p-3 font-mono text-xs leading-relaxed text-foreground">
        <code>{content}</code>
      </pre>
    </div>
  );
}

export interface DocsChatMarkdownProps {
  content: string;
  className?: string;
  onNavigate?: () => void;
}

export function DocsChatMarkdown({ content, className, onNavigate }: DocsChatMarkdownProps) {
  const blocks = parseMarkdownBlocks(content);

  return (
    <div className={cn("min-w-0 space-y-2.5 text-sm leading-relaxed wrap-break-word", className)}>
      {blocks.map((block, index) => {
        switch (block.kind) {
          case "code":
            return (
              <CodeBlock
                key={`block-${index}`}
                language={block.language}
                content={block.content}
              />
            );
          case "heading":
            return (
              <p key={`block-${index}`} className="pt-1 text-sm font-semibold text-foreground">
                {renderInline(block.text, onNavigate)}
              </p>
            );
          case "table":
            return (
              <div
                key={`block-${index}`}
                className="min-w-0 overflow-x-auto rounded-xl border border-border bg-background [&_td_code]:whitespace-nowrap [&_th_code]:whitespace-nowrap"
              >
                <table className="w-full border-collapse text-left text-xs tabular-nums">
                  <thead className="border-b border-border bg-muted/60 text-foreground">
                    <tr>
                      {block.headers.map((header, headerIndex) => (
                        <th key={`th-${headerIndex}`} className="px-3 py-2 font-semibold">
                          {renderInline(header, onNavigate)}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-border/70">
                    {block.rows.map((row, rowIndex) => (
                      <tr key={`tr-${rowIndex}`} className="align-top">
                        {row.map((cell, cellIndex) => (
                          <td key={`td-${cellIndex}`} className="px-3 py-2 text-muted-foreground">
                            {renderInline(cell, onNavigate)}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            );
          case "blockquote":
            return (
              <blockquote
                key={`block-${index}`}
                className="space-y-1 rounded-lg border border-border bg-muted/40 px-3 py-2 text-xs leading-relaxed text-muted-foreground"
              >
                {block.lines.map((line, quoteIndex) => (
                  <p key={`q-${quoteIndex}`} className="min-w-0 wrap-break-word">
                    {renderInline(line, onNavigate)}
                  </p>
                ))}
              </blockquote>
            );
          case "list": {
            const ListTag = block.ordered ? "ol" : "ul";
            return (
              <ListTag
                key={`block-${index}`}
                className={cn("space-y-1 pl-5", block.ordered ? "list-decimal" : "list-disc")}
              >
                {block.items.map((item, itemIndex) => (
                  <li key={`item-${itemIndex}`} className="min-w-0 wrap-break-word">
                    {renderInline(item, onNavigate)}
                  </li>
                ))}
              </ListTag>
            );
          }
          case "paragraph":
            return (
              <p key={`block-${index}`} className="min-w-0 wrap-break-word">
                {renderInline(block.text, onNavigate)}
              </p>
            );
          default: {
            const _exhaustive: never = block;
            return _exhaustive;
          }
        }
      })}
    </div>
  );
}
