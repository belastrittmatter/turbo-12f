import crypto from 'node:crypto';
import {
  OAUTH_STATE_COOKIE,
  getOAuthAuthURL,
  getOAuthClientConfig,
  getOAuthScopes,
  isHttpsRequest,
  jsonResponse,
} from '../../_lib';

export function GET(req: Request): Response {
  const oauth = getOAuthClientConfig();
  if (!oauth.clientId) {
    return jsonResponse(
      req,
      {
        error:
          'GOOGLE_OAUTH_CLIENT_ID is not configured. Set GOOGLE_OAUTH_CLIENT_ID and GOOGLE_OAUTH_CLIENT_SECRET (or GOOGLE_OAUTH_CREDENTIALS_B64) in Vercel Environment Variables.',
      },
      503,
    );
  }

  const reqURL = new URL(req.url);
  const redirectUri =
    oauth.redirectUri || `${reqURL.origin}/api/docs-chat/oauth/callback`;
  const state = crypto.randomBytes(24).toString('base64url');

  const authURL = new URL(getOAuthAuthURL());
  authURL.searchParams.set('client_id', oauth.clientId);
  authURL.searchParams.set('redirect_uri', redirectUri);
  authURL.searchParams.set('response_type', 'code');
  authURL.searchParams.set('scope', getOAuthScopes());
  authURL.searchParams.set('access_type', 'offline');
  authURL.searchParams.set('prompt', 'consent');
  authURL.searchParams.set('state', state);

  const secure = isHttpsRequest(req) ? '; Secure' : '';
  const headers = new Headers();
  headers.set('Location', authURL.toString());
  headers.set(
    'Set-Cookie',
    `${OAUTH_STATE_COOKIE}=${state}; HttpOnly; SameSite=Lax; Max-Age=600; Path=/${secure}`,
  );
  headers.set('Cache-Control', 'no-store');
  return new Response(null, { status: 302, headers });
}
