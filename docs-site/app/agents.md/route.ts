import { readRepoAgentsMd } from '@/lib/agent-files';

export const revalidate = false;

export function GET() {
  return new Response(readRepoAgentsMd(), {
    headers: {
      'content-type': 'text/markdown; charset=utf-8',
    },
  });
}
