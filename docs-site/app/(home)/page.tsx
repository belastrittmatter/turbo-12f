import { ArrowRight, BookOpen, Compass, Layers, ShieldCheck, Terminal, Wrench } from 'lucide-react';
import Link from 'next/link';

const pipelineSteps = [
  {
    name: 'ask',
    summary: 'Capture six must-haves and lock an OpenSpec change.',
    href: '/docs/architecture/context-and-specs',
  },
  {
    name: 'confirm',
    summary: 'Bootstrap the repo and run the DevOps project gate.',
    href: '/docs/getting-started/first-request',
  },
  {
    name: 'run',
    summary: 'Drive parallel caged lanes across build, QC, and review.',
    href: '/docs/architecture/request-lifecycle',
  },
  {
    name: 'release',
    summary: 'Run release checks, collect sign-offs, and merge to main.',
    href: '/docs/architecture/release-and-sre',
  },
  {
    name: 'sre',
    summary: 'Probe the deployed URL, triage defects, or roll back.',
    href: '/docs/architecture/release-and-sre',
  },
];

const sections = [
  {
    title: 'Getting started',
    description: 'Learn how the factory works, install the toolchain, and build your first product.',
    href: '/docs/getting-started/how-it-works',
    icon: BookOpen,
  },
  {
    title: 'Factory fundamentals',
    description: 'Understand the 4-stage pipeline, deterministic gates, autonomy modes, and human sign-off.',
    href: '/docs/fundamentals/pipeline',
    icon: ShieldCheck,
  },
  {
    title: 'Architecture',
    description: 'Inspect the 6-layer Go stack, 13 role packages and Observer, hash-chained records, and cages.',
    href: '/docs/architecture/overview',
    icon: Layers,
  },
  {
    title: 'Reference',
    description: 'Look up every binary, CLI flag, config key, state-home path, and HTTP route.',
    href: '/docs/reference/cli',
    icon: Terminal,
  },
  {
    title: 'Development',
    description: 'Build safely, run unit and mutation suites, extend roles, and fix host issues.',
    href: '/docs/development/contributing',
    icon: Wrench,
  },
];

export default function HomePage() {
  return (
    <main className="mx-auto flex w-full max-w-6xl flex-1 flex-col gap-16 px-6 py-14 sm:py-20">
      <section className="flex flex-col gap-6 border-b border-fd-border pb-14">
        <div className="inline-flex w-fit items-center gap-2 rounded-full border border-fd-border bg-fd-card px-3 py-1 font-mono text-xs text-fd-muted-foreground">
          <Compass className="h-3.5 w-3.5 text-fd-primary" />
          <span>turbo-12f · Go stdlib core · 13 role packages and Observer</span>
        </div>

        <h1 className="max-w-3xl font-serif text-4xl tracking-tight text-fd-foreground sm:text-6xl">
          From a plain product request to a verified release on main.
        </h1>

        <p className="max-w-2xl text-base leading-relaxed text-fd-muted-foreground sm:text-lg">
          Turn plain-English product requests into tested, reviewed pull requests and verified
          releases on main. Explore guides for operators, conceptual fundamentals, and Go internals.
        </p>

        <div className="flex flex-wrap items-center gap-3 pt-1">
          <Link
            href="/docs"
            className="inline-flex items-center gap-2 rounded-lg bg-fd-primary px-4 py-2.5 text-sm font-medium text-fd-primary-foreground transition-opacity hover:opacity-90"
          >
            <span>Read the docs</span>
            <ArrowRight className="h-4 w-4" />
          </Link>
          <Link
            href="/docs/getting-started/first-request"
            className="inline-flex items-center gap-2 rounded-lg border border-fd-border bg-fd-card px-4 py-2.5 text-sm font-medium text-fd-foreground transition-colors hover:bg-fd-accent"
          >
            <span>Build your first product</span>
          </Link>
          <Link
            href="/chat"
            className="inline-flex items-center gap-2 rounded-lg border border-fd-border bg-fd-background px-4 py-2.5 text-sm font-medium text-fd-foreground transition-colors hover:bg-fd-accent"
          >
            <span>Ask AI assistant</span>
          </Link>
        </div>

        <div className="mt-2 grid gap-3 sm:grid-cols-2">
          <div className="rounded-lg border border-fd-border bg-fd-card px-4 py-3">
            <p className="font-mono text-[11px] uppercase tracking-[0.14em] text-fd-muted-foreground">
              Install toolchain and cages
            </p>
            <pre className="mt-1.5 overflow-x-auto font-mono text-xs text-fd-foreground sm:text-sm">
              <code>factory/scripts/setup.sh</code>
            </pre>
          </div>
          <div className="rounded-lg border border-fd-border bg-fd-card px-4 py-3">
            <p className="font-mono text-[11px] uppercase tracking-[0.14em] text-fd-muted-foreground">
              Launch local app
            </p>
            <pre className="mt-1.5 overflow-x-auto font-mono text-xs text-fd-foreground sm:text-sm">
              <code>factory/bin/t12 ui</code>
            </pre>
          </div>
        </div>
      </section>

      <section className="flex flex-col gap-4">
        <div className="flex items-baseline justify-between gap-4">
          <h2 className="text-lg font-semibold tracking-tight text-fd-foreground">
            Request pipeline
          </h2>
          <Link
            href="/docs/architecture/request-lifecycle"
            className="font-mono text-xs text-fd-primary hover:underline"
          >
            Lifecycle details
          </Link>
        </div>
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
          {pipelineSteps.map((step, index) => (
            <Link
              key={step.name}
              href={step.href}
              className="group flex flex-col justify-between gap-2 rounded-xl border border-fd-border bg-fd-card p-4 transition-colors hover:border-fd-primary/60 hover:bg-fd-accent/40"
            >
              <div>
                <p className="font-mono text-[11px] text-fd-muted-foreground">
                  0{index + 1}
                </p>
                <p className="mt-1 font-mono text-sm font-semibold text-fd-foreground group-hover:text-fd-primary">
                  t12 {step.name}
                </p>
              </div>
              <p className="text-xs leading-relaxed text-fd-muted-foreground">
                {step.summary}
              </p>
            </Link>
          ))}
        </div>
      </section>

      <section className="flex flex-col gap-4">
        <h2 className="text-lg font-semibold tracking-tight text-fd-foreground">
          Documentation map
        </h2>
        <div className="grid gap-4 sm:grid-cols-2">
          {sections.map((section) => {
            const Icon = section.icon;
            return (
              <Link
                key={section.title}
                href={section.href}
                className="group flex items-start gap-4 rounded-xl border border-fd-border bg-fd-card p-5 transition-colors hover:border-fd-primary/60 hover:bg-fd-accent/40"
              >
                <div className="rounded-lg border border-fd-border bg-fd-background p-2.5 text-fd-primary">
                  <Icon className="h-4 w-4" />
                </div>
                <div className="flex flex-col gap-1">
                  <span className="font-medium text-fd-foreground group-hover:text-fd-primary">
                    {section.title}
                  </span>
                  <span className="text-sm leading-relaxed text-fd-muted-foreground">
                    {section.description}
                  </span>
                </div>
              </Link>
            );
          })}
        </div>
      </section>
    </main>
  );
}
