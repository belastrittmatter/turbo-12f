import { CodeBlock, Pre } from 'fumadocs-ui/components/codeblock';
import { DocsBody, DocsPage } from 'fumadocs-ui/layouts/docs/page';
import { ArrowRight } from 'lucide-react';
import Link from 'next/link';
import { TurboMark } from '@/components/turbo-mark';

const homeToc = [
  { title: 'Introduction', url: '#introduction', depth: 2 },
  { title: 'Features', url: '#features', depth: 2 },
  { title: 'Installation', url: '#installation', depth: 2 },
  { title: 'Requirements', url: '#requirements', depth: 2 },
  { title: 'Explore', url: '#explore', depth: 2 },
];

const exploreEntries = [
  {
    title: 'Getting started',
    description: 'Walk through installation, cloud hosting, and running your first project end to end.',
    href: '/docs/getting-started/how-it-works',
  },
  {
    title: 'Factory fundamentals',
    description: 'Understand the 4-stage pipeline, deterministic gates, autonomy modes, and roles.',
    href: '/docs/fundamentals/pipeline',
  },
  {
    title: 'Architecture internals',
    description: 'Inspect the Go stdlib stack, 13 role packages, Observer, hash-chained logs, and cages.',
    href: '/docs/architecture/overview',
  },
  {
    title: 'CLI, config & HTTP API',
    description: 'Look up commands, environment variables, .t12 schemas, and UI endpoints.',
    href: '/docs/reference/cli',
  },
  {
    title: 'Development & troubleshooting',
    description: 'Build safely, run unit and mutation suites, extend roles, and unstick lanes.',
    href: '/docs/development/contributing',
  },
  {
    title: 'LLMs, AGENTS.md & Ask AI',
    description: 'Use /llms.txt agent feeds or open the OAuth-powered documentation assistant.',
    href: '/chat',
  },
] as const;

export default function HomePage() {
  return (
    <DocsPage toc={homeToc}>
      <DocsBody>
        <div className="not-prose mb-10">
          <h1 className="font-sans text-4xl font-semibold tracking-[-0.03em] text-fd-foreground sm:text-5xl">
            Software factory docs
          </h1>
          <p className="mt-4 max-w-2xl text-lg leading-relaxed text-fd-muted-foreground sm:text-xl">
            How turbo-12f turns plain requests into isolated parallel lanes, deterministic
            verification gates, and human-signed releases.
          </p>

          <hr className="docs-plum-divider my-7" />

          <div className="flex flex-wrap items-center justify-between gap-4">
            <div className="inline-flex items-center gap-3">
              <TurboMark className="h-5 w-10 shrink-0 text-fd-primary" />
              <span className="font-sans text-xl font-medium tracking-[-0.02em] text-fd-primary">
                turbo-12f
              </span>
            </div>

            <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
              <Link
                href="/docs/getting-started/how-it-works"
                className="inline-flex items-center gap-1.5 rounded-md bg-fd-primary px-3.5 py-1.5 font-medium text-fd-primary-foreground transition-[filter,transform] hover:brightness-110 active:scale-[0.99]"
              >
                <span>Get started</span>
                <ArrowRight className="h-3.5 w-3.5" aria-hidden="true" />
              </Link>
              <a
                href="https://www.cone-orgs.ggff.net"
                target="_blank"
                rel="noreferrer"
                className="font-medium text-fd-muted-foreground transition-colors hover:text-fd-primary"
              >
                Factory App
              </a>
              <a
                href="https://staging.cone-orgs.ggff.net"
                target="_blank"
                rel="noreferrer"
                className="font-medium text-fd-muted-foreground transition-colors hover:text-fd-primary"
              >
                Staging
              </a>
              <Link
                href="/chat"
                className="font-medium text-fd-muted-foreground transition-colors hover:text-fd-primary"
              >
                Ask AI
              </Link>
              <a
                href="https://github.com/huyhuyhuy8s/turbo-12f"
                target="_blank"
                rel="noreferrer"
                className="font-medium text-fd-muted-foreground transition-colors hover:text-fd-primary"
              >
                GitHub
              </a>
              <a
                href="/llms.txt"
                className="font-mono text-xs font-medium text-fd-muted-foreground transition-colors hover:text-fd-primary"
              >
                llms.txt
              </a>
            </div>
          </div>

          <p className="mt-5 border-t border-fd-border pt-4 text-sm text-fd-muted-foreground">
            Cloud-hosted workflows run on Vercel + GitHub Actions + Neon Postgres. Read the{' '}
            <Link
              href="/docs/getting-started/hosting-ui"
              className="font-medium text-fd-primary underline underline-offset-4 hover:brightness-110"
            >
              cloud hosting guide
            </Link>
            ,{' '}
            <Link
              href="/docs/architecture/ui-and-access"
              className="font-medium text-fd-primary underline underline-offset-4 hover:brightness-110"
            >
              teams &amp; access model
            </Link>
            , or{' '}
            <Link
              href="/chat"
              className="font-medium text-fd-primary underline underline-offset-4 hover:brightness-110"
            >
              ask the docs assistant
            </Link>
            .
          </p>
        </div>

        <h2 id="introduction">Introduction</h2>
        <p>
          <code>turbo-12f</code> is a software factory that separates <strong>writing code</strong>{' '}
          from <strong>judging whether it passes</strong>. Describe what you want in plain language,
          preview an early clickable mockup, and let isolated lanes implement, test, and open
          reviewed pull requests for human sign-off on <code>main</code>.
        </p>

        <CodeBlock allowCopy>
          <Pre className="px-5 pr-12">
            <code>{`# 1. Clarify six must-haves one question at a time + preview clickable mockup
t12 ask --project bakery-blog "Public post list, tags, and author editor"

# 2. Bootstrap the GitHub repo, sync Kanban issues, and run DevOps gate
t12 confirm --project bakery-blog

# 3. Execute Sprint 1 across parallel caged lanes with per-lane PRs
t12 run --project bakery-blog --sprint 1

# 4. Run release checks, collect human sign-off, and merge to main
t12 release --project bakery-blog`}</code>
          </Pre>
        </CodeBlock>

        <h2 id="features">Features</h2>
        <ul>
          <li>
            <strong>Zero external Go dependencies:</strong> Core CLI and cage binaries compile
            offline using only the Go standard library.
          </li>
          <li>
            <strong>Runs locally or in the cloud:</strong> Drive isolated local Landlock/Docker cages
            via <code>t12 ui</code> or run serverless on Vercel + GitHub Actions + Neon Postgres.
          </li>
          <li>
            <strong>Vercel-style Teams &amp; scoreboards:</strong> Group projects under{' '}
            <code>Team -&gt; Projects -&gt; Conversations</code> with inherited team roles and
            per-role / operator scoreboards.
          </li>
          <li>
            <strong>Frictionless intake &amp; clickable mockups:</strong> One-question-at-a-time
            Context Creator with jargon guardrails and early UI mockups before build lanes start.
          </li>
          <li>
            <strong>GitHub SSoT &amp; Sprint checkpoints:</strong> Syncs specs, Milestones, Kanban
            issue labels, per-lane PRs into <code>staging</code>, and project-level release gates.
          </li>
          <li>
            <strong>Async human-in-the-loop:</strong> Ambiguous decisions open{' '}
            <code>need-decision</code> GitHub issues and auto-resume the paused lane on reply.
          </li>
          <li>
            <strong>Isolated Staging sandbox:</strong> Test factory changes safely against a
            dedicated staging database and repo allowlist without touching production.
          </li>
          <li>
            <strong>Built for AI agents too:</strong> Exposes clean Markdown at{' '}
            <a href="/llms.txt">
              <code>/llms.txt</code>
            </a>
            ,{' '}
            <a href="/llms-full.txt">
              <code>/llms-full.txt</code>
            </a>
            , and grounded OAuth Q&amp;A at <Link href="/chat">/chat</Link>.
          </li>
        </ul>

        <h2 id="installation">Installation</h2>
        <p>Bootstrap the cloud staging sandbox and worker OAuth secrets:</p>
        <CodeBlock allowCopy>
          <Pre className="px-5 pr-12">
            <code>{`./scripts/cloud-setup.sh --staging
./scripts/cloud-setup.sh --agy-oauth`}</code>
          </Pre>
        </CodeBlock>
        <p>Or install the local toolchain, Docker cages, and web UI:</p>
        <CodeBlock allowCopy>
          <Pre className="px-5 pr-12">
            <code>{`./scripts/setup.sh
./bin/t12 ui`}</code>
          </Pre>
        </CodeBlock>

        <h2 id="requirements">Requirements</h2>
        <ul>
          <li>
            <strong>Toolchain:</strong> Go (version pinned in <code>go.mod</code>) and{' '}
            <code>bun</code> (<code>1.4.5</code>) for web UI and docs builds.
          </li>
          <li>
            <strong>Cloud mode:</strong> GitHub PAT (<code>repo</code> + <code>workflow</code>),
            Neon Postgres <code>DATABASE_URL</code>, Vercel project, and Google OAuth credentials for{' '}
            <code>agy</code> workers and Ask AI.
          </li>
          <li>
            <strong>Local cages:</strong> Linux Landlock or Docker Engine for offline lane execution.
          </li>
        </ul>

        <h2 id="explore">Explore</h2>
        <div className="not-prose mt-4 grid grid-cols-1 gap-x-8 border-t border-fd-border sm:grid-cols-2">
          {exploreEntries.map((item) => (
            <Link
              key={item.href}
              href={item.href}
              className="group flex items-start justify-between gap-4 border-b border-fd-border py-4 transition-colors hover:border-fd-primary/60"
            >
              <div className="min-w-0">
                <p className="font-sans text-base font-medium text-fd-foreground transition-colors group-hover:text-fd-primary">
                  {item.title}
                </p>
                <p className="mt-1 text-sm leading-relaxed text-fd-muted-foreground">
                  {item.description}
                </p>
              </div>
              <ArrowRight
                className="mt-1 h-4 w-4 shrink-0 text-fd-muted-foreground transition-transform group-hover:translate-x-0.5 group-hover:text-fd-primary"
                aria-hidden="true"
              />
            </Link>
          ))}
        </div>
      </DocsBody>
    </DocsPage>
  );
}
