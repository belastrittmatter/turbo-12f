import type { ReactNode } from 'react';

const colClasses = {
  3: 'lg:grid-cols-3',
  4: 'lg:grid-cols-4',
  5: 'lg:grid-cols-5',
} as const;

export function StageStrip({
  cols = 4,
  children,
}: {
  cols?: 3 | 4 | 5;
  children: ReactNode;
}) {
  return (
    <div className={`not-prose my-6 grid gap-3 sm:grid-cols-2 ${colClasses[cols]}`}>
      {children}
    </div>
  );
}

export function StageItem({
  step,
  title,
  badge,
  children,
}: {
  step: string;
  title: string;
  badge?: string;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-1.5 rounded-xl border border-fd-border bg-fd-card p-4">
      <div className="flex items-center justify-between gap-2">
        <span className="font-mono text-[11px] font-semibold uppercase tracking-[0.12em] text-fd-primary">
          {step}
        </span>
        {badge ? (
          <span className="rounded-md border border-fd-border bg-fd-secondary px-1.5 py-0.5 font-mono text-[10px] text-fd-muted-foreground">
            {badge}
          </span>
        ) : null}
      </div>
      <p className="m-0 text-sm font-semibold text-fd-foreground">{title}</p>
      <div className="text-sm leading-relaxed text-fd-muted-foreground [&>p]:m-0">{children}</div>
    </div>
  );
}
