import type { ReactNode } from 'react';

export function CompareGrid({ children }: { children: ReactNode }) {
  return <div className="not-prose my-6 grid gap-4 md:grid-cols-2">{children}</div>;
}

export function CompareCard({
  title,
  subtitle,
  tone = 'muted',
  children,
}: {
  title: string;
  subtitle?: string;
  tone?: 'muted' | 'primary';
  children: ReactNode;
}) {
  const toneClass =
    tone === 'primary'
      ? 'border-fd-primary/40 bg-fd-accent/30'
      : 'border-fd-border bg-fd-card';

  return (
    <div className={`flex flex-col gap-2 rounded-xl border p-5 ${toneClass}`}>
      <div className="border-b border-fd-border pb-2.5">
        <p className="m-0 text-sm font-semibold text-fd-foreground">{title}</p>
        {subtitle ? (
          <p className="m-0 mt-0.5 text-xs text-fd-muted-foreground">{subtitle}</p>
        ) : null}
      </div>
      <div className="text-sm leading-relaxed text-fd-muted-foreground [&>p]:my-2 [&>ul]:my-2 [&>ul]:list-disc [&>ul]:space-y-1.5 [&>ul]:pl-4 [&_strong]:text-fd-foreground">
        {children}
      </div>
    </div>
  );
}
