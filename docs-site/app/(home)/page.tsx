import {
  ArrowRight,
  ArrowUpRight,
  BookOpen,
  Bot,
  Compass,
  GitBranch,
  Layers,
  MessageSquare,
  ShieldCheck,
  Terminal,
  Users,
  Wrench,
} from 'lucide-react';
import Link from 'next/link';

const platformHighlights = [
  {
    title: 'Vercel-style Teams & access',
    description:
      'Organize work as Team -> Projects -> Conversations with inherited team roles, per-project overrides, and multi-role operator scoreboards.',
    href: '/docs/architecture/ui-and-access',
    icon: Users,
  },
  {
    title: 'GitHub SSoT & Sprint checkpoints',
    description:
      'Store specs, Kanban milestones, per-lane pull requests, and state history in GitHub with incremental Sprint verification before shipping.',
    href: '/docs/getting-started/hosting-ui',
    icon: GitBranch,
  },
  {
    title: 'Frictionless intake & mockups',
    description:
      'Guide users one question at a time with jargon guardrails and approve an early clickable mockup before implementation lanes start.',
    href: '/docs/architecture/context-and-specs',
    icon: MessageSquare,
  },
  {
    title: 'Async human-in-the-loop & staging',
    description:
      'Escalate ambiguities via need-decision GitHub issues that auto-resume on reply, tested inside an isolated staging sandbox.',
    href: '/docs/fundamentals/autonomy-and-people',
    icon: ShieldCheck,
  },
];

const pipelineSteps = [
  {
    name: 'ask',
    summary: 'Clarify one question at a time, lock six must-haves, and preview a clickable mockup.',
    href: '/docs/architecture/context-and-specs',
  },
  {
    name: 'confirm',
    summary: 'Bootstrap the GitHub project repo, sync Kanban issues, and pass the DevOps gate.',
    href: '/docs/getting-started/first-request',
  },
  {
    name: 'run',
    summary: 'Execute Sprint checkpoints across parallel caged lanes with per-lane PRs and cost tracking.',
    href: '/docs/architecture/request-lifecycle',
  },
  {
    name: 'release',
    summary: 'Verify project-level deliverables, review conversation snapshots, and sign off to main.',
    href: '/docs/architecture/release-and-sre',
  },
  {
    name: 'sre',
    summary: 'Probe deployed URLs, triage production regressions, or roll back safely.',
    href: '/docs/architecture/release-and-sre',
  },
];

const sections = [
  {
    title: 'Getting started',
    description: 'Set up the cloud factory or local toolchain and run your first project end to end.',
    href: '/docs/getting-started/how-it-works',
    icon: BookOpen,
  },
  {
    title: 'Factory fundamentals',
    description: 'Understand the 4-stage pipeline, deterministic gates, autonomy modes, and human roles.',
    href: '/docs/fundamentals/pipeline',
    icon: ShieldCheck,
  },
  {
    title: 'Architecture',
    description: 'Inspect the Go stdlib stack, 13 role packages, Observer, hash-chained logs, and cages.',
    href: '/docs/architecture/overview',
    icon: Layers,
  },
  {
    title: 'Reference',
    description: 'Look up every CLI flag, configuration key, state-home path, and HTTP API route.',
    href: '/docs/reference/cli',
    icon: Terminal,
  },
  {
    title: 'Development',
    description: 'Build safely, run unit and mutation suites, extend roles, and debug blocked runs.',
    href: '/docs/development/contributing',
    icon: Wrench,
  },
  {
    title: 'LLMs, Agents & Ask AI',
    description: 'Load /llms.txt, /llms-full.txt, or ask the grounded documentation assistant directly.',
    href: '/docs/reference/llms-and-agents',
    icon: Bot,
  },
];

export default function HomePage() {
  return (
    <main className="mx-auto flex w-full max-w-6xl flex-1 flex-col gap-16 px-6 py-14 sm:py-20">
      <section className="flex flex-col gap-6 border-b border-fd-border pb-14">
        <div className="inline-flex w-fit items-center gap-2 rounded-full border border-fd-border bg-fd-card px-3 py-1 font-mono text-xs text-fd-muted-foreground">
          <Compass className="h-3.5 w-3.5 text-fd-primary" />
          <span>turbo-12f · Cloud + Local Software Factory</span>
        </div>

        <h1 className="max-w-3xl font-serif text-4xl tracking-tight text-fd-foreground sm:text-6xl">
          From a plain project request to a verified release on main.
        </h1>

        <p className="max-w-2xl text-base leading-relaxed text-fd-muted-foreground sm:text-lg">
          Turn plain-English ideas into clickable mockups, Sprint-tracked GitHub issues, reviewed
          per-lane PRs, and signed project releases—with Vercel-style Teams, isolated Staging
          sandboxes, and role scoreboards.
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
            href="/chat"
            className="inline-flex items-center gap-2 rounded-lg border border-fd-border bg-fd-card px-4 py-2.5 text-sm font-medium text-fd-foreground transition-colors hover:bg-fd-accent"
          >
            <span>Ask AI assistant</span>
          </Link>
          <a
            href="https://www.cone-orgs.ggff.net"
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1.5 rounded-lg border border-fd-border bg-fd-background px-4 py-2.5 text-sm font-medium text-fd-foreground transition-colors hover:bg-fd-accent"
          >
            <span>Open Factory App</span>
            <ArrowUpRight className="h-4 w-4 text-fd-muted-foreground" />
          </a>
          <a
            href="https://staging.cone-orgs.ggff.net"
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-1.5 rounded-lg border border-fd-border bg-fd-background px-4 py-2.5 text-sm font-medium text-fd-muted-foreground transition-colors hover:bg-fd-accent hover:text-fd-foreground"
          >
            <span>Staging Sandbox</span>
            <ArrowUpRight className="h-4 w-4" />
          </a>
        </div>

        <div className="mt-2 grid gap-3 sm:grid-cols-2">
          <div className="rounded-lg border border-fd-border bg-fd-card px-4 py-3">
            <p className="font-mono text-[11px] uppercase tracking-[0.14em] text-fd-muted-foreground">
              Bootstrap cloud &amp; staging sandbox
            </p>
            <pre className="mt-1.5 overflow-x-auto font-mono text-xs text-fd-foreground sm:text-sm">
              <code>./scripts/cloud-setup.sh --staging</code>
            </pre>
          </div>
          <div className="rounded-lg border border-fd-border bg-fd-card px-4 py-3">
            <p className="font-mono text-[11px] uppercase tracking-[0.14em] text-fd-muted-foreground">
              Install &amp; launch local factory UI
            </p>
            <pre className="mt-1.5 overflow-x-auto font-mono text-xs text-fd-foreground sm:text-sm">
              <code>./scripts/setup.sh &amp;&amp; ./bin/t12 ui</code>
            </pre>
          </div>
        </div>
      </section>

      <section className="flex flex-col gap-4">
        <div className="flex items-baseline justify-between gap-4">
          <h2 className="text-lg font-semibold tracking-tight text-fd-foreground">
            Cloud &amp; team workflow
          </h2>
          <Link
            href="/docs/getting-started/hosting-ui"
            className="font-mono text-xs text-fd-primary hover:underline"
          >
            Hosting &amp; setup
          </Link>
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          {platformHighlights.map((item) => {
            const Icon = item.icon;
            return (
              <Link
                key={item.title}
                href={item.href}
                className="group flex items-start gap-4 rounded-xl border border-fd-border bg-fd-card p-5 transition-colors hover:border-fd-primary/60 hover:bg-fd-accent/40"
              >
                <div className="rounded-lg border border-fd-border bg-fd-background p-2.5 text-fd-primary">
                  <Icon className="h-4 w-4" />
                </div>
                <div className="flex flex-col gap-1">
                  <span className="font-medium text-fd-foreground group-hover:text-fd-primary">
                    {item.title}
                  </span>
                  <span className="text-sm leading-relaxed text-fd-muted-foreground">
                    {item.description}
                  </span>
                </div>
              </Link>
            );
          })}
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
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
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
