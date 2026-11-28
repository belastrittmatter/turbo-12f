import type { ReactNode } from 'react';

const statusConfig = {
  pass: {
    label: 'READY',
    dotColor: 'var(--diagram-success)',
  },
  wait: {
    label: 'WAITING',
    dotColor: 'var(--diagram-warning)',
  },
  info: {
    label: 'CHECKPOINT',
    dotColor: 'var(--diagram-primary)',
  },
} as const;

export function Checkpoint({
  title,
  status = 'info',
  children,
}: {
  title: string;
  status?: 'pass' | 'wait' | 'info';
  children: ReactNode;
}) {
  const cfg = statusConfig[status];
  return (
    <div className="not-prose my-4 rounded-xl border border-fd-border bg-fd-card p-4">
      <div className="flex items-center gap-2">
        <span
          aria-hidden="true"
          className="inline-block h-2 w-2 rounded-full"
          style={{ backgroundColor: cfg.dotColor }}
        />
        <span className="font-mono text-[11px] font-semibold uppercase tracking-[0.12em] text-fd-muted-foreground">
          {cfg.label}
        </span>
      </div>
      <p className="m-0 mt-1.5 text-sm font-semibold text-fd-foreground">{title}</p>
      <div className="mt-1 text-sm leading-relaxed text-fd-muted-foreground [&>p]:my-1.5 [&>pre]:my-2 [&>ul]:my-1.5 [&>ul]:list-disc [&>ul]:space-y-1 [&>ul]:pl-4">
        {children}
      </div>
    </div>
  );
}
