import type { ReactNode } from 'react';

export function Takeaway({
  label = 'Key takeaway',
  title,
  children,
}: {
  label?: string;
  title?: string;
  children: ReactNode;
}) {
  return (
    <div className="not-prose my-6 rounded-xl border border-fd-primary/30 bg-fd-accent/35 px-5 py-4">
      <p className="m-0 font-mono text-[11px] font-semibold uppercase tracking-[0.12em] text-fd-primary">
        {label}
      </p>
      {title ? <p className="m-0 mt-1 text-sm font-semibold text-fd-foreground">{title}</p> : null}
      <div className="mt-1.5 text-sm leading-relaxed text-fd-foreground [&>p]:m-0 [&_strong]:font-semibold">
        {children}
      </div>
    </div>
  );
}
