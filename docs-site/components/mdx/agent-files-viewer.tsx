'use client';

import {
  CheckIcon,
  CopyIcon,
  DownloadIcon,
  ExternalLinkIcon,
  FileCodeIcon,
  WrapTextIcon,
} from 'lucide-react';
import { useEffect, useState } from 'react';
import type { AgentFilePayload } from '@/lib/agent-files';
import { cn } from '@/lib/utils';

export function AgentFilesViewer({ files }: { readonly files: readonly AgentFilePayload[] }) {
  const [selectedId, setSelectedId] = useState<AgentFilePayload['id']>(
    files[0]?.id ?? 'llms-txt',
  );
  const [copied, setCopied] = useState(false);
  const [wrapLines, setWrapLines] = useState(false);

  const active = files.find((file) => file.id === selectedId) ?? files[0];

  useEffect(() => {
    if (!copied) {
      return;
    }
    const timer = window.setTimeout(() => setCopied(false), 2000);
    return () => window.clearTimeout(timer);
  }, [copied]);

  if (!active) {
    return null;
  }

  const handleCopy = async () => {
    if (typeof window === 'undefined') {
      return;
    }
    try {
      await navigator.clipboard.writeText(active.content);
      setCopied(true);
    } catch {
      return;
    }
  };

  const handleDownload = () => {
    if (typeof window === 'undefined') {
      return;
    }
    const blob = new Blob([active.content], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement('a');
    anchor.href = url;
    anchor.download = active.filename;
    anchor.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div className="not-prose my-6 overflow-hidden rounded-xl border border-fd-border bg-fd-card">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-fd-border px-4 py-3">
        <div className="flex items-center gap-1 rounded-lg border border-fd-border bg-fd-background p-0.5">
          {files.map((file) => {
            const isSelected = file.id === active.id;
            return (
              <button
                key={file.id}
                type="button"
                onClick={() => {
                  setSelectedId(file.id);
                  setCopied(false);
                }}
                className={cn(
                  'inline-flex cursor-pointer items-center gap-1.5 rounded-md px-3 py-1 font-mono text-xs transition-colors',
                  isSelected
                    ? 'bg-fd-accent font-semibold text-fd-foreground'
                    : 'text-fd-muted-foreground hover:text-fd-foreground',
                )}
              >
                <FileCodeIcon className="size-3.5 shrink-0" aria-hidden />
                <span>{file.filename}</span>
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={() => setWrapLines((previous) => !previous)}
            aria-pressed={wrapLines}
            className={cn(
              'inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-fd-border px-2.5 py-1 text-xs font-medium transition-colors',
              wrapLines
                ? 'bg-fd-accent text-fd-foreground'
                : 'bg-fd-background text-fd-muted-foreground hover:text-fd-foreground',
            )}
          >
            <WrapTextIcon className="size-3.5" aria-hidden />
            <span>Wrap</span>
          </button>
          <button
            type="button"
            onClick={handleCopy}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-fd-border bg-fd-background px-2.5 py-1 text-xs font-medium text-fd-foreground transition-colors hover:bg-fd-accent"
          >
            {copied ? (
              <>
                <CheckIcon className="size-3.5 text-emerald-600 dark:text-emerald-400" aria-hidden />
                <span>Copied</span>
              </>
            ) : (
              <>
                <CopyIcon className="size-3.5" aria-hidden />
                <span>Copy</span>
              </>
            )}
          </button>
          <button
            type="button"
            onClick={handleDownload}
            className="inline-flex cursor-pointer items-center gap-1.5 rounded-md border border-fd-border bg-fd-background px-2.5 py-1 text-xs font-medium text-fd-foreground transition-colors hover:bg-fd-accent"
          >
            <DownloadIcon className="size-3.5" aria-hidden />
            <span>Download</span>
          </button>
          <a
            href={active.rawUrl}
            target="_blank"
            rel="noreferrer noopener"
            className="inline-flex items-center gap-1.5 rounded-md bg-fd-primary px-2.5 py-1 text-xs font-medium text-fd-primary-foreground transition-opacity hover:opacity-90"
          >
            <span>Open raw</span>
            <ExternalLinkIcon className="size-3" aria-hidden />
          </a>
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-fd-border bg-fd-muted/60 px-4 py-2 text-xs text-fd-muted-foreground">
        <span>{active.description}</span>
        <span className="font-mono text-[0.6875rem] tabular-nums">
          {active.repoPath} · {active.lines} lines · ~{active.estimatedTokens.toLocaleString()} tokens
        </span>
      </div>

      <pre
        className={cn(
          'max-h-[30rem] overflow-auto bg-fd-background p-4 font-mono text-xs leading-relaxed text-fd-foreground',
          wrapLines ? 'whitespace-pre-wrap break-words' : 'whitespace-pre',
        )}
      >
        <code>{active.content}</code>
      </pre>
    </div>
  );
}
