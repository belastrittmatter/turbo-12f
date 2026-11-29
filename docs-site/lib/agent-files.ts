import fs from 'node:fs';
import path from 'node:path';
import { buildLlmsTxt } from '@/lib/llms';

export interface AgentFilePayload {
  readonly id: 'llms-txt' | 'agents-md';
  readonly filename: string;
  readonly rawUrl: string;
  readonly repoPath: string;
  readonly description: string;
  readonly content: string;
  readonly lines: number;
  readonly chars: number;
  readonly estimatedTokens: number;
}

function resolveAgentsMdPath(): string | null {
  const cwd = process.cwd();
  const candidates = [
    path.resolve(cwd, 'AGENTS.md'),
    path.resolve(cwd, '..', 'AGENTS.md'),
    path.resolve(cwd, '..', '..', 'AGENTS.md'),
    path.resolve(cwd, '..', 'README.md'),
    path.resolve(cwd, 'README.md'),
  ];
  for (const candidate of candidates) {
    if (fs.existsSync(candidate)) {
      return candidate;
    }
  }
  return null;
}

const FALLBACK_AGENTS_MD = `# turbo-12f agent guide

- Canonical task-routed docs index: \`/llms.txt\`
- Full bundled documentation: \`/llms-full.txt\`
- Interactive developer docs: \`/docs\`
`;

export function readRepoAgentsMd(): string {
  const resolved = resolveAgentsMdPath();
  if (!resolved) {
    return FALLBACK_AGENTS_MD;
  }
  return fs.readFileSync(resolved, 'utf8');
}

function buildPayload(options: {
  readonly id: AgentFilePayload['id'];
  readonly filename: string;
  readonly rawUrl: string;
  readonly repoPath: string;
  readonly description: string;
  readonly content: string;
}): AgentFilePayload {
  const trimmedEnd = options.content.replace(/\n$/, '');
  const lines = trimmedEnd.length === 0 ? 0 : trimmedEnd.split('\n').length;
  const chars = options.content.length;
  return {
    id: options.id,
    filename: options.filename,
    rawUrl: options.rawUrl,
    repoPath: options.repoPath,
    description: options.description,
    content: options.content,
    lines,
    chars,
    estimatedTokens: Math.ceil(chars / 4),
  };
}

export function loadAgentFiles(): readonly AgentFilePayload[] {
  const llmsContent = buildLlmsTxt();
  const agentsContent = readRepoAgentsMd();

  return [
    buildPayload({
      id: 'llms-txt',
      filename: 'llms.txt',
      rawUrl: '/llms.txt',
      repoPath: 'llms.txt',
      description:
        'Task-routed index of all documentation pages, invariants, and direct Markdown links.',
      content: llmsContent,
    }),
    buildPayload({
      id: 'agents-md',
      filename: 'AGENTS.md',
      rawUrl: '/agents.md',
      repoPath: 'AGENTS.md',
      description:
        'Repository rules for setup, model configuration, safe builds, tests, and changelog format.',
      content: agentsContent,
    }),
  ];
}
