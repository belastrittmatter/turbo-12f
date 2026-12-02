---
name: integrations
description: Connect a project to third-party software (Google, GitHub, LinkedIn, Slack, Stripe, any REST API or webhook) with secrets kept server-side and every call faked in tests. Use whenever the brief has an Integrations section.
---

> **Factory note (written for the Engineer).** SOURCE: written for the factory; the provider facts are each vendor's public developer documentation. The brief's **Integrations** section is the contract: its providers, auth types, environment variable names and routes are decided, so use exactly those names. Your cage has no network and no real key, so every test runs against a fake. The person adds real keys later in the project's Environment settings; the factory sets them on the test site and the live site.

# Integrations

## The pattern, for every provider

1. **One thin client module per provider** (`src/server/integrations/<provider>.ts`). It exports an interface (`GoogleClient`: `exchangeCode`, `getProfile`, ...) and a factory `createGoogleClient(env)` that returns the real implementation. Nothing else imports the vendor's endpoints or SDK.
2. **A fake beside it** (`<provider>.fake.ts`) implementing the same interface with canned answers, plus a way to make it fail (expired token, 401, 429, timeout). Unit tests and the e2e scenarios use the fake only. The factory's tests have no network: a test that reaches the internet fails.
3. **Choose the implementation in one place** (`src/server/integrations/index.ts`): the real client when every required variable is set, the fake when running tests (`NODE_ENV=test` or the e2e server). If a variable is missing outside tests, answer the route with a plain "this is not set up yet" page or JSON error that names the provider, never a stack trace and never a crash at import.
4. **Secrets stay on the server.** Read them from the Worker's `env` (or `process.env`) inside server code only. Never send one to the browser, never put one in a `VITE_`/`PUBLIC_` variable, a log line, an error message, a test fixture, a snapshot or a committed file. Use obviously fake values in tests (`test-client-id`). Add the names, with empty values, to `.env.example`; never create a `.env` with values.
5. **Every outbound call goes through one `http` helper**: a timeout (10 s), at most 2 retries with backoff on network errors, 429 and 5xx only (honour `Retry-After`), never on other 4xx, and a typed error that carries the status but never the request headers or body.
6. **Tests prove behavior**: the callback stores a session and rejects a wrong `state`; the webhook accepts a good signature and rejects a bad one; the client retries a 503 once and gives up on a 401. Assert what a person or the provider would see, not that a mock was called.

## OAuth 2.0 (Google, GitHub, LinkedIn, Slack sign-in)

- Routes: `GET /api/auth/<provider>/start` redirects to the provider; `GET /api/auth/<provider>/callback` (or the route the brief names) finishes. Build the redirect URI from the request's own origin, so the test site and the live site each use their own address.
- Authorization-code flow with **PKCE** (`code_challenge_method=S256`) and a random `state`. Keep the verifier and state in an `HttpOnly; Secure; SameSite=Lax` cookie with a 10-minute life; compare `state` in constant time; delete the cookie on use.
- Ask for the fewest scopes the brief needs. Store the provider's user id and the tokens server-side; refresh on expiry; never put a token in a URL.
- **Google**: `https://accounts.google.com/o/oauth2/v2/auth`, token at `https://oauth2.googleapis.com/token`, scopes `openid email profile`, plus `https://www.googleapis.com/auth/spreadsheets`, `.../drive.file` or `.../calendar.events` only when the brief names Sheets, Drive or Calendar. Verify the ID token's `iss`, `aud` and `exp`. Variables usually `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`.
- **GitHub**: OAuth app (`https://github.com/login/oauth/authorize`, token at `https://github.com/login/oauth/access_token` with `Accept: application/json`) or a GitHub App when the project acts on repositories. REST at `https://api.github.com` with `Accept: application/vnd.github+json` and `X-GitHub-Api-Version`. Page with the `Link` header; respect `x-ratelimit-remaining`.
- **LinkedIn: official APIs only.** Use **Sign In with LinkedIn using OpenID Connect** (`https://www.linkedin.com/oauth/v2/authorization`, token at `https://www.linkedin.com/oauth/v2/accessToken`, scopes `openid profile email`, user info at `https://api.linkedin.com/v2/userinfo`). Anything beyond that (posting, company pages, member data) needs a LinkedIn product the account owner has been approved for; build it against the fake and say so in the final summary. **Never write a scraper, a headless-browser script, a profile or search crawler, or a login automation for LinkedIn or any site whose terms forbid it.** If the brief asks for data the official API does not give, build the nearest allowed path (a file the person uploads, links they paste) and raise a question instead of scraping.
- **Slack**: OAuth v2 install (`https://slack.com/oauth/v2/authorize`, token at `https://slack.com/api/oauth.v2.access`) or a bot token in `SLACK_BOT_TOKEN`. Call `https://slack.com/api/<method>`; Slack answers HTTP 200 with `ok: false`, so check `ok` and map `error`. Verify incoming events and commands with the signing secret: HMAC-SHA256 over `v0:<timestamp>:<raw body>`, compare in constant time, refuse a timestamp older than 5 minutes.

## Webhooks (Stripe and every provider that calls you)

- Read the **raw body** before any JSON parsing; the signature covers the exact bytes.
- **Stripe**: header `Stripe-Signature` (`t=<unix>,v1=<hex>`); expected = HMAC-SHA256 of `<t>.<raw body>` with `STRIPE_WEBHOOK_SECRET`; compare in constant time; refuse a timestamp more than 5 minutes off. Answer 400 on a bad signature, 200 quickly on a good one. Handle each event id once (store it) because Stripe retries. Create payments with the secret key `STRIPE_SECRET_KEY` on the server (Checkout Session or Payment Intent) and send only the session id or client secret to the browser. Start with test-mode keys; the test fake needs no Stripe account.
- Route as the brief says (default `/api/webhooks/<provider>`). The webhook route skips cookie sessions and CSRF checks and relies on the signature alone.
- The fake for a webhook is a test helper that **signs a payload with a test secret** exactly as the provider does, so the real verification code runs in the test.

## Generic REST API (API key or token)

- Base URL from configuration, key in the environment variable the brief names, sent in the header the vendor documents (`Authorization: Bearer ...` or a custom header), never in a query string.
- Validate every response with a schema before using it; treat the vendor's JSON as untrusted input. Surface a vendor outage as a clear "service unavailable" state in the UI, not a blank page.
- Cache or debounce reads when the vendor rate-limits; never loop on a failing call.

## Done means

- The route works with the fake from a clean checkout with no environment variables set, and says what is missing when run for real without them.
- A search of the diff for the variable values, `Bearer ` literals and vendor secrets finds nothing; the names appear only in the client modules, `.env.example` and tests that use fake values.
- The final summary names each provider, the routes added, and the variables the person must set.
