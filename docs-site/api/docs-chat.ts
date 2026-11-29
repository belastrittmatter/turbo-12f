import {
  corsHeaders,
  jsonResponse,
  requestOriginUrl,
  runDocsChat,
  validateRequest,
  type DocsChatStage,
  type ProviderConfig,
} from './_lib.js';

function formatSse(event: string, data: unknown): string {
  return `event: ${event}\ndata: ${JSON.stringify(data)}\n\n`;
}

export function OPTIONS(req: Request): Response {
  return new Response(null, { status: 204, headers: corsHeaders(req) });
}

export async function POST(req: Request): Promise<Response> {
  let rawBody: unknown;
  try {
    rawBody = await req.json();
  } catch {
    return jsonResponse(req, { error: 'Invalid JSON request body.' }, 400);
  }

  const validated = validateRequest(rawBody);
  if (!validated.req) {
    return jsonResponse(req, { error: validated.error ?? 'Invalid request.' }, 400);
  }
  const chatReq = validated.req;

  const originUrl = requestOriginUrl(req);
  const accept = (req.headers.get('accept') ?? '').toLowerCase();
  if (!accept.includes('text/event-stream')) {
    try {
      const reply = await runDocsChat(chatReq, originUrl);
      return jsonResponse(req, reply);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Failed to answer docs question.';
      return jsonResponse(req, { error: msg }, 502);
    }
  }

  const headers = corsHeaders(req);
  headers.set('Content-Type', 'text/event-stream; charset=utf-8');
  headers.set('Cache-Control', 'no-cache, no-transform');

  const encoder = new TextEncoder();
  const stream = new ReadableStream<Uint8Array>({
    async start(controller) {
      const sendStage = (stage: DocsChatStage, cfg: ProviderConfig) => {
        const payload =
          stage === 'thinking'
            ? { stage, model: cfg.model, thinking: cfg.thinking }
            : { stage };
        controller.enqueue(encoder.encode(formatSse('status', payload)));
      };

      try {
        const reply = await runDocsChat(chatReq, originUrl, sendStage, {
          onKeepalive: () => {
            controller.enqueue(encoder.encode(': keepalive\n\n'));
          },
        });
        controller.enqueue(encoder.encode(formatSse('result', reply)));
      } catch (err) {
        const msg = err instanceof Error ? err.message : 'Failed to answer docs question.';
        controller.enqueue(encoder.encode(formatSse('error', { error: msg })));
      } finally {
        controller.close();
      }
    },
  });

  return new Response(stream, { status: 200, headers });
}
