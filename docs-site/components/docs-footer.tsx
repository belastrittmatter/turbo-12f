import Link from 'next/link';
import { TURBO_MARK_PATH, TurboMark } from '@/components/turbo-mark';

const DOCS_LINKS = [
  { label: 'Introduction', href: '/', external: false },
  { label: 'How it works', href: '/docs/getting-started/how-it-works', external: false },
  { label: 'Fundamentals', href: '/docs/fundamentals/pipeline', external: false },
  { label: 'Architecture', href: '/docs/architecture/overview', external: false },
  { label: 'CLI Reference', href: '/docs/reference/cli', external: false },
  { label: 'Development', href: '/docs/development/contributing', external: false },
] as const;

const PLATFORM_LINKS = [
  { label: 'Factory App', href: 'https://app.turbo-12f.ggff.net', external: true },
  { label: 'Staging Sandbox', href: 'https://staging.turbo-12f.ggff.net', external: true },
  { label: 'Ask AI', href: '/chat', external: false },
  { label: 'Cloud Hosting', href: '/docs/getting-started/hosting-ui', external: false },
  { label: 'Teams & Access', href: '/docs/architecture/ui-and-access', external: false },
] as const;

const RESOURCE_LINKS = [
  { label: 'GitHub', href: 'https://github.com/cone-labs/turbo-12f', external: true },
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
    'text-[15px] leading-7 text-[#C2C2C2] transition-colors hover:text-[#FF96FF]';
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
      <div className="mx-auto flex w-full max-w-[80rem] flex-col gap-12 px-5 pt-14 pb-24 md:px-8">
        <div className="flex flex-col justify-between gap-10 md:flex-row">
          <div className="shrink-0">
            <Link
              href="/"
              aria-label="turbo-12f home"
              className="inline-flex items-center gap-2.5 text-[#FF96FF] transition-opacity hover:opacity-85"
            >
              <TurboMark className="h-8 w-16 text-[#FF96FF]" />
            </Link>
          </div>

          <div className="grid grid-cols-2 gap-x-10 gap-y-10 sm:grid-cols-3 sm:gap-x-16 md:gap-x-20">
            <div className="flex flex-col gap-4">
              <p className="text-[15px] font-semibold text-[#FFFFFF]">
                Docs
              </p>
              <ul className="flex flex-col gap-1.5">
                {DOCS_LINKS.map((item) => (
                  <li key={item.href}>
                    <FooterLink {...item} />
                  </li>
                ))}
              </ul>
            </div>

            <div className="flex flex-col gap-4">
              <p className="text-[15px] font-semibold text-[#FFFFFF]">
                Platform
              </p>
              <ul className="flex flex-col gap-1.5">
                {PLATFORM_LINKS.map((item) => (
                  <li key={item.href}>
                    <FooterLink {...item} />
                  </li>
                ))}
              </ul>
            </div>

            <div className="flex flex-col gap-4">
              <p className="text-[15px] font-semibold text-[#FFFFFF]">
                Resources
              </p>
              <ul className="flex flex-col gap-1.5">
                {RESOURCE_LINKS.map((item) => (
                  <li key={item.href}>
                    <FooterLink {...item} />
                  </li>
                ))}
              </ul>
            </div>
          </div>
        </div>

        <div className="select-none" style={{ containerType: 'inline-size' }} aria-hidden="true">
          <div className="flex items-start gap-[0.07em]" style={{ fontSize: '21.2cqw' }}>
            <p
              className="whitespace-nowrap font-semibold leading-[0.85] tracking-[-0.05em] text-[#0C0C0C]"
              style={{ WebkitTextStroke: '3px #543554', paintOrder: 'stroke fill' }}
            >
              turbo-12f
            </p>
            <svg viewBox="0 0 240 120" className="mt-[0.06em] h-[0.3em] w-[0.6em] shrink-0" fill="none">
              <path
                d={TURBO_MARK_PATH}
                stroke="#543554"
                strokeWidth="1.5"
                strokeLinejoin="round"
                vectorEffect="non-scaling-stroke"
              />
            </svg>
          </div>
        </div>

        <div className="grid items-end gap-4 border-t border-[#543554]/60 pt-6 text-sm text-[#C2C2C2]/75 sm:grid-cols-3">
          <div className="leading-relaxed">
            <p className="text-[#FFFFFF]">CONE Orgs</p>
            <p>Cloud Software Factory</p>
          </div>

          <p className="text-[#C2C2C2] sm:justify-self-center">© 2026 turbo-12f</p>

          <div className="flex items-center gap-5 sm:justify-self-end">
            <Link href="/docs" className="transition-colors hover:text-[#FF96FF]">
              Docs
            </Link>
            <Link href="/chat" className="transition-colors hover:text-[#FF96FF]">
              Ask AI
            </Link>
            <a
              href="https://github.com/cone-labs/turbo-12f"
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
