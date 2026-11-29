import { corsHeaders, jsonResponse, loadCorpus, resolveProvider } from '../_lib';

export function OPTIONS(req: Request): Response {
  return new Response(null, { status: 204, headers: corsHeaders(req) });
}

export async function GET(req: Request): Promise<Response> {
  const corpus = await loadCorpus(req.url);
  const cfg = resolveProvider(process.env, req);

  if (corpus.pages.length === 0) {
    return jsonResponse(req, { error: 'Documentation corpus is empty or unavailable.' }, 503);
  }

  return jsonResponse(req, {
    enabled: true,
    model: cfg.model,
    thinking: cfg.thinking,
    pages: corpus.pages.length,
    provider: cfg.provider,
  });
}
