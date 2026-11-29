import {
  corsHeaders,
  jsonResponse,
  loadCorpus,
  requestOriginUrl,
  resolveProvider,
} from '../_lib.js';

export function OPTIONS(req: Request): Response {
  return new Response(null, { status: 204, headers: corsHeaders(req) });
}

export async function GET(req: Request): Promise<Response> {
  try {
    const corpus = await loadCorpus(requestOriginUrl(req));
    const cfg = resolveProvider(process.env);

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
  } catch (err) {
    const message = err instanceof Error ? err.message : 'Failed to inspect docs chat status.';
    return jsonResponse(req, { error: message }, 500);
  }
}
