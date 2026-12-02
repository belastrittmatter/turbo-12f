import architectureMeta from '../content/docs/architecture/meta.json';
import developmentMeta from '../content/docs/development/meta.json';
import fundamentalsMeta from '../content/docs/fundamentals/meta.json';
import gettingStartedMeta from '../content/docs/getting-started/meta.json';
import rootMeta from '../content/docs/meta.json';
import referenceMeta from '../content/docs/reference/meta.json';

export interface LlmsPageInfo {
  readonly slug: string;
  readonly title: string;
  readonly description?: string;
}

export type LlmsTargetMode = 'hosted' | 'repo';

interface TaskRouteSpec {
  readonly summary: string;
  readonly slugs: readonly string[];
}

interface OptionalLlmsLink {
  readonly title: string;
  readonly href: string;
  readonly description: string;
}

interface SectionMeta {
  readonly title: string;
  readonly pages: readonly string[];
}

const SECTION_METAS: Readonly<Record<string, SectionMeta>> = {
  'getting-started': gettingStartedMeta,
  fundamentals: fundamentalsMeta,
  architecture: architectureMeta,
  reference: referenceMeta,
  development: developmentMeta,
};

export const LLMS_INVARIANTS: readonly string[] = [
  '`go.mod` at the repository root has no `require` lines, no `go.sum`, and `ignore ./docs-site`; compile offline with the Go standard library only.',
  'Keep `cmd/t12`, `cmd/t12-cage`, and `cmd/t12-container` free of `net/http` except through `internal/db` (`TestTheCoreAndTheCageProgramsLinkNoNetworkCodeButTheDatabaseClient`); `v2` `t12` invokes local harnesses and subprocess adapters (`ghcli`, `ghissue`, `ghrepo`), while HTTP servers, API clients, and standalone offline tools live in `cmd/t12-ui`, `cmd/t12-adapter`, and the remaining `cmd/t12-*` binaries.',
  'Neon Postgres (`DATABASE_URL`) is the only store (ADR 0005): a new store takes a `*db.Client` and ships a numbered migration, and the state home is scratch. Conversations (`t12 conversation` / `--conversation`) are the unit of work; legacy `v1` runs (run record `Version 8`, `internal/model`) coexist until cutover `G1`, so direct new work to `v2`.',
  'Check `pgrep -fl bin/t12` before rebuilding `bin/`; build into `/tmp/t12d/` and set `T12_BIN` if a request is running.',
  'Keep neutral verification wording under `assets/prompts/`, `assets/skills/`, and `catalogue/*.json` (`go test ./tests/unit/skillmap/...`).',
  'Add one `CHANGELOG.md` bullet under `## Unreleased`, in a `### Breaking`, `Added`, `Changed`, `Fixed`, `Removed` or `Security` group (at most 2 lines of 120 characters, no nested bullets; `tests/unit/changelog`).',
];

export const LLMS_TASK_ROUTES: readonly TaskRouteSpec[] = [
  {
    summary: 'Learn how the factory works, set up the toolchain, initialize a repo and run a first conversation, or host `t12 ui` with live SSE and `/api/docs-chat`',
    slugs: [
      'getting-started/how-it-works',
      'getting-started/installation',
      'getting-started/first-request',
      'getting-started/hosting-ui',
    ],
  },
  {
    summary: 'Understand how turbo-12f works, its deterministic gates, autonomy modes, and human roles',
    slugs: [
      'fundamentals/pipeline',
      'fundamentals/safety-and-gates',
      'fundamentals/autonomy-and-people',
    ],
  },
  {
    summary: 'Trace intake specs, conversation execution (the `team` and `classic` flows), Strategist-planned lanes, release gates, SRE triage, or blocked runs',
    slugs: [
      'architecture/context-and-specs',
      'architecture/request-lifecycle',
      'architecture/release-and-sre',
      'development/troubleshooting',
    ],
  },
  {
    summary: 'Inspect package boundaries, role internals (planning, QC/security, delivery, Observer), per-command approvals, cages, or logs',
    slugs: [
      'architecture/overview',
      'architecture/roles',
      'architecture/roles-planning-and-build',
      'architecture/roles-quality-and-security',
      'architecture/roles-delivery-and-observer',
      'architecture/sandbox-and-harnesses',
      'architecture/record-and-evidence',
      'architecture/ui-and-access',
    ],
  },
  {
    summary: 'Look up CLI flags (`t12 repo init`, `t12 eval`), `T12_AUTONOMY` and `.t12/` schemas, state-home directories, catalogues, `/api/c/{id}` endpoints, or agent feeds',
    slugs: [
      'reference/cli',
      'reference/configuration',
      'reference/state-home',
      'reference/catalogues',
      'reference/ui-api',
      'reference/llms-and-agents',
    ],
  },
  {
    summary: 'Add a CLI command, UI action, setting, flow step, prompt, skill, rule, catalogue, or diagram',
    slugs: ['development/extending', 'development/contributing', 'development/adrs'],
  },
  {
    summary: 'Verify authoritative v2 domain terms and guarantees',
    slugs: ['reference/glossary'],
  },
];

export const REPO_OPTIONAL_LINKS: readonly OptionalLlmsLink[] = [
  {
    title: 'Repository overview',
    href: 'README.md',
    description: 'Setup steps, architecture summary, and local/cloud usage guide.',
  },
  {
    title: 'Cloud hosting guide',
    href: 'docs/cloud-hosting.md',
    description: 'Vercel UI + API, GitHub Actions workers, async need-decision flow, and Kanban sync.',
  },
  {
    title: 'Self-hosting guide',
    href: 'docs/hosting.md',
    description: 'Container and bare-metal deployment configuration.',
  },
  {
    title: 'System truth boundaries',
    href: 'CONTEXT.md',
    description: 'Exact verification guarantees and limitations.',
  },
  {
    title: 'Authoritative domain glossary',
    href: 'GLOSSARY.md',
    description: 'Complete `v2` and legacy `v1` vocabulary definitions.',
  },
  {
    title: 'Documentation app guide',
    href: 'docs-site/README.md',
    description:
      'Local Bun commands (`dev`, `verify:diagrams`, `check:llms`, `types:check`, `build`) and `/llms-full.txt` export details.',
  },
  {
    title: 'Documentation writing style guide',
    href: 'docs-site/WRITING_STYLE.md',
    description: 'Audience tiers, prose budgets, visual MDX components, and pre-PR checks.',
  },
];

export function formatLlmsHref(slug: string, mode: LlmsTargetMode): string {
  if (mode === 'repo') {
    return `docs-site/content/docs/${slug}.mdx`;
  }
  return slug === 'index' ? '/llms.mdx/docs.md' : `/llms.mdx/docs/${slug}.md`;
}

function buildOrderedSections(): readonly { readonly heading: string; readonly slugs: readonly string[] }[] {
  const sections: { readonly heading: string; readonly slugs: readonly string[] }[] = [];
  for (const entry of rootMeta.pages) {
    if (entry === 'index') {
      sections.push({ heading: 'Overview', slugs: ['index'] });
      continue;
    }
    const section = SECTION_METAS[entry];
    if (!section) {
      throw new Error(`Missing meta.json mapping for section "${entry}"`);
    }
    sections.push({
      heading: section.title,
      slugs: section.pages.map((pageSlug) => `${entry}/${pageSlug}`),
    });
  }
  return sections;
}

function getRequiredPage(pageMap: ReadonlyMap<string, LlmsPageInfo>, slug: string): LlmsPageInfo {
  const page = pageMap.get(slug);
  if (!page) {
    throw new Error(`Unknown docs slug referenced in llms guide: "${slug}"`);
  }
  return page;
}

export function renderLlmsTxt(options: {
  readonly mode: LlmsTargetMode;
  readonly pageMap: ReadonlyMap<string, LlmsPageInfo>;
}): string {
  const { mode, pageMap } = options;
  const emitted = new Set<string>();

  const formatEntry = (slug: string): string => {
    const page = getRequiredPage(pageMap, slug);
    emitted.add(slug);
    const href = formatLlmsHref(slug, mode);
    const desc = page.description?.trim();
    return desc ? `- [${page.title}](${href}): ${desc}` : `- [${page.title}](${href})`;
  };

  const intro =
    mode === 'repo'
      ? 'When working directly in the checkout, read the source MDX files linked below under `docs-site/content/docs/`. When reading the hosted documentation site, fetch `/llms.txt` for this index, `/llms.mdx/docs/<slug>.md` (or `/llms.mdx/docs.md`) for individual Markdown pages, or `/llms-full.txt` for the complete single-file corpus.'
      : 'Fetch any individual page as clean Markdown at `/llms.mdx/docs/<slug>.md` (or `/llms.mdx/docs.md` for the root page), or load `/llms-full.txt` to read every documentation page in one request.';

  const lines: string[] = [
    '# turbo-12f',
    '',
    '> Go software factory, run on your machine or in the cloud, that turns plain-language project requests into verified commits on staging and main.',
    '',
    intro,
    '',
    'Before modifying code, follow these invariants:',
    '',
    ...LLMS_INVARIANTS.map((item) => `- ${item}`),
    '',
    '## Start here by task',
    '',
    ...LLMS_TASK_ROUTES.map((route) => {
      const links = route.slugs
        .map((slug) => {
          const page = getRequiredPage(pageMap, slug);
          return `[${page.title}](${formatLlmsHref(slug, mode)})`;
        })
        .join(', ');
      return `- ${route.summary}: ${links}`;
    }),
  ];

  for (const section of buildOrderedSections()) {
    lines.push('', `## ${section.heading}`, '');
    for (const slug of section.slugs) {
      lines.push(formatEntry(slug));
    }
  }

  const remaining = [...pageMap.keys()].filter((slug) => !emitted.has(slug)).sort();
  if (remaining.length > 0) {
    throw new Error(`Docs pages missing from meta.json navigation order: ${remaining.join(', ')}`);
  }

  lines.push('', '## Optional', '');
  if (mode === 'repo') {
    for (const link of REPO_OPTIONAL_LINKS) {
      lines.push(`- [${link.title}](${link.href}): ${link.description}`);
    }
  } else {
    lines.push(
      '- [Full documentation corpus](/llms-full.txt): Single-file concatenation of every documentation page for full-context loading.',
      '- [Repository agent guide](/agents.md): AGENTS.md, else README.md: setup, build and test commands.',
    );
  }
  lines.push('');

  return lines.join('\n');
}
