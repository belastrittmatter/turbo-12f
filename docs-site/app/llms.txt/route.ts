import { buildLlmsTxt } from '@/lib/llms';

export const revalidate = false;

export function GET() {
  return new Response(buildLlmsTxt(), {
    headers: {
      'content-type': 'text/plain; charset=utf-8',
    },
  });
}
