# Cloud Hosting (Vercel + GitHub Actions + Neon Postgres)

Run `turbo-12f` with zero local machine limits:

- **Vercel (UI + API):** Serves the React SPA from `internal/ui/web/dist` and the Go serverless handler at `api/index.go`. Handles auth, read views, approvals, sign-offs, and dispatches GitHub Actions workers against the same database.
- **Neon Postgres (Single Source of Truth):** Accounts, sessions, conversations, event logs (hash chain intact), evidence, runs, cloud jobs and queued tasks, project snapshots, encrypted project variables, the outbox and metrics all live in one Neon database (`DATABASE_URL`, the pooled connection string). The Vercel function and the worker are stateless: both read and write that database, so they never disagree. Local disk is only scratch (project checkouts, worktrees, caches).
- **GitHub Actions Workers (`.github/workflows/t12-worker.yml`):** Runs `agy` (using the requesting person's own sign-in) for Context Creator turns (`ask`, `answer`, `issues`) as well as `confirm`, `run`, `release merge`, `connect`, `init-project`, and `config`, writing progress to `cloud_jobs` in the database as it goes.
- **Project variables key:** project environment variables are stored encrypted (AES-256-GCM). The master key is `T12_PROJECT_ENV_KEY` (base64 of 32 random bytes), never stored in the database. Set the same value on Vercel and as a GitHub Actions secret.

## Setup with `agy` OAuth (No API Key Needed)

1. Configure the workflow variables and the database secrets on `T12_WORKFLOW_REPO` (`DATABASE_URL` and `T12_PROJECT_ENV_KEY` are read from the environment or `~/.config/t12/env` and sent to GitHub without being printed):
   ```sh
   ./scripts/cloud-setup.sh cone-labs
   ```
   By hand: `gh secret set DATABASE_URL --repo <T12_WORKFLOW_REPO>` and `gh secret set T12_PROJECT_ENV_KEY --repo <T12_WORKFLOW_REPO>`. The worker refuses to start without `DATABASE_URL`.
2. Per-person credentials: runs use the credentials of the person who asked, which each person connects under **Connections** ([hosting.md](hosting.md#your-connections)). Nothing about them goes into the workflow inputs. Add the GitHub App's `T12_GITHUB_CLIENT_ID` and `T12_GITHUB_CLIENT_SECRET` as secrets on `T12_WORKFLOW_REPO` so the worker can refresh GitHub tokens. Step 3 (`T12_GH_TOKEN`) below is only the **factory-wide GitHub fallback**: it takes effect only when the repository variable `T12_SHARED_CREDENTIALS` is `1` (and `T12_SHARED_CREDENTIALS=1` on Vercel). Step 2's `agy` sign-in is never lent to a person's run; it serves only the docs chat, which has no person.
   Export your `agy` Google OAuth tokens into GitHub Actions secrets on `T12_WORKFLOW_REPO` (the docs chat only):
   ```sh
   ./scripts/cloud-setup.sh --agy-oauth cone-labs
   ```
   This uploads `AGY_OAUTH_TOKEN_B64` and `AGY_CREDENTIAL_USER_SCOPE_B64`. If your desktop `agy` keeps tokens in an OS keyring instead of `~/.gemini/antigravity-cli/antigravity-oauth-token`, the script launches a one-time headless `agy` OAuth prompt in a temporary directory and uploads the resulting files.
3. Fallback only: `T12_GH_TOKEN` (GitHub PAT with `repo` and `workflow` scope) as a GitHub Actions secret on `T12_WORKFLOW_REPO`. The Vercel `GITHUB_TOKEN` stays required: it dispatches the worker workflow.
4. Deploy to Vercel:
   - Import the `turbo-12f` repository in Vercel (`vercel.json` configures the Bun build and Go `api/index.go` function).
   - Set the environment variables from `.env.vercel.example` (`DATABASE_URL` and `T12_PROJECT_ENV_KEY` for every environment), including `T12_AGY_OAUTH=1` and `T12_CLOUD_ASK_MODE=worker`.
5. Open your Vercel URL and sign in with `T12_OPERATOR_EMAIL` and `T12_OPERATOR_PASSWORD`.
6. **Sign-up is open.** Anyone can create an account: with GitHub, or with an email address when SMTP is set up (the
   address is proved by a one-time link). Without SMTP, only GitHub sign-up and invites work on a non-local address.
   Requests for access happen only per team; admins see the check code on the team page. See
   [hosting.md](hosting.md#who-can-sign-up).
7. Optional, **Sign in with GitHub**: set `T12_GITHUB_CLIENT_ID` and `T12_GITHUB_CLIENT_SECRET` (and `T12_PUBLIC_URL` to the address people open) on each Vercel environment. The GitHub App settings are in [hosting.md](hosting.md#sign-in-with-github).
8. Recommended, **stored files in Cloudflare R2**: Neon's free plan allows 5 GB of network transfer a month, and pictures
   and transcripts read back from the database were about 40% of it. R2 charges nothing for reads. Create a bucket and an
   R2 API token (Object Read & Write on that bucket), then set the same four values on Vercel (every environment) and on
   `T12_WORKFLOW_REPO` (variables `T12_R2_ACCOUNT_ID` and `T12_R2_BUCKET`, secrets `T12_R2_ACCESS_KEY_ID` and
   `T12_R2_SECRET_ACCESS_KEY`). New files then go to the bucket and only their row stays in Neon; run
   `t12 db move-blobs` once (with the same variables and `DATABASE_URL`) to move the files stored before, then
   `VACUUM blob_chunks`. Without the secret, files stay in the database as before.
9. Recommended, **watch the transfer**: the Usage page and every worker run's summary show the month's Neon transfer
   against the 5 GB allowance, amber from 60 % and red from 85 %. Set `NEON_API_KEY` (a Neon API key; Vercel and the
   `T12_WORKFLOW_REPO` secret) and `NEON_PROJECT_ID` (Vercel and the repository variable) to show Neon's own figure;
   without them it is the factory's own count, which misses reads from outside the factory. When it nears the limit,
   `scripts/db-cutover.sh --from REF --to REF --yes` copies the database into a fresh one and verifies the copy (see
   the header of the script); then point `DATABASE_URL` at the new database.

## Trade-offs & Notes

- **Cold start per Context Creator turn:** With `T12_CLOUD_ASK_MODE=worker`, each `ask` / `answer` / `issues` turn runs on `ubuntu-latest` with `agy`, which takes ~15-30 seconds for runner boot before the SPA's 5-second poller displays the reply. Optional direct API mode (`GEMINI_API_KEY` / `ANTHROPIC_API_KEY` on Vercel with `T12_CLOUD_ASK_MODE=direct`) returns synchronously in a single HTTP request.
- **Image attachments:** `agy` does not support image attachments; leave images unattached when running on `agy`.
- **OAuth token renewal:** If Google revokes or expires the stored OAuth refresh token, re-run `./scripts/cloud-setup.sh --agy-oauth cone-labs`.
- **Moving from the state repository:** `t12 db import --home DIR` loads an old state home (including `cloud/jobs`, `cloud/tasks` and `project-env/`) into Postgres. To carry the old project variables over, set `T12_PROJECT_ENV_KEY` to the base64 of the old `project-env/key` file first. The `state_repo` / `state_branch` workflow inputs and `T12_STATE_REPO` / `T12_STATE_BRANCH` are gone; copy the new `t12-worker.yml` into `T12_WORKFLOW_REPO`.
- **Worker workflow rename:** The workflow input `product` is now `project`, and the action `init-product` is now `init-project`. Copy `.github/workflows/t12-worker.yml` from this repository into `T12_WORKFLOW_REPO` again after you update Vercel.
- **Fewer Vercel deployments:** a free Vercel team allows 100 deployments a day, and a deployment the
  `ignoreCommand` cancels still counts. The app's `vercel.json` runs `scripts/vercel-ignore.sh` as its
  `ignoreCommand`: it skips the build when the push changed none of the app's files since its last deployment, and
  builds whenever it cannot tell. The docs and marketing projects take no git deployments at all: the
  `deploy-sites.yml` workflow deploys each to production only when a push to `main` changes its files (path filter,
  so an untouched project creates no deployment). It needs the repository secret `VERCEL_TOKEN`; run it by hand with
  `gh workflow run deploy-sites.yml` to deploy both.

## Putting a project on the internet

Two ways, both through the worker's one networked step (the build cages stay offline):

- **Their own account.** A person connects Cloudflare (API token with *Workers Scripts Edit*, *D1 Edit* and *Account read*,
  plus the account id) or Vercel (a token, scoped to the team, and the team slug) under Your connections. They are sealed
  like the other connections and reach only the `release-merge` job. Its production step then runs `wrangler deploy`
  (Cloudflare; the D1 database is found or created and its migrations applied first) or uploads the static output through
  `POST /v13/deployments` (Vercel), checks the address answers and shows it on the release. With nothing connected,
  production stays a dry run and says where to connect. The factory cannot open an account for anyone: email
  verification and the terms are theirs to accept, so the page links the sign-up and takes the pasted token.
- **The factory's free test site** ("Try it online for 2 hours"), on the factory's own account: set the repository
  secrets `T12_TRY_VERCEL_TOKEN` or `T12_TRY_CLOUDFLARE_TOKEN` and the repository variables `T12_TRY_VERCEL_TEAM` or
  `T12_TRY_CLOUDFLARE_ACCOUNT` (Cloudflare is used first when both are set; Vercel serves static output only, so a project
  with a Worker/API/database is told it needs its own account). `T12_TRY_DOMAIN` (variable, e.g. `try.turbo-12f.ggff.net`)
  serves a site at `<project>.<domain>` once a wildcard `CNAME *.try.turbo-12f.ggff.net` points at `cname.vercel-dns.com`
  (Vercel; add the domain to the team too) or at the Cloudflare zone; until then the provider's own address is used.
  Limits: `T12_TRY_TTL` (2h), `T12_TRY_MAX_LIVE` (3 across the factory), `T12_TRY_PER_PROJECT_DAY` (3). Set the three limit
  variables on the Vercel function as well, so a click past a limit is answered without a worker run.
  A site is "expired" for everyone after its time; the provider's copy is deleted by the next publish and by a sweep step
  of every worker job (one small database read when nothing expired). Nothing sleeps or polls.

## Async `need-decision` Flow (Human-in-the-Loop)

When an Analyzer or Engineer escalates an ambiguous decision during a cloud run, the worker opens a GitHub Issue tagged `need-decision` on the project repository with `Option A` / `Option B` / `Option C` choices and assigns any configured BA/PM GitHub handles (`decisions.assignees` in `.t12/preferences.json`, or `T12_DECISION_ASSIGNEES`).

- **Instant resume via GitHub Webhook:** Configure a GitHub webhook on the project repository pointing to `https://<your-vercel-domain>/api/webhooks/github` (`Content-Type: application/json`, `Issue comments` event, secret matching `GITHUB_WEBHOOK_SECRET` on Vercel). When a human replies (`Option B`, `A - extra notes`, or a custom decision), Vercel records the answer, closes the issue, and dispatches `t12-worker.yml` (`run --lane <lane> --answer ...`) automatically.
- **Polling fallback:** You can also dispatch `t12-worker.yml` with `action: poll-decisions` to scan open `need-decision` issues for human replies and resume paused lanes.

## GitHub Kanban, Sprint Checkpoints, & Per-Lane PRs

- **Sprint Checkpoints:** Strategist computes dependency-ordered Sprint waves (`Sprint 1`, `Sprint 2`, ...) automatically on routed tasks. Run a single checkpoint incrementally with `t12 run --sprint 1` (or dispatch `t12-worker.yml` with `action: run` and `args_json: {"sprint":"1"}`) so Sprint 1 lands on `staging` for verification before starting Sprint 2.
- **GitHub Kanban & BA/PM Issue Templates:** During cloud runs, the worker syncs GitHub Milestones (`Sprint 1`, ...) and per-lane Issues with Kanban status labels (`status:backlog`, `status:in-progress`, `status:in-qc`, `status:in-review`, `status:blocked`, `status:done`). Commit `.t12/issue-template.md` in the project repo to customize the BA/PM template placeholders (`{{title}}`, `{{story}}`, `{{acceptance_criteria}}`, `{{sprint}}`, `{{lane}}`, `{{request_id}}`, `{{plan_ref}}`, `{{depends_on}}`, `{{notes}}`).
- **Tracked Per-Lane Pull Requests:** Every active or merged lane pushes branch `t12/<request>/<lane>` and opens a PR into `staging` containing `Closes #<issue>` plus its QC and code-review verdict summary.
- **Progress Reports:** Dispatch `t12-worker.yml` with `action: progress-report` (optionally `args_json: {"comment_issue":"<plan-issue-number>"}`) to aggregate open/merged PRs and issues by Sprint into Markdown and store the snapshot in the database (files scope `reports`).

## Chat in its own Neon project (optional)

Set `T12_CHAT_DATABASE_URL` (the pooled connection string of a second Neon project) on Vercel or the UI host and the conversation chat keeps working when `DATABASE_URL` is down or over its quota:

- The transcript (what people write, the factory's replies and questions) is copied into the chat database each time a conversation page loads. Reading a conversation, and writing in it, then works from the chat database alone for people the factory database confirmed in the last 6 hours (it keeps a hash of their session, never the cookie). Everything else on the site needs `DATABASE_URL`.
- A message written while the factory database cannot be reached is saved in the chat database, shown in the conversation as queued, and handed to the factory once, when it answers again. Pictures and starting a new conversation still need the factory.
- Without `T12_CHAT_DATABASE_URL` nothing changes: the chat lives in `DATABASE_URL`.

Setup: create the Neon project, set `T12_CHAT_DATABASE_URL` where the UI runs (the worker does not need it), run `t12 db migrate` (it migrates both databases) and `t12 db copy-chat` once to copy the existing transcripts; both are safe to repeat.
