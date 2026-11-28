import type { BaseLayoutProps, LinkItemType } from 'fumadocs-ui/layouts/shared';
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
        <span className="inline-flex items-center gap-2 font-semibold tracking-tight">
          <svg
            aria-hidden="true"
            width="18"
            height="18"
            viewBox="0 0 18 18"
            fill="none"
            className="shrink-0"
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
          <span>{appName}</span>
        </span>
      ),
    },
    githubUrl: `https://github.com/${gitConfig.user}/${gitConfig.repo}`,
  };
}
