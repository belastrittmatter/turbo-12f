import Link from 'next/link';
import { TURBO_MARK_OUTLINE_PATH, TurboMark } from '@/components/turbo-mark';

const DOCS_LINKS = [
  { label: 'Introduction', href: '/', external: false },
  { label: 'How it works', href: '/docs/getting-started/how-it-works', external: false },
  { label: 'Fundamentals', href: '/docs/fundamentals/pipeline', external: false },
  { label: 'Architecture', href: '/docs/architecture/overview', external: false },
  { label: 'CLI Reference', href: '/docs/reference/cli', external: false },
  { label: 'Development', href: '/docs/development/contributing', external: false },
] as const;

const PLATFORM_LINKS = [
  { label: 'Factory App', href: 'https://www.cone-orgs.ggff.net', external: true },
  { label: 'Staging Sandbox', href: 'https://staging.cone-orgs.ggff.net', external: true },
  { label: 'Ask AI', href: '/chat', external: false },
  { label: 'Cloud Hosting', href: '/docs/getting-started/hosting-ui', external: false },
  { label: 'Teams & Access', href: '/docs/architecture/ui-and-access', external: false },
] as const;

const RESOURCE_LINKS = [
  { label: 'GitHub', href: 'https://github.com/huyhuyhuy8s/turbo-12f', external: true },
  { label: 'llms.txt', href: '/llms.txt', external: true },
  { label: 'llms-full.txt', href: '/llms-full.txt', external: true },
  { label: 'AGENTS.md', href: '/agents.md', external: true },
  { label: 'Troubleshooting', href: '/docs/development/troubleshooting', external: false },
] as const;

function FooterLink({
  href,
  label,
  external,
}: {
  href: string;
  label: string;
  external: boolean;
}) {
  const cls =
    'text-[13px] leading-6 text-[#C2C2C2] transition-colors hover:text-[#FF96FF]';
  if (external) {
    return (
      <a
        href={href}
        target={href.startsWith('http') ? '_blank' : undefined}
        rel={href.startsWith('http') ? 'noreferrer' : undefined}
        className={cls}
      >
        {label}
      </a>
    );
  }
  return (
    <Link href={href} className={cls}>
      {label}
    </Link>
  );
}

export function DocsFooter() {
  return (
    <footer className="relative z-30 border-t border-[#543554] bg-[#0C0C0C] text-[#C2C2C2]">
      <div className="mx-auto flex w-full max-w-6xl flex-col gap-12 px-6 pt-14 pb-10 sm:px-10">
        <div className="flex flex-col justify-between gap-10 md:flex-row">
          <div className="shrink-0">
            <Link
              href="/"
              aria-label="turbo-12f home"
              className="inline-flex items-center gap-2.5 text-[#FF96FF] transition-opacity hover:opacity-85"
            >
              <TurboMark className="h-5 w-10 text-[#FF96FF]" />
            </Link>
          </div>

          <div className="grid grid-cols-2 gap-10 sm:grid-cols-3 sm:gap-16 md:gap-20">
            <div className="flex flex-col gap-3">
              <p className="font-mono text-[11px] font-medium tracking-[0.14em] text-[#FFFFFF] uppercase">
                Docs
              </p>
              <ul className="flex flex-col gap-1">
                {DOCS_LINKS.map((item) => (
                  <li key={item.href}>
                    <FooterLink {...item} />
                  </li>
                ))}
              </ul>
            </div>

            <div className="flex flex-col gap-3">
              <p className="font-mono text-[11px] font-medium tracking-[0.14em] text-[#FFFFFF] uppercase">
                Platform
              </p>
              <ul className="flex flex-col gap-1">
                {PLATFORM_LINKS.map((item) => (
                  <li key={item.href}>
                    <FooterLink {...item} />
                  </li>
                ))}
              </ul>
            </div>

            <div className="flex flex-col gap-3">
              <p className="font-mono text-[11px] font-medium tracking-[0.14em] text-[#FFFFFF] uppercase">
                Resources
              </p>
              <ul className="flex flex-col gap-1">
                {RESOURCE_LINKS.map((item) => (
                  <li key={item.href}>
                    <FooterLink {...item} />
                  </li>
                ))}
              </ul>
            </div>
          </div>
        </div>

        <div className="select-none overflow-hidden py-2" aria-hidden="true">
          <svg
            viewBox="0 0 1200 190"
            className="h-auto w-full"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
          >
            <text
              x="560"
              y="152"
              textAnchor="middle"
              fill="none"
              stroke="rgba(255,150,255,0.16)"
              strokeWidth="1.25"
              fontFamily="var(--font-geist-sans), ui-sans-serif, system-ui, sans-serif"
              fontSize="162"
              fontWeight="600"
              letterSpacing="-0.035em"
            >
              turbo-12f
            </text>
            <g
              transform="translate(914 16) scale(0.38)"
              stroke="rgba(255,150,255,0.28)"
              strokeWidth="3.2"
              strokeLinejoin="round"
            >
              <path d={TURBO_MARK_OUTLINE_PATH} />
            </g>
          </svg>
        </div>

        <div className="flex flex-col items-start justify-between gap-4 border-t border-[#543554]/60 pt-6 text-xs text-[#C2C2C2]/75 sm:flex-row sm:items-center">
          <div className="leading-relaxed">
            <p className="text-[#FFFFFF]">CONE Orgs</p>
            <p>Cloud &amp; Local Software Factory</p>
          </div>

          <p className="text-[#C2C2C2]">© 2026 turbo-12f</p>

          <div className="flex items-center gap-5">
            <Link href="/docs" className="transition-colors hover:text-[#FF96FF]">
              Docs
            </Link>
            <Link href="/chat" className="transition-colors hover:text-[#FF96FF]">
              Ask AI
            </Link>
            <a
              href="https://github.com/huyhuyhuy8s/turbo-12f"
              target="_blank"
              rel="noreferrer"
              className="transition-colors hover:text-[#FF96FF]"
            >
              GitHub
            </a>
          </div>
        </div>
      </div>
      <div className="h-2.5 w-full bg-[#543554]" aria-hidden="true" />
    </footer>
  );
}
