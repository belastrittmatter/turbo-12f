import { Card, Cards } from 'fumadocs-ui/components/card';
import { DocsBody, DocsPage } from 'fumadocs-ui/layouts/docs/page';
import { ArrowRight } from 'lucide-react';
import Link from 'next/link';

const homeToc = [
  { title: 'Introduction', url: '#introduction', depth: 2 },
  { title: 'Features', url: '#features', depth: 2 },
  { title: 'Installation', url: '#installation', depth: 2 },
  { title: 'Requirements', url: '#requirements', depth: 2 },
  { title: 'Explore', url: '#explore', depth: 2 },
];

export default function HomePage() {
  return (
    <DocsPage toc={homeToc}>
      <DocsBody>
        <div className="not-prose mb-10 flex flex-col items-center text-center">
          <Link
            href="/docs/getting-started/hosting-ui"
            className="mb-6 inline-flex items-center gap-2 rounded-full border border-fd-border bg-fd-card px-3 py-1 text-xs text-fd-muted-foreground transition-colors hover:border-fd-primary/50 hover:text-fd-foreground"
          >
            <span className="rounded-full bg-fd-primary px-2 py-0.5 font-mono text-[10px] font-semibold uppercase tracking-wide text-fd-primary-foreground">
              New
            </span>
            <span>Cloud Factory, Teams &amp; Staging Sandbox</span>
            <ArrowRight className="h-3 w-3" />
          </Link>

          <div className="mb-4 flex items-center justify-center gap-3">
            <svg
              aria-hidden="true"
              width="38"
              height="38"
              viewBox="0 0 18 18"
              fill="none"
              className="shrink-0 text-fd-foreground"
            >
              <rect
                x="1.5"
                y="1.5"
                width="15"
                height="15"
                rx="4"
                stroke="currentColor"
                strokeWidth="1.5"
              />
              <path
                d="M5.5 6.5H12.5M9 6.5V12.5"
                className="stroke-fd-primary"
                strokeWidth="1.75"
                strokeLinecap="round"
              />
            </svg>
            <h1 className="font-serif text-4xl font-semibold tracking-tight text-fd-foreground sm:text-5xl">
              turbo-12f
            </h1>
          </div>

          <p className="max-w-xl text-base leading-relaxed text-fd-muted-foreground sm:text-lg">
            Plain-English software factory with deterministic verification and human sign-off.
          </p>

          <div className="mt-4 flex flex-wrap items-center justify-center gap-2 font-mono text-[11px] text-fd-muted-foreground">
            <span className="rounded-md border border-fd-border bg-fd-secondary px-2 py-0.5">
              Go stdlib core
            </span>
            <span className="rounded-md border border-fd-border bg-fd-secondary px-2 py-0.5">
              Cloud + Local
            </span>
            <span className="rounded-md border border-fd-border bg-fd-secondary px-2 py-0.5">
              Vercel-style Teams
            </span>
            <span className="rounded-md border border-fd-border bg-fd-secondary px-2 py-0.5">
              GitHub SSoT
            </span>
          </div>

          <div className="mt-5 flex flex-wrap items-center justify-center gap-x-2.5 gap-y-1 text-sm text-fd-muted-foreground">
            <a
              href="https://www.cone-orgs.ggff.net"
              target="_blank"
              rel="noreferrer"
              className="font-medium text-fd-foreground hover:text-fd-primary hover:underline"
            >
              Factory App
            </a>
            <span aria-hidden="true">•</span>
            <a
              href="https://staging.cone-orgs.ggff.net"
              target="_blank"
              rel="noreferrer"
              className="font-medium text-fd-foreground hover:text-fd-primary hover:underline"
            >
              Staging
            </a>
            <span aria-hidden="true">•</span>
            <Link
              href="/chat"
              className="font-medium text-fd-foreground hover:text-fd-primary hover:underline"
            >
              Ask AI
            </Link>
            <span aria-hidden="true">•</span>
            <a
              href="https://github.com/huyhuyhuy8s/turbo-12f"
              target="_blank"
              rel="noreferrer"
              className="font-medium text-fd-foreground hover:text-fd-primary hover:underline"
            >
              GitHub
            </a>
            <span aria-hidden="true">•</span>
            <a
              href="/llms.txt"
              className="font-mono text-xs font-medium text-fd-foreground hover:text-fd-primary hover:underline"
            >
              llms.txt
            </a>
          </div>

          <div className="mt-6 w-full rounded-xl border border-fd-border bg-fd-card px-4 py-3 text-sm text-fd-muted-foreground">
            Cloud-hosted workflows run on Vercel + GitHub Actions + Neon Postgres. Read the{' '}
            <Link
              href="/docs/getting-started/hosting-ui"
              className="font-medium text-fd-primary underline underline-offset-4"
            >
              cloud hosting guide
            </Link>
            ,{' '}
            <Link
              href="/docs/architecture/ui-and-access"
              className="font-medium text-fd-primary underline underline-offset-4"
            >
              teams &amp; access model
            </Link>
            , or{' '}
            <Link
              href="/chat"
              className="font-medium text-fd-primary underline underline-offset-4"
            >
              ask the docs assistant
            </Link>
            .
          </div>
        </div>

        <h2 id="introduction">Introduction</h2>
        <p>
          <code>turbo-12f</code> is a software factory that separates <strong>writing code</strong>{' '}
          from <strong>judging whether it passes</strong>. Describe what you want in plain language,
          preview an early clickable mockup, and let isolated lanes implement, test, and open
          reviewed pull requests for human sign-off on <code>main</code>.
        </p>

        <pre>
          <code>{`# 1. Clarify six must-haves one question at a time + preview clickable mockup
t12 ask --project bakery-blog "Public post list, tags, and author editor"

# 2. Bootstrap the GitHub repo, sync Kanban issues, and run DevOps gate
t12 confirm --project bakery-blog

# 3. Execute Sprint 1 across parallel caged lanes with per-lane PRs
t12 run --project bakery-blog --sprint 1

# 4. Run release checks, collect human sign-off, and merge to main
t12 release --project bakery-blog`}</code>
        </pre>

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
        <pre>
          <code>{`./scripts/cloud-setup.sh --staging
./scripts/cloud-setup.sh --agy-oauth`}</code>
        </pre>
        <p>Or install the local toolchain, Docker cages, and web UI:</p>
        <pre>
          <code>{`./scripts/setup.sh
./bin/t12 ui`}</code>
        </pre>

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
        <Cards>
          <Card
            title="Getting started"
            description="Walk through installation, cloud hosting, and running your first project end to end."
            href="/docs/getting-started/how-it-works"
          />
          <Card
            title="Factory fundamentals"
            description="Understand the 4-stage pipeline, deterministic gates, autonomy modes, and roles."
            href="/docs/fundamentals/pipeline"
          />
          <Card
            title="Architecture internals"
            description="Inspect the Go stdlib stack, 13 role packages, Observer, hash-chained logs, and cages."
            href="/docs/architecture/overview"
          />
          <Card
            title="CLI, config & HTTP API"
            description="Look up commands, environment variables, .t12 schemas, and UI endpoints."
            href="/docs/reference/cli"
          />
          <Card
            title="Development & troubleshooting"
            description="Build safely, run unit and mutation suites, extend roles, and unstick lanes."
            href="/docs/development/contributing"
          />
          <Card
            title="LLMs, AGENTS.md & Ask AI"
            description="Use /llms.txt agent feeds or open the OAuth-powered documentation assistant."
            href="/chat"
          />
        </Cards>
      </DocsBody>
    </DocsPage>
  );
}
