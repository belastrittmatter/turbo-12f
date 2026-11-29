import type { BaseLayoutProps, LinkItemType } from 'fumadocs-ui/layouts/shared';
import { TurboMark } from '@/components/turbo-mark';
import { appName, gitConfig } from './shared';

export const homeLinks: LinkItemType[] = [
  {
    text: 'Docs',
    url: '/docs',
    active: 'url',
  },
  {
    text: 'Fundamentals',
    url: '/docs/fundamentals/pipeline',
    active: 'url',
  },
  {
    text: 'Architecture',
    url: '/docs/architecture/overview',
    active: 'url',
  },
  {
    text: 'CLI Reference',
    url: '/docs/reference/cli',
    active: 'url',
  },
  {
    text: 'Contributing',
    url: '/docs/development/contributing',
    active: 'url',
  },
  {
    text: 'LLMs & Agents',
    url: '/docs/reference/llms-and-agents',
    active: 'url',
  },
  {
    text: 'Ask AI',
    url: '/chat',
    active: 'nested-url',
  },
];

export const docsNavLinks: LinkItemType[] = [
  {
    text: 'LLMs & AGENTS.md',
    url: '/docs/reference/llms-and-agents',
    active: 'url',
  },
  {
    text: 'Ask AI',
    url: '/chat',
    active: 'nested-url',
  },
];

export function baseOptions(): BaseLayoutProps {
  return {
    nav: {
      title: (
        <span className="inline-flex items-center gap-2 font-semibold tracking-tight text-fd-foreground">
          <TurboMark className="h-4 w-8 shrink-0 text-fd-primary" />
          <span>{appName}</span>
        </span>
      ),
    },
    githubUrl: `https://github.com/${gitConfig.user}/${gitConfig.repo}`,
  };
}
