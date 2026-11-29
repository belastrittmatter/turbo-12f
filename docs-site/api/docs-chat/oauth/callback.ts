import {
  OAUTH_COOKIE_NAME,
  OAUTH_STATE_COOKIE,
  encodeOAuthCookie,
  exchangeGoogleAuthCode,
  getOAuthClientConfig,
  isHttpsRequest,
  parseCookies,
} from '../../_lib';

function escapeHtml(raw: string): string {
  return raw
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function htmlResponse(html: string, status = 200, headers = new Headers()): Response {
  headers.set('Content-Type', 'text/html; charset=utf-8');
  headers.set('Cache-Control', 'no-store');
  headers.set('X-Content-Type-Options', 'nosniff');
  return new Response(html, { status, headers });
}

export async function GET(req: Request): Promise<Response> {
  const reqURL = new URL(req.url);
  const errorParam = reqURL.searchParams.get('error')?.trim();
  if (errorParam) {
    return htmlResponse(
      `<!doctype html><html><body style="font-family:system-ui;padding:2rem;max-width:640px;margin:auto"><h1>Google OAuth Cancelled</h1><p>${escapeHtml(errorParam)}</p><p><a href="/chat">Return to Ask AI</a></p></body></html>`,
      400,
    );
  }

  const code = reqURL.searchParams.get('code')?.trim() || '';
  const state = reqURL.searchParams.get('state')?.trim() || '';
  const cookies = parseCookies(req);
  const expectedState = cookies.get(OAUTH_STATE_COOKIE)?.trim() || '';

  if (!code || !state || !expectedState || state !== expectedState) {
    return htmlResponse(
      `<!doctype html><html><body style="font-family:system-ui;padding:2rem;max-width:640px;margin:auto"><h1>Invalid OAuth State</h1><p>Please restart the sign-in flow at <a href="/api/docs-chat/oauth/start">/api/docs-chat/oauth/start</a>.</p></body></html>`,
      400,
    );
  }

  const oauth = getOAuthClientConfig();
  if (!oauth.clientId || !oauth.clientSecret) {
    return htmlResponse(
      `<!doctype html><html><body style="font-family:system-ui;padding:2rem;max-width:640px;margin:auto"><h1>Missing OAuth Client Credentials</h1><p>Set <code>GOOGLE_OAUTH_CLIENT_ID</code> and <code>GOOGLE_OAUTH_CLIENT_SECRET</code> in Vercel.</p></body></html>`,
      503,
    );
  }

  const redirectUri =
    oauth.redirectUri || `${reqURL.origin}/api/docs-chat/oauth/callback`;

  try {
    const tokenSet = await exchangeGoogleAuthCode({
      code,
      redirectUri,
      clientId: oauth.clientId,
      clientSecret: oauth.clientSecret,
    });

    const secure = isHttpsRequest(req) ? '; Secure' : '';
    const sessionValue = encodeOAuthCookie(tokenSet);
    const headers = new Headers();
    headers.append(
      'Set-Cookie',
      `${OAUTH_COOKIE_NAME}=${sessionValue}; HttpOnly; SameSite=Lax; Max-Age=2592000; Path=/${secure}`,
    );
    headers.append(
      'Set-Cookie',
      `${OAUTH_STATE_COOKIE}=; HttpOnly; SameSite=Lax; Max-Age=0; Path=/${secure}`,
    );

    const refreshBlock = tokenSet.refreshToken
      ? `<div style="margin-top:1.5rem;padding:1rem;border:1px solid #e5e7eb;border-radius:8px;background:#f9fafb"><strong>Optional site-wide sharing:</strong><p style="margin:0.5rem 0">Add <code>GOOGLE_OAUTH_REFRESH_TOKEN</code> to Vercel Environment Variables so all docs visitors share OAuth access without signing in individually:</p><pre style="overflow-x:auto;padding:0.75rem;background:#111827;color:#f9fafb;border-radius:6px">${escapeHtml(tokenSet.refreshToken)}</pre></div>`
      : '';

    return htmlResponse(
      `<!doctype html><html><body style="font-family:system-ui;padding:2rem;max-width:680px;margin:auto;line-height:1.6"><h1>Google OAuth Connected</h1><p>Ask AI on <code>turbo-12f</code> docs is now authenticated via Google OAuth.</p><p><a href="/chat" style="display:inline-block;padding:0.6rem 1rem;background:#bf4520;color:#fff;text-decoration:none;border-radius:8px;font-weight:600">Open Ask AI</a></p>${refreshBlock}</body></html>`,
      200,
      headers,
    );
  } catch (err) {
    const message = err instanceof Error ? err.message : 'OAuth exchange failed.';
    return htmlResponse(
      `<!doctype html><html><body style="font-family:system-ui;padding:2rem;max-width:640px;margin:auto"><h1>OAuth Token Exchange Failed</h1><p>${escapeHtml(message)}</p><p><a href="/api/docs-chat/oauth/start">Try again</a></p></body></html>`,
      502,
    );
  }
}
