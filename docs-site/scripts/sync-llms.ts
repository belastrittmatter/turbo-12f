import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import {
  LLMS_TASK_ROUTES,
  type LlmsPageInfo,
  REPO_OPTIONAL_LINKS,
  renderLlmsTxt,
} from '../lib/llms-guide';
import { walkMdx } from './lib/walk-mdx';

interface BunGlobalWithYaml {
  readonly YAML: {
    parse(input: string): unknown;
  };
}

function parseFrontmatter(file: string): { readonly title: string; readonly description?: string } {
  const raw = fs.readFileSync(file, 'utf8');
  const match = raw.match(/^---\r?\n([\s\S]*?)\r?\n---/);
  assert(match, `Missing YAML frontmatter in ${file}`);
  const yamlParser = (globalThis as { readonly Bun?: BunGlobalWithYaml }).Bun?.YAML;
  assert(yamlParser, 'Bun.YAML runtime API is required to parse frontmatter');
  const parsed = yamlParser.parse(match[1]);
  assert(parsed && typeof parsed === 'object', `Invalid YAML frontmatter in ${file}`);
  const record = parsed as Record<string, unknown>;
  const title = typeof record.title === 'string' ? record.title.trim() : '';
  const description = typeof record.description === 'string' ? record.description.trim() : undefined;
  assert(title.length > 0, `Missing frontmatter title in ${file}`);
  return { title, description };
}

const docsRoot = path.resolve(import.meta.dirname, '..', 'content', 'docs');
const factoryRoot = path.resolve(import.meta.dirname, '..', '..');
const repoLlmsPath = path.join(factoryRoot, 'llms.txt');

const pageMap = new Map<string, LlmsPageInfo>();
for (const file of walkMdx(docsRoot)) {
  const rel = path.relative(docsRoot, file).split(path.sep).join('/');
  const slug = rel.replace(/\.mdx$/, '');
  const meta = parseFrontmatter(file);
  pageMap.set(slug, { slug, title: meta.title, description: meta.description });
}

const routedSlugs = new Set(LLMS_TASK_ROUTES.flatMap((route) => route.slugs));
const unroutedSlugs = [...pageMap.keys()]
  .filter((slug) => slug !== 'index' && !routedSlugs.has(slug))
  .sort();
assert.equal(
  unroutedSlugs.length,
  0,
  `Docs pages missing from LLMS_TASK_ROUTES in lib/llms-guide.ts: ${unroutedSlugs.join(', ')}`,
);

for (const link of REPO_OPTIONAL_LINKS) {
  const resolved = path.resolve(factoryRoot, link.href);
  assert(fs.existsSync(resolved), `factory/llms.txt optional link target does not exist: ${link.href}`);
}

const rendered = renderLlmsTxt({ mode: 'repo', pageMap });
const checkOnly = process.argv.includes('--check');

if (checkOnly) {
  assert(fs.existsSync(repoLlmsPath), `Missing ${repoLlmsPath}. Run "bun run sync:llms".`);
  const actual = fs.readFileSync(repoLlmsPath, 'utf8');
  assert.equal(
    actual,
    rendered,
    'factory/llms.txt is out of sync with docs-site frontmatter/meta.json. Run "bun run sync:llms".',
  );
  console.log(`Verified factory/llms.txt matches ${pageMap.size} MDX pages.`);
} else {
  fs.writeFileSync(repoLlmsPath, rendered, 'utf8');
  console.log(`Updated factory/llms.txt from ${pageMap.size} MDX pages.`);
}
