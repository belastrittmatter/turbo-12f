# Changelog

Releases of [huyle-gradion/turbo-12f](https://github.com/huyle-gradion/turbo-12f).
Versions follow [Semantic Versioning](https://semver.org/); before 1.0 a
breaking change bumps the minor number. The run record's shape is
`Version` in `internal/model`. Questions go to huy.leminh@gradion.com,
security reports as [`SECURITY.md`](SECURITY.md) describes.

## Unreleased

### Breaking

- Team roles are Admin, PM, BA, Developer and Client (migration 0020 maps owner, member/editor, viewer, client);
  the Operator flag grants nothing inside a team, and a hosted sign-up never becomes Operator.
- agy and omp are personal: a run uses only its starter's own, never a teammate's or the factory's shared ones.
- Anyone starts or connects a project in their own team (a personal one if they have none) with their own GitHub;
  `POST /api/projects` and `GET /api/github/repos` are open to every signed-in person.
- Unique handles checked as you type; pictures for people and teams (`users.avatar`, migration 0012,
  `POST /api/account/avatar`, `POST /api/t/{team}/icon`, `GET /api/avatar/{sha}`, `GET /api/people`).
- Runs use the requesting person's own GitHub, agy and omp connections; factory-wide credentials only with
  `T12_SHARED_CREDENTIALS=1`. Copy the new `t12-worker.yml` and grant the GitHub App repo permissions (hosting.md).
- Postgres (`DATABASE_URL`, Neon) is the only source of truth: runs, events, evidence, accounts, roles, approvals, UI
  and cloud state; `<home>` is scratch. Import an old home once with `t12 db import --home DIR`.
- The cloud state repo (`ghstate`, `T12_STATE_*`, `state_repo`/`state_branch`) is gone; the Vercel function and worker
  share the database. The worker job runs in GitHub environment `production` or `staging`: set `DATABASE_URL` on each.
- Project variables are `project_env_vars` rows sealed with `T12_PROJECT_ENV_KEY` (base64 of 32 bytes), not a key file.
- FactoryBench events go through the `outbox` table; `fbreport.NewSender` takes the database client.
- `approvals` functions take `record.Home`; sandboxed guard hooks reach the table through a per-session bridge.
- `t12-container` serves the database to the cage over a unix-socket broker; the cage keeps `--network none`.
- Web pages make a bounded number of database round trips (event and blob caches, stamped `ui-home-summary`
  documents); `T12_UI_SUMMARY_STORE=off` turns the stored summaries off.
- Sign-up is open (GitHub, or email proved by a one-time link); asking an Operator for factory access is gone
  (`/api/access/*` approve/deny, `/api/signup/cancel`, `access_pending`; migration 0009).
- The Observer profile is three questions plus optional rules and learns from the person's own answers; only
  confirmed items are used (`/api/account/learned`). Writing, visual and audience fields are gone.
- Teams have a `client` role; a project's view follows the viewer's team role, and the client/factory switch is gone
  (`/api/account/audience`, `audienceView`). `T12_OPERATOR_EMAIL` promotes an account that already exists.
- `product` is now `project`: flags (`--project-dir`), `/api/projects`, JSON keys, `.t12/product.json` to `config.json`;
  run records are `Version` 8.
- Must-haves are goal, users, pages, core journey, look and what is out (no `acceptor` must-have). Catalogues:
  `web-blog` 3 (no `pages` default), `web-app` 2, `desktop` 2; `pages` and `look` need a `recommended`.
- Who accepts follows the request: a team project's owners, members and Operators; a client only their own requests;
  otherwise the opener. `t12 confirm --acceptor` still records who confirmed.
- An automatic `rolled-back` row in `<home>/artifacts/<product>/promotions.jsonl` had `tree` and `previous` swapped. In
  each one whose `detail` is not "rolled back by SRE after an alert", swap them before promoting again. (#187)
- Config proposals now keep their repo. Reject proposals made before and set the value again: they show on no page and
  approving one fails. `t12 config approve` no longer takes `--repo`. (#187)
- The web-blog cage image is `t12-web-blog:2`. Rerun `factory/scripts/setup.sh` to build it; an existing product keeps
  the image its `cage_image` names. (#187)
- `scripts/setup.sh` exits 1 after `Done.` when a unit test failed. (#187)
- `scripts/setup-macos.sh` is now `scripts/setup.sh`, for macOS and Linux. (E1)
- QC replaces the gates stage, review phase and integration tier (ADR 0002): phase `qc` runs static, verification,
  review. `t12 gate`, `t12-tia`, the integration tier and its keys are gone.
- `gates` is renamed `static` in profiles, products and tasks (a file still saying `gates` is refused); an entry is
  `{name, command}`, and `reruns`, `advisory`, `when`, `tier`, `base_check` are gone.
- Review is two roles, `reviewer-bugs` and `reviewer-quality`, and both must approve; `reviewer` is gone. `t12 board`
  rows carry `qc_step` and `static_passed` (was `gates_passed`).
- `final` runs a mutation check on changed Go lines (30 mutants or 60 s CPU); a surviving mutant sends the run back to
  red in `mutant` mode.
- The factory is rewritten in Go; the Python code is gone. Build with `cd factory && go build -o bin/ ./cmd/...`; the
  runner is `bin/t12-runner`, other adapters run as `bin/t12-adapter NAME`.
- Run records are `Version` 7; commands refuse runs written by the Python factory (3), a Go build before products (4) or
  version 5. Stop the run and rerun `t12 prepare --supersede`.
- Profiles are version 3: `test_command` and `test_globs` are gone; name `tiers` (`unit`, `e2e`), `test_build_command`,
  `test_report`, `build_timeout_s`, `qc_timeout_s`. A version 2 profile needs only `version` changed.
- A profile may declare `products`, and then every task must name one; per-product keys are refused at the top level. A
  profile without `products` works as before.
- The unit tier is killed at 10 s: `prepare` refuses a profile whose unit tier is slower on the base commit, and an
  over-limit run is a `-slow` refusal that costs an attempt.

### Security

- `templates/web-react` pins `cross-spawn` to `^7.1.2`: 7.0.6 (via eslint and Stryker) carried a critical advisory
  that failed every new project's red-team release check.
- Override `@stryker-mutator/core` transitive `minimatch` (`^11.0.8`) and `qs` (`^6.16.2`) ranges in
  `templates/web-react` so bootstrapped products ship without known `osv-scanner` or Dependabot advisories. (#238)
- An agy worker session no longer shares the operator's `~/.gemini/antigravity-cli`; it gets its own directory with a
  copy of `settings.json`, so agy cannot delete operator plugin data. (#88)
- An agy worker refuses to start when the checkout has a top-level `.agents` entry, and workers cannot change
  `.agents/`. Move it or use `--harness omp`. (#87)
- Agent commands of the redesigned roles run in a per-lane Docker cage (no network, capabilities dropped); a session
  without a lane cage refuses to start. (#111, #112)
- The credential probe reads a canary in the operator's real home, so it can fail; it used to check an empty HOME. (#33)
- Red team's secret scan uses only the factory's gitleaks config, so a lane's own `.gitleaks.toml` or `.gitleaksignore`
  cannot hide a secret.

### Added

- Report a problem (account menu, command menu, blocker and error cards): what went wrong, the goal, an optional fix
  and pictures; Operators triage them on a Feedback page (`T12_FEEDBACK_DATABASE_URL`, pictures in R2).
- People page: one list with role chips, role change for admins and what each role may do; chat says why it is off.
- `web-3d` project kind (react-three-fiber, scene pauses for checks) and `freeform`, chosen when no other kind fits.
- A stopped part opens with one plain sentence and Try again; technical details and "Ask why" chat sit below it.
- Chat can live in its own Neon project (`T12_CHAT_DATABASE_URL`): it reads and queues messages while the factory
  database is down; `t12 db copy-chat` copies existing transcripts.
- Specs list third-party integrations; their keys become required project variables, a missing one is an amber need,
  and the `integrations` skill builds on official APIs only (scraping is refused).
- Environment settings show each integration's status, callback URLs and where to get keys.
- Usage and each worker run show the month's Neon transfer, amber from 60 % and red from 85 % (`t12 db-usage`).
- `scripts/db-cutover.sh` copies the factory's database into a fresh one and verifies counts, sequences and schema.
- Stored files can live in Cloudflare R2 (`T12_R2_*`, migration 0019): only their row stays in Neon, whose 5 GB month
  they ate; `t12 db move-blobs` moves the older ones; a caged `t12` reaches the bucket through its broker.
- Each cloud run's summary shows its database transfer by statement (`T12_DB_TRACE` names the trace file), so a run
  that eats Neon's 5 GB month says which query does it.
- Connect your own Cloudflare or Vercel account under Your connections: the release's production step then deploys
  for real and health-checks it; with none connected production stays a dry run and says where to connect.
- "Try it online for 2 hours": a free test site on the factory's account (`T12_TRY_*`), 3 live at once and 3 a day
  per project, swept on the next publish or any worker job; migration 0018, worker action `try-publish`.
- Usage shows the database transfer for today and the month against the plan's 5 GB, and the calls made today.
- `scripts/neon-archive.sh` copies an old Neon database to this machine and serves it locally, so old runs stay
  readable without spending a live database's transfer.
- Conversations run the `team` flow by default: Tech Lead plans, Developer builds, QA tests, screens and reviews in
  one step, DevOps merges. On the same request it cost half of `classic`; set `flow` to `classic` to keep it.
- Parts by step draws each part as a track with attempt counts and a kerb on stopped steps; "Deploy check" is now
  Pre-deploy.
- Models and reasoning sorts by any column and filters by role, model or harness; highest cost comes first.
- The before/after viewer pans and zooms in sync, takes pinned comments and files them as a project issue.
- Simple or Detailed stays as chosen while moving around and after a reload.
- Every issue the factory opens is labelled `t12:factory`; task issues open while a run works and follow their lane
  (paused lanes go to `status:blocked` with one reason comment), not only after it ends.
- The board shows the factory's own issues (`t12:factory`) in the column of their `status:*` label; an Editor marks a
  Backlog task ready (`t12:ready`) for the factory to collect. The board syncs GitHub every 15 s while work runs.
- agy connection: choose a Google Cloud project (and location) so a Google sign-in runs on that project's Gemini
  Enterprise licence instead of the personal one; the Connections page names the licence in use.
- A conversation needs a connected AI (agy or omp) and a new project needs your own GitHub (409 otherwise, with a
  Connect button in the UI); shared factory credentials stand in for Operators only.
- Profile pages at `/u/<handle>` (bio, teams, pinned projects) with a GitHub-style activity heat map and feed, and a
  team heat map on `/t/<team>` (`/api/people/{handle}[/activity]`, `/api/t/{team}/activity`).
- Connections are agy (Gemini key or Google sign-in) and omp (Anthropic/OpenAI keys or sign-in); sign-in files show
  their path to copy and the keys that open hidden folders; last use, a test, [security](docs/connections-security.md).
- The board is the working surface for team and clients: tickets (**N**) become Backlog cards and GitHub issues; the
  team starts, answers, retries and signs off from a card; clients file and comment but never start runs.
- Mock UI in Dark, Light and Project colours; every family (app, blog, landing, portfolio, shop, countdown, game)
  shares one type, spacing and hairline scale (`design/mock-templates.md`). The viewer closes on Esc.
- Per-user connections (GitHub App user token, agy, omp) under "Your connections", sealed per person
  (migration 0010); runs carry only a per-run reference that the worker resolves.
- Marketing site in `site/` (Astro, React islands, Tailwind v4 on `design/tokens`) with an animated factory run and a
  browser demo of the Context creator; its own Vercel project, root directory `site`.
- Sign in with GitHub via one GitHub App (`T12_GITHUB_CLIENT_ID`, `T12_GITHUB_CLIENT_SECRET`); link it in Settings.
  Setup in `docs/hosting.md`.
- Metrics: agent spans, human waits and sloppiness samples in Neon, a Gantt timeline on the overview, and a monitor on
  `/usage` and `/p/:project/analytics`. Definitions in `docs/metrics.md`.
- Database tests run on local PostgreSQL through `t12-neon-local`, a stdlib shim of Neon's `POST /sql`:
  `scripts/test-db.sh start` prints `T12_TEST_DATABASE_URL` and `T12_DB_ENDPOINT` (see CONTRIBUTING.md).
- Client view and factory view on project and conversation overviews, chosen by role and switched in the top bar.
  Inbox items carry `kind` and `lane` so decisions are answered in one click.
- `internal/db` talks to Neon Postgres over its HTTPS SQL API (stdlib only), with versioned migrations and
  `t12 db migrate|status|import --home DIR`; `DATABASE_URL` is required (ADR 0005).
- Vercel Web Analytics page views on Vercel builds (`VITE_VERCEL_ANALYTICS=1` in `scripts/vercel-build.sh`); the
  function runs in `sin1`, next to the Neon database.
- Project board at `/p/:project/board` (Backlog, Implement, Verify, Done), synced both ways with GitHub issues; moving
  a card to Implement starts the factory. `GET|POST /api/p/{project}/board...`
- Project pages at `/p/:product/{deployments,ci,logs,analytics,env,storage,usage,settings}`; `/preferences` redirects to
  settings. Routes `GET /api/p/{product}/{deployments,ci,logs,env,storage,usage}` and a project cache cleanup.
- Per-project environment variables, sealed with AES-GCM under `<home>/project-env/key` (0600) and never read back.
  Set per environment, they reach runs (development), previews and the deploy step (production); output is scrubbed.
- Add cloud hosting mode on Vercel (`pkg/cloudapi`), GitHub Actions (`agy` OAuth), draft repo confirmation,
  interactive 1-by-1 chat questions, Mock UI preview, Usage dashboard, SWR cache, and GitHub issue sync.
- Mock UI picks a template per request (countdown, landing, mobile-app, game, portfolio, blog, ecommerce, dashboard),
  opens in a sandboxed full-screen viewer, and takes pinned comments that the factory redraws from.
- Team page has Overview and People tabs: invite by email or `@handle`, revoke invites, change roles, remove members.
- After onboarding a user with no team is asked to set one up (create, then invite; skippable) at `/welcome/team`.
- User Settings edits name and handle, lists teams and projects, signs out other sessions and deletes the account
  (`POST /api/account/delete`); refused for the only owner of a team with members or the only Operator.
- The Connections page is a responsive card grid (four per row on wide screens) with the same layout per provider.
- `t12 ui` sidebar follows where you are (home, project, conversation, with Evidence and Settings drill-ins); the top
  bar has a project switcher, search, `+ New Project` and notifications; the breadcrumb and tab strip are gone.
- Conversation pages moved to `/c/:id/overview|evidence/*|signoff|settings/*`; old tab URLs redirect.
- Conversation rows can be renamed, pinned, archived, restored and deleted
  (`POST /api/c/{id}/rename|pin|archive|delete`).
- Polish sidebar navigation & search, harness/model availability, notification read/remove, redesigned Observer
  drawer & page, archive/delete project controls, People & teams comboboxes, and user Settings. (#465)
- Add dedicated `/chat` assistant workspace, upgraded chat UI with tables/copy/threads, `/agents.md` route, and
  `/docs/reference/llms-and-agents` reference page (`factory/docs-site/`). (#463)
- Add docs-grounded Fumadocs chatbot (`t12 ui --serve-dir` `/api/docs-chat` SSE API on Gemini 4 Hydrogen medium)
  paired with a themed Optics corner chat bubble (`factory/docs-site/`). (#380)
- Add `.github/pull_request_template.md` with problem-first lead, screenshots, repro steps, and verification. (#394)
- Add guided onboarding and Operator setup (GitHub/agy/omp/Claude), profile wizard, repo-backed product workspaces,
  per-product permissions, sidebar/composer redesign, and scoped Observer targets. (#451)
- Hidden functional checks (`t12-bench grade`), multi-repeat `pass@k`/`pass^k`/IQR summaries (`baseline.sh`),
  brownfield adopted-repo fixtures, and multi-issue reversal bench tasks. (#457)
- Per-role golden eval suite (`t12 eval run`), LanePlan handoff seam checks (`t12 eval seams`), and
  verified incident-to-fixture capture (`t12 eval capture`). (#457)
- Harden `web-react` starter with shared Zod post schemas, central Hono error handling, and type-checked async ESLint
  rules. (#458)
- Support adopted Effect-TS repositories in stack detection, stack-scoped code review, Deslop, and Red team route
  discovery. (#458)
- Track check coverage (`ran`, `skipped`, `noop-true`) across QC, gates, release, scorecards, and FactoryBench. (#453)
- Extend guards to Python/Rust/multi-lockfile repos, fix Deslop/catch-rate loops, cap agy tokens, and record agy
  tool calls, numbered transcripts, role model overrides, and auto-outcomes. (#455)
- Up to 5 updatable GitHub issues per repo (`t12 repo issues`, `t12 request issues`, `t12 ui` picker); Context creator
  asks clarifying questions when issue inputs leave requirements incomplete. (#319)
- Support agy inside Docker (`t12-agy-config`, `t12-agy-gemini` volumes), OAuth or API/ADC auth, and worker
  credential forwarding; confine read-only roles to their worktree (`confine: true`). (#317)
- Connect and maintain existing GitHub repositories via `t12 repo auth|list|connect`, `t12 ask --repo`, and `t12 ui`
  repo picker (searchable dropdown + URL paste), staging non-destructively on existing codebases. (#316)
- Support Colima (`auto`, `docker`, `colima`) across the container stack, scripts, LaunchAgents, and Go clients. (#299)
- Context creator image attachments across `t12 ui` (picker, drop, paste), `t12 ask --image`, and multimodal harnesses
  (`omp`, `claude`; explicit refusal on `agy`), validated via magic bytes and stored as immutable artifacts. (#303)
- `t12 ask --issue` and `t12 ui`: import GitHub issues (`owner/repo#N` or URL); `--source` keeps offline bench refs.
  (#304)
- Offline No AI Slop Manifesto principles across Deslop, Code review, prose checks, release summaries, and
  scorecards: unrun/failure warnings, recurring guardrail proposals, and outcomes-first UI. (#302)
- Portable Docker Compose stack with Tailscale sidecar, multi-stage Dockerfile, and container auto-updater. (#290)
- Idle-safe auto-updater scripts, `active.lock`, `T12_CONTAINER_USER`, and `t12-ui` `admin.sock` drain/status flags.
  (#288)
- `t12 ui` and `t12 access`: email+password sign-in, Tailscale auto-login with alias linking, and default home
  `~/t12/home` (`T12_HOME`). (#246)
- Command approvals reach the request's log as `approval-asked` and `approval-decided` (outcome, `by`) when their
  session ends, and FactoryBench reports each as its own `human.waiting` and `human.resumed`. (#262)
- Developer docs site in `factory/docs-site/` built with Fumadocs (25 Diataxis pages, 15 animated diagrams, `llms.txt`,
  CI check), and `t12-mutate` skips `go.mod`-ignored dirs and `node_modules` when copying the module. (#213)
- `t12 ui`: live auto-focus pipeline diagram on Progress and Overview preview with zoom, fullscreen, drawer and SSE.
  (#226)
- `t12 ui`: an Operator switches the factory-wide mode (Request Review, Default, Auto, Turbo, as `T12_AUTONOMY`);
  in Request Review each shell command an agent runs waits for its acceptor's or an Operator's OK. (#216)
- `t12 ui`: the Observer, an AI an Operator switches on, answers, confirms, approves, retries, signs off and releases in
  their place, and logs each decision's options and reason in `<home>/observer/log.jsonl` and Decisions. (#216)
- `t12 ui`: people ask for access on the sign-in page and an Operator approves them on Access, by a check code; on a
  local server the first sign-up is the Operator. Chat can pause, resume and stop the factory's work. (#212)
- `t12 ui`: an Operator chooses the agent harness and model new work runs on (Agent, on Requests); a product keeps the
  agent it was made with. (#211)
- Preference `autonomy.level` (review, default, auto, turbo): more tries, step retries, factory-answered questions,
  or an OK for every part. (#198)
- UI: a product page (`/p/<product>`) totals time, tokens and cost over all its requests, with working time apart
  from waiting. (#198)
- UI: Overview and Progress show the model and the reasoning level each role used, and a request's full first message
  shows on hover over its title. (#198)
- UI: a "We need you" card tries a stuck part again with a note, approves or sends back; an Operator builds any request.
  (#198)
- Architecture diagrams: 19 self-contained HTML pages in `docs/diagram/`, checked against the code and the v2 design.
- Walking skeleton of the redesigned factory (S1-S13): `t12 ask`, `confirm`, `run`, `request` and `config` on a
  per-request record; `run` drives a lane to a release PR.
- The Analyzer (D1, #127): one session answers `analyzer_plan`, a script refuses an invalid plan, and a bug needs a
  repro test that fails on base.
- Strategist routing (D2, #128): tasks by type and `depends_on`, each in its own lane; rules route a failed step to a
  fix attempt or a rethink.
- Retry tokens and Problems (D3, #129): a repeated root cause becomes a Problem pausing that task and its dependants.
- Bug triage (D4, #130): bugs carry a severity (`sev-1` to `sev-3`) and a cause class; reports gain a Quality section.
- Mutation testing in QC (D5, #131): `commands.mutate` mutates changed lines, and each new test file must kill a mutant.
- QC E2E (D6, #132): each scenario is a read-only `e2e/features/<capability>/<id>.feature`; a new scenario must fail on
  base. Image `t12-web-blog:1`.
- The spec gate (D7, #133): lint rules `vague`, `tbd`, `error-scenario`, `source-turn` and a judge; `confirm` refuses
  until the exact draft passes.
- Default catalogues (D8, #134): `web-app` and `desktop` join `web-blog` v2; `t12 ask --type TYPE` picks one.
- Parallel lanes (D9, #135): ready tasks run in their own lanes under `capacity.agent_slots` and `capacity.check_slots`.
- Merge queue (D10, #136): overlap logging, `capacity.overlap: wait`, `capacity.quiet_window_s`, one dry-run per staging
  tip, and bisecting a failing tip.
- Code review (D11, #137): script checks (`unrequested`, `invented-dependency`) and a read-only reviewer
  (`code_review`).
- merge_policy (D12, #138): a lane matching `data-loss`, `auth`, `licence` or `delivery` parks until `t12 approve`.
- Deslop (D13-D14, #139, #140): nine script rules (`factory/deslop/typescript/rules.json`) and a read-only agent pass;
  findings are `should-fix` until a person promotes a rule.
- Red team scripts (D15, #141): gitleaks, offline osv-scanner and a cross-site POST probe; only a secret blocks.
- Red team security test (D16, #142): on `auth`, `input` and `data` lanes a session checks the app with curl; only a
  reproduced recipe blocks.
- UI check (D17-D18, #143, #144): glossary terms can be screens; the `ui-check` step blocks differences from base that
  the plan's `screens` do not predict.
- Request report and lane summary (D23, #149): `t12 request report` (plain, `--detailed`, `--lane L`) renders from the
  record; the release PR body is that report.
- Decision outcomes and scorecard (D24, #150): `t12 outcomes` and `t12 scorecard [--days 30] [--json]`; crossed
  thresholds write proposals.
- Strategist agent (D25, #151): a read-only session routes unmatched findings; the Operator decides rule proposals with
  `t12 rules list|approve|reject`.
- Configuration as commits (D28, #154): `t12 config set --key K --value V --by NAME --why TEXT`; safety keys wait for
  `t12 config approve`.
- Skills per role (D29, #155): `factory/skills/map.json` pins skills by sha256; the project gate refuses a changed one.
- `T12_UNIT_LIMIT_S` (1 to 300 s) raises the unit-tier limit on a slow host; QC's report names the limit and its source.
- The person's verbs (D31, #157): `t12 status`, `report`, `decisions`, `change` and `watch`.
- Library docs through a context7 forwarder (D30, #156): agy sessions get two docs tools only; `tools.docs: off`
  disables.
- `t12 ui` server and access (D33, #159): `t12-ui` binds to localhost; Operators and Members sign in by single-use links
  (`--bootstrap`, `T12_SMTP_*`).
- `t12 ui` tabs (D34-D36, #160-#162): Conversation, Request, Decisions, Report, Acceptance, Loop trace, Preferences;
  actions run `t12 ... --by <email>`.
- `t12 ui` Release tab (D37, #163): the gate, screens before and after, sign-off, Hold back and Release buttons, and a
  "Needs you" inbox.
- `t12 ui` Build it and Open the blog buttons on a confirmed request (`t12 run`; `t12 preview` on `T12_PREVIEW_PORT`,
  default 8800).
- Bug-bash page (E8, #176): testers mark `uat.md` steps (`t12 bugbash mark|report`); a fail opens a bug request, and
  Sev-1 or Sev-2 bugs hold the gate.
- From clone to a running factory (E1-E3, #169-#171): README steps, one credentials file `~/.config/t12/env`, and the
  `docs/hosting.md` and `docs/smtp.md` guides.
- Deliverables index and UAT script (E6-E7, #174, #175): `srs.md` ends with a deliverables table, and every change gets
  a generated `uat.md`.
- `scripts/evaluation-profile.sh HOME PRODUCT_DIR [PORT]` (E5, #173) sets `merge_policy.mode: auto` and `qc.explorer`.
- `docs/handover.md` (E11, #179) for whoever runs the factory next.
- Production promotion by tree hash (D19, #145): `t12 promote --request R` deploys the kept staging artifact and rolls
  back on a failed health check.
- A generated CI workflow (D20, #146): the bootstrap commits `.github/workflows/ci.yml` running the gate commands.
- SRE (D21-D22, #147, #148): `t12 sre watch` judges a window (down, incident fingerprints); `t12 sre triage
  [--rollback]` classes a failure.
- The release PR (D26, #152): checks per tree hash and a gate `t12/release-gate`; `t12 release signoff|hold|gate|merge`,
  `t12 run --release`.
- A failed release check is bisected over lane merges and fixed in a part `<lane>-rf<n>` at the Analyzer.
- QC explorer (D27, #153): with `qc.explorer: true` an agent walks a release in Chromium; reproduced findings count.
- `scripts/setup.sh` serves macOS and Linux (E1), stays on the checked-out branch and needs no agy sign-in with
  `T12_HARNESS=omp`.
- `T12_HARNESS`, `T12_MODEL` and `T12_OMP_PROFILE` in `~/.config/t12/env` choose the agents' harness, model, omp
  profile.
- `t12 preview` serves a product branch (default `main`) in its cage image, one container per product and port.
- A request on an existing product: `t12 ask --product-dir DIR` builds on its confirmed changes (new ids).
- Requirements can keep existing behavior (`**Keeps:** existing behavior`); they skip the fails-on-base check.
- The next conversation on a product opens with its paused work, so a new request can finish it.
- `t12-cc`, the Context creator v0 (`docs/factory/context-creator.md`): `start`, `reply`, `resume`, `chat`, `poll`,
  `confirm`, `archive`; it can run on a GitHub issue.
- macOS 26 or later is a supported platform with Docker as its sandbox; `auto` picks Docker or `prepare` refuses.
- `t12 repair --task-id ID` recovers a run after a kill with a `recovered` event (C69).
- The bench compares turbo-12f with a baseline Claude Code session on the same tasks; it moved to ConvoRelay-bench.
- A surviving mutant can be answered `mutant_equivalent {reason}` (P31); reviewers judge each claim.
- Engineer mode `deep` (key `engineer`, default `tdd`): one `engineer` worker replaces analyzer, red, green, refactor.
- A product must commit a verify skill (D13); the verifier worker (D12) drives it as QC step `verifier`, and both
  reviewers run at once (D14).
- `t12 qc` runs the static checks and e2e tier on the candidate in the sandbox; `deliver` needs QC to pass.
- `t12-mutate new-tests -base REF` and the `new-tests-kill` CI job (D18): a Test function a change adds must kill a
  mutant.
- `test_report: "go-json"` and `"vitest-json"` count failing tests for the red check.
- The root profile declares the products `factory` and `chatbridge`, takes tasks from Asana and delivers through GitHub.
- A `factory` CI workflow runs build, vet and the test tiers on Ubuntu and macOS; `t12 profile-check --repo DIR`
  validates a profile.
- `docs/rules.md`: one row per protection the factory claims, split into checks and judgments.
- New web products start from `templates/web-react`: React on Optics (Base UI), Sonner, Vaul, cmdk, NumberFlow, motion
  effects; Roboto, Instrument Serif, Geist Mono. Engineer pins `frontend-design`, `pick-ui-library`; default `fonts`.
- UI check flags a screen with no stylesheet (blocking when the lane made or changed it) and one wider than the
  screen (should-fix); the capture hook records both per shot.
- Catalogue default `visual-baseline` (web-blog, web-app): shared styles, no sideways scrolling at 375 px, and a
  visible focus outline.
- Every agent session of the new core logs a `session` event: harness, model, times, status, turns, tokens and cost
  per model (no cost when the harness reported none) and tool calls, read from omp's stream. (#200)
- `t12 ask --issue owner/repo#N` opens a request from a GitHub issue. (#201)
- Claude Code is a third harness of the new core (`T12_HARNESS=claude`, `internal/ccrpc`); it needs its own
  `CLAUDE_CONFIG_DIR`, and a PreToolUse hook runs the omp guard's `decide()` and cages Bash calls. (#202)

### Changed

- The overview runs Progress, Map, Needs you, Parts, Release, Activity, Tool errors, Blockers, Timeline, Models, one
  tile per row, in the simple and the detailed view alike.
- "Add a note" is "Tell the factory how to fix it": the note sends the stopped part back to its Engineer.
- Observer is one page (status, your profile, what it learned, decisions); its button is no longer white when on.
- The composer offers only the harnesses you connected; the others are amber Connect links.
- Pages reuse jobs, snapshots, projects and spend for a few seconds and re-verify a log daily: about 6x less transfer.
- Pictures and other stored files come out of the database as base64, not bytea hex: a third less of Neon's monthly
  transfer per read (300 KB read: 600 KB on the wire before, 400 KB now).
- Deployments reads like Vercel's: Production shows the live site drawn small beside its domain, status and source;
  one list holds every attempt, build and test site, filtered by All, Production, Test site, Builds or Problems.
- New projects use Geist Sans and Geist Mono, with Noto Sans for other languages and Nerd Font icons; Geist Serif,
  Fraunces, Lora and script faces are installed to pick, and the design skill names Optics, Geist and shadcn/ui.
- A conversation that waits on a person for over `budgets.wait_hours` (24) is Paused: it stops polling and counts
  nowhere as waiting on you; any answer, Resume or sign-off ends it.
- Project settings open like a conversation's: Settings drills into General, Preferences, Access and Danger zone,
  one page each (`/p/:project/settings/:section`); old `?tab=` and `#group` links land on their page.
- Project Overview: Needs you and In progress take the full width, Release and Checks sit side by side below them;
  Scripted checks share the Models table's column widths, so Role, Work, Runs and Time line up.
- A conversation already under way opens on Overview from lists, search and project pages; a new one opens the chat.
- Lease renewals and job updates no longer rewrite an index each time: two unused indexes on columns every update
  changes are dropped (migration 0017), so those updates stay in place and leave no dead rows behind.
- Map steps show their role as a thin border; Tool errors is three numbers, steps ranked by failed calls and the 3
  worst runs; Models lists model runs only, scripted checks sit apart.
- New conversation, Usage, Observer, Connections, Settings, your profile, the team page, both switchers and Add
  project follow the design rules; missing setup is one amber line, and the user menu's tooltip no longer covers it.
- Project pages follow the design rules: noun titles without a sentence under them, numbers in one row, status as a
  dot and a word, and plain words for log events.
- The conversation page keeps the transcript, plan, Status, Release and three Screens; Map and Parts live on the
  Overview only. Sidebar counts are small pills, Draft is a muted word, and Evidence's factory page is "Factory".
- Sign-off is a verdict, a checklist of nouns with n/m values and folded detail; its tabs show status as a dot
  and a word, and Quality's numbers sit in one row with team colours.
- Preferences show every role's agent, model and reasoning as one table; keys, files and long help wait in
  tooltips, and unset values read Default.
- The preview is called the test site everywhere, and testers are invited from the bug bash only.
- The conversation Overview has short titles, Timeline measures you can split by team member, Release with four
  checks, and Tool errors in place of Failing runs plus Harness and model health.
- Each team member has one colour across Parts, Timeline, Map and Models; Parts names each member once above their
  steps and ends every part at a chequered goal. Models reads Script and None for script steps.
- Every tooltip opens after 150 ms over a help cursor; disabled buttons show not-allowed and their reason, pending
  ones a progress cursor.
- The live Map shows each part's own flow steps, like Parts; Map and Timeline show an agent as soon as it starts.
- The project board shows its GitHub repository and pull requests; Re-sync plan moved to a conversation's Progress.
- Every agent session starts with the list of files in its worktree. In the team comparison run, 129 of 150 failed
  tool calls were reads of guessed file names, each costing a whole model turn.
- The Engineer is told the checks it most often failed first (a duplicate step binding, set-state-in-effect,
  `exactOptionalPropertyTypes`) and not to retry a refused command; the release red team starts on a whole-app budget.
- Flow comparisons are kept as stored run metrics under `docs/evidence/`; the first compares classic and team.
- A candidate over the diff cap is kept: the Engineer may trim it once, then the split parts start from its files.
  Every in-session refusal says how much of the cap the change uses.
- The Engineer's `engineer_done` runs QC and the screen check on the candidate inside its session; failures refuse
  the call so the same session fixes them, and the lane's QC and UI check reuse a pass instead of running again.
- Lanes are sized at half of `budgets.diff_cap_lines`; the Analyzer splits a plan above two thirds of it. Plans name
  every screen shared styles touch and the assertion that kills each changed line's mutant.
- `t12 ui` uses `design/tokens/tokens.css` (Obsidian + Plum + Orchid), dark by default; status colors use the
  `--info/--success/--warning/--danger` tokens. Every surface uses Geist Sans and Mono with Noto and Nerd fallbacks.
- `t12 ui` redesign: every page leads with what needs you and its action; Simple shows essentials, Detailed the rest.
  Racing cues carry status: kerb = needs you, racing line = progress, chequered = released.
- Vercel-style sidebar (scope switcher, Find with **F**, flat sections per scope, drill-in panels); draft project names
  for new-project conversations; a new All projects page; New conversation is just the composer, centred in the page.
- One sidebar structure: team scope lists every project; drafts open the real project panel; drill-in panels slide
  in from the right and Back slides them out (instant with reduced motion).
- The Observer opens beside the conversation; the conversation overview shows the agent timeline in Simple view and
  offers every action the conversation does. Answered questions fold into "N questions answered".
- The Context creator asks a batch of questions at once; the page shows a `Q1 (1 / 6)` stepper with back/forward and one
  submit, and history shows each batch as a Q&A block.
- The plan to confirm shows summary, scope table, timeline, risks and acceptance; the phase bar is gone; the Observer
  is a floating eye button; a message's dot stays lit while its replies are on screen.
- `t12 ui`: unify Conversation workspace with inline plan confirm, build, preview, release, live step logs, and
  actionable error guidance, and fix pre-stage live pipeline status. (#466)
- Docs site: apply Concept-Map-Internals pattern, Tabs, and scannable tables across architecture, reference, and
  development pages. (#461)
- `t12 ui`: center Home as an AI chat entry, move Conversation permission into the composer, add sidebar product
  conversation trees, move Light/Dark/System into the account menu, and redesign Project and Overview blocks. (#460)
- Docs site: add Factory fundamentals section, WRITING_STYLE.md, four visual MDX components, and rewrite all 29 pages
  for scannability. (#454)
- Extract standalone `internal/schema`, migrate v2 callers off `contextcreator`, and enforce the import boundary. (#405)
- Consolidate `autoupdate.sh` and `autoupdate-docker.sh`, share container-engine checks, and add Claude setup. (#456)
- Rename "request" to "conversation" across the UI copy, `/c/:id` and `/api/conversations` routes, and CLI aliases.
  (#451)
- `t12 ui` and `access`: drop production `httptest` from Observer, split `requests`/`access`/CLI/`context` under 600
  lines, collapse wrappers, decouple `cmd/t12` from `net/http`, sync v2 docs/skills, and propagate errors. (#452)
- `t12 ui`: drop `ETag`/`304` and pending-flag sync for `GET /api/products`, refresh on four triggers, and limit
  `/access` sync to transfer. (#345)
- Count added source lines for `budgets.diff_cap_lines` (default `800`, `0` disables, UI plain view,
  `T12_DIFF_CAP_LINES`), fix split retries, bound seam splits, and gate size waivers below turbo. (#309)
- `t12 ui`: summarize home requests in a single pass with mtime caching, deduplicated release gate checks,
  single-flight `/api/home` fetches, and cached return navigation. (#305)
- `t12 ui`: People and teams Invite uses a sorted product dropdown from `/api/access` instead of a free-text input.
  (#301)
- FactoryBench: config version names the autonomy level; usage carries step, role, harness, status, turns, lane;
  SRE sessions are `verify`; a retried step is a `retry` send-back. (#260)
- FactoryBench: `human.resumed` says `by` person or observer; the Observer's answers, inputs and send-backs record
  `by: observer`, so its handling stays out of human time. (#261)
- Run independent capabilities, DAG splits and the read-only Strategist planner in parallel lanes with host merge
  sync. (#224)
- Context creator: a written specification keeps every acceptance criterion; page suggestions name every visible label;
  colors reach 4.5:1 contrast; shared frame pieces go in a `layout` capability. (#207)
- The `quality` capability is its own task after the others, and its requirements are guards: their tests may pass
  before the change, so the Engineer is not pushed to break a working page to make one fail first. (#207)
- The Context creator picks a new product's kind itself (`product_type`, first turn): an app gets the `web-app`
  catalogue without the person choosing; `t12 ask --type` still fixes it. (#207)
- `t12 ui`: Attach Markdown on Start a request and on the answer box puts a Markdown or text file (up to 120 KB) into
  the text, so a person can hand over a written specification. (#207)
- Removed 371 code comments that restated the code; the ones left explain an outside tool, a platform or a contract.
  (#204)
- Work time is the clock time a step was running, from the first Context creator turn to the last release step:
  overlapping lanes count once, and time waiting for the person or with nothing running is not counted.
- `t12 ui` is a React app (Vite+, Tailwind, Optics) on a JSON API in the same binary; `scripts/build-ui.sh` builds it
  before `go build`, and the page CSP now allows same-origin scripts, styles and fonts. (#198)
- `web-react` takes Optics as typed `.tsx` from the huyhuyhuy8s/optics fork: no `modules.d.ts`, the drawer is
  `vaul-base`, charts use recharts 2; the client drops `exactOptionalPropertyTypes` (Optics is written without it).
- Go code uses current idioms: `maps.Copy`, `slices.Contains`, `slices.Sort`, `SplitSeq`, `WaitGroup.Go`, `errors.Is`.
  The old flow (`tdd`, `drive`, `queue`, `wizard`, `intake`, `runner`) is left for the cutover. (#198)
- The Context creator asks in rounds of what the person can answer now, one question per page for pages and look, each
  with a suggestion "yes" takes; handing back pages or look takes it. Brief and plain view carry pages and look.
- The QC explorer reports a bare, overflowing or cut-off screen as should-fix; only taste is out of its scope.
- The unit tier is timed inside the cage: under Docker a wrapper times the test command alone (`cage_s`).
- Everything a session reads describes the work as verification, with harmless test inputs;
  `tests/unit/skillmap/wording_test.go` guards it.
- A Red team finding must name a `rule`: a lane requirement id or one of three web baselines; anything else is advice.
- `profile-check` fails for a missing absolute-path program and for a verify skill not committed at HEAD.
- A reviewer whose review stopped being pending ends its session at its next call instead of pausing the run.
- `t12 retro` says `static` for `gates`; the docs and diagrams describe QC (static, verification, review).
- `touches` limit production files only: a file matching a tier's test globs is never outside them.
- A `go test` tier builds its test binaries in the untimed build, so the timed run only runs them.
- Red and the reviewer may not run the test suite; the core runs the timed unit tier.
- A verification command's `TMPDIR` is a private per-task directory under the host temp dir, removed by `stop` and
  `check`.
- A Go product shares one build cache, `go-cache/<product>`, writable only in the core's untimed build step.
- Workers start with omp 18's flags; the runner enforces `--omp-max-cost` (`cost-cap`).
- The factory's tests have two tiers, unit and e2e (ADR 0002): `tests/integration` is gone, and tests start faster (ADR
  0004).
- The Landlock cage builds only on Linux (a stub elsewhere), so `factory/` builds on macOS; a cage command is capped at
  8192 more processes.
- The default Docker sandbox image is `golang:1.27` (`container/Dockerfile`), not `python:3.12-slim`.
- `factory/vendor/` is committed so the factory builds with no network; run `go -C factory mod vendor` on `go.mod`
  change.
- `PARITY.tsv`, `PLAN.md`, `REWRITE-LOG.md` and `log/` record the rewrite.

### Fixed

- Reports, decisions and pictures whose bytes moved to R2 read again; they showed "blob …: not found" after the move.
- A page with a canvas or video no longer blocks QC as "not deterministic": those areas are masked in the shot.
- The same block on the same code goes back to the Engineer or stops with what must change, not Try again forever.
- A conversation waits for sign-off only once every part is merged.
- A run that ends blocked or waiting exits 0, so GitHub no longer mails "Run failed" for it.
- When GitHub refuses the factory a project's repository, the run says to install the factory's GitHub App on its
  owner, with the install link, instead of git's raw 403.
- In the cloud, a delivered conversation's plan, feature, lane and question issues stayed open; the release now closes
  them with a note naming the release pull request and commit, and its body lists `Closes #n` for each.
- In the cloud, every worker round opened another Need Decision issue for a lane that asked again and none closed
  after an answer; a lane keeps one open issue and the older ones are closed.
- In the cloud, a lane's pull request that GitHub refused was lost without a trace; it is tried again and the log says
  why it failed, and the lane's issue names the commit it merged as.
- In the cloud, answering a question in a new conversation on an existing project failed with "has no staging branch":
  the worker never fetched the project. It now finds the project's repository by name.
- Release in the cloud failed with "transport 'https' not allowed": the merge to main was pushed with the factory's
  offline git. It is now pushed with networked git, like the rest of publishing.
- A release check that failed stayed failed for that staging tree even after the factory fixed the false alarm; a
  failure is now only reused by the same factory build, and a newer one checks again.
- The red team took a storage key name such as `sproutdo.garden.v1` for a leaked API key and refused the release;
  lower-case dotted names are not secrets. A real key in the same shape of line is still caught.
- In the cloud, parts the factory had merged were lost when the project's staging branch moved on GitHub during a run:
  the rejected push was ignored. The worker now merges GitHub's staging in, pushes again, and fails loudly on conflict.
- UI check pictured a page under the wrong screen when a step only mentioned it ("in Settings order" on Today's Garden)
  and then refused the part; a step is not pictured when the page's title or heading names another screen.
- A part's question asked while other parts were building could not be answered: its options and answer box were
  greyed out. They now take an answer at once; only Send waits until the building parts stop.
- A conversation with several parts showed "done: on staging" as soon as the first part landed; it is done once all are.
- In the cloud, a new project's conversation showed a red "The test site did not start" before its repository existed.
- Open pages read their whole data from the database every few seconds, using up the free plan's monthly transfer in
  a day; an unchanged page now costs one tiny check, and a fresh server starts from stored snapshots.
- A live conversation's Timeline, Parts and Map jumped back and forth: a slow read was cancelled every poll, running
  bars grew with the browser clock, and the goal lit at merge before Pre-deploy ran. They now only move forward.
- Clicking the open conversation in a project's Conversations list left the sidebar stuck on the list.
- On a phone the session timeline, Parts and the sign-off Checklist were unreadable; each lane is now one bar of steps.
- On a phone, Usage was twice the screen wide, settings values ran off the edge, tables of decisions, logs, models and
  roles hid columns, and filter chips piled up; they now stack, wrap or scroll in one row.
- On phones, tablets and laptops with the sidebar open, pages stacked or squeezed their tiles by the window's width;
  they now follow the room the page actually has, and tile headers, part rows and Observer decisions wrap.
- A split part whose scenarios went to a sibling could never finish: the Engineer was told to list scenarios its brief
  did not have, and asked a person again after every answer. A part now finishes with none when it owns none.
- A new web project ran its E2E scenarios in parallel on one database, so screen shots caught other scenarios' rows
  and the UI check stopped parts it did not concern; scenarios now run one at a time.
- A new web project refuses API writes from another site in one place, so a new route is no longer sent back for it.
- A repository the factory creates has GitHub Actions turned on, so its CI workflow runs; GitHub left it off before.
- A project on a person's own GitHub account had an empty board and no CI runs: both read GitHub with the factory's
  login (404, or no gh on cloud). They now use the connector's GitHub, then the viewer's.
- The board said "Synced" when it could not read GitHub; it now shows that GitHub was not read.
- A merged part's goal in Parts was a faint grey square; it is now a solid chequered flag.
- The Timeline showed an agent working for days when its build had died; a running span now needs a running build.
- A project an Operator created landed in no team; migration 14 moves such projects into their creator's team.
- UI check screen shots hide toasts, and a step that names several screens takes no shot: either one failed screens
  the change never touched.
- The Analyzer may list a new test file in its plan's test changes; it no longer stops to ask how to list one.
- An OK for a part waiting on a merge policy rule works in the cloud ("no waiting rule matched" before), and only an
  Operator or a listed approver may OK the auth, licence and delivery rules there, as on the command line.
- A new project made in the cloud starts: its runner takes the project the cloud just registered as its own.
- Setting a preference to the value it already has succeeds instead of failing on an empty commit.
- An open conversation page no longer re-reads its whole log from the database on every refresh to check the release
  gate: it checks only new events, so one tab reads ~150 KB per refresh instead of ~3.4 MB.
- Sign-off screenshots are cached by the browser and revalidated by their hash instead of downloaded on every visit.
- The plain report keeps its own wording rules for text agents wrote: factory words get plain names and a sentence
  over 25 words is cut and marked "..."; the detailed report keeps it whole.
- A page of a working conversation stops refetching while its tab is hidden or idle and refreshes once on return, so
  an open tab no longer keeps the database awake.
- "Waiting on a person" in the agent timeline ends when a blocked part starts again after Try again; it no longer
  grows while the factory works.
- The Red team's origin check finds routes under their mount (`app.route('/api/tasks', tasks)`, `basePath`) and
  blocks a write that answers another site like its own; it and code review's blocking rules reach the Engineer.
- Vercel builds no longer fail in seconds with "bad object": the skip check fetches the last deployed commit first and
  builds when it cannot.
- Time and cost and Models and reasoning count every agent run, including context creator, strategist and observer.
- Sign-off "after" screenshots of unplanned changes load again; a missing screenshot shows a placeholder, not alt text.
- The sidebar shows Evidence when a page link returns to an evidence page; agent timeline tooltips are never clipped.
- The web app no longer keeps the browser busy: striped edges and map dashes animate on the compositor, briefly.
- A lane paused as a Problem says so in the run's log at once; the Engineer gets the screen shots a send-back names
  in its worktree (`.t12-evidence/`) and its diff, so a sandbox that refuses git no longer stalls it.
- A Red team visitor check that runs out of budget runs once more with twice the budget before it blocks the run.
- Conversations record who opened them (`created_by`, migration 0013 fills older rows), so webhooks act for them.
- Idle or hidden tabs stop polling and the cloud stream no longer reconnects every few seconds, so the database can
  sleep; a spent Neon quota is named as such instead of "something went wrong".
- An agy session's dollar budget counts cache reads at a quarter, as providers bill them; a red-team check that
  re-read its context no longer stops at the derived token cap.
- A lane paused as a Problem runs again after a person answers or presses Try again, with fresh fix attempts, and
  lanes that only waited on it start too; before, "every task is paused" could not be undone.
- A paused part offers Try again instead of "an Operator has to reset it"; parts that only wait on it read as
  waiting, and the cloud worker treats a person's plain Try again on a paused conversation as their go-ahead.
- A lane installs its dependencies before its first step in every run, not only in its Analyzer step, so a lane
  resumed on a new cloud runner no longer fails with "vite: not found".
- A conversation shows only its latest job's error; an older setup error no longer stays red after a later build.
- A cloud conversation's preview opens its GitHub repo ("Open on GitHub") instead of a red "preview did not start".
- After a plan is accepted the conversation reads like a chat: messages first, then one next-step block at the end;
  a part's question shows with its options and an answer box instead of a red error and "Try again".
- Agent timeline joins its sessions with connector lines, grows running sessions live, and has the Live map below it.
- The Live pipeline works in fullscreen (the page behind it no longer makes it inert) and polls when its stream
  ends, showing "Updated … ago" instead of a permanent "Reconnecting".
- `t12` links HTTP only through the database client again: context7 lookups go through `t12-adapter context7 call`,
  and the credential-home and Context creator import helpers live in network-free packages.
- Cloud builds verify in the project's Docker cage (`T12_SANDBOX_ADAPTER=docker`), so a web project's E2E server
  can listen on 127.0.0.1; under Landlock it failed with "listen EACCES".
- agy's "unsandboxed" refusals (agy 1.5's name for a refused caged command) get the refused-command nudge, so an
  Analyzer can still finish its plan; a session that ends anyway says how many commands agy refused.
- A cloud build continues on a new runner: lanes whose worktree is gone are checked out again from their branch
  (pushed to the project repo after each run), not stopped with "worktree is gone; reopen the request".
- Cloud builds no longer block on "Unable to find image t12-web-blog:2": the worker prepares the lane cages first
  (web cage cached in GHCR by Dockerfile hash, pinned runtime and scanner images, offline npm database).
- The repo card and Connections page warn, with an install link, when the GitHub App is not on your own account
  for all repositories; the card holds Confirm until it is, and organisations are offered only where it is.
- A GitHub refusal names the App permissions GitHub asks for; creating a repository needs **Repository creation:
  Read and write** besides Administration (docs/hosting.md).
- Confirming a cloud project fails with GitHub's reason when its repository cannot be created, instead of building
  on the runner's disk only; a project confirmed that way is set up again in a new repository on the next build.
- A conversation whose project repo is on another machine no longer fails to load (500); the recorded name is used.
- The worker crashed when an agy session with no clock (the Strategist's plan) used a tool; tool steps now use the
  worker's clock.
- A silent agy or omp no longer hangs a run: it fails after 2 minutes, agy stops after 5 refused model requests
  with agy's reason, and progress lines reach the conversation from the start.
- New-project repos default to the person's own GitHub login (or an org of theirs with the App installed), not
  `T12_GITHUB_OWNER`; the suggested name is a slug of the first message, never `new-project`.
- Confirming a new project on the cloud worker failed on the factory's own empty repo ("not a bootstrapped project");
  an empty clone is now bootstrapped in place, keeping `origin`.
- Mock UI previews were blank on Vercel: `vercel.json` now allows same-origin frames and leaves `/api/` headers to the
  server.
- Install `jq`, `node`, and `npm` in the `factory.Dockerfile` `go-test` stage so container auto-updates pass
  `tests/unit/bencheval`. (#462)
- Remove root `.agents`/`.claude`/`skills-lock.json` and `factory/.github`, ignore `node_modules` in `go.mod`, run
  `./internal/...`/`./cmd/...` and all guard tests in CI, and unify `t12 status`/`report` flag parsing. (#416)
- Place Docker-mounted checkouts under `<home>/checkouts` with mount probing and stale sweeps, cache prepared
  `node_modules` in a bounded LRU `deps-cache`, surface restore/save errors, and abort on cleanup failure. (#456)
- Align headless role skills and read-only worker prompts, unify worker RPC/guard contracts, and drain `mutate.Run`.
  (#453)
- Align UI/rollup contracts, fix tester invites, and replace observer, UI, and orchestrator test sleeps with
  deterministic sync. (#452)
- Split agy model and reasoning effort consistently across roles, config, UI, and rollups; normalize legacy
  combined slugs. (#314)
- `t12 ui`: update sidebar and command menu products via stat-cached `GET /api/products` (`ETag`/`304`) and
  event-driven triggers without polling `/api/home`. (#310)
- Detect external request flocks in Observer and UI handlers, lock confirm/run/release CLI verbs, and scope
  `detectBuild` checks past `confirmed` so post-confirm builds start without racing CLI turns. (#318)
- Stopped "Decide for me" looping on suggested must-haves: match "decide it/them for me", expose
  `canDecide`/`hasSuggestions`, show Accept suggestions, and align refusal/prompt text. (#300)
- Hardened CLI `active.lock` boundaries, `admin.sock` drain lifecycle, `T12_CONTAINER_USER` validation,
  `t12-ui --serve-dir`, and host updater scripts with regression tests. (#297)
- `docs-site` sets `allowedDevOrigins` for loopback, LAN/Tailscale IPv4 wildcards, `*.local`, and `ALLOWED_DEV_ORIGINS`
  so LAN browsers hydrate cleanly instead of stalling on blocked `/_next/hmr` requests. (#233)
- Context creator adds the "plan is ready" line only after the spec gate passes; a failing or blocked spec gate no
  longer tells the requester both ready and unclear in the same message. (#229)
- Context creator asks `open_point` questions (with suggestions) after must-haves, skips the spec gate until answered,
  takes suggestions on "Decide for me", and `t12 ask` prints what the plan waits for. (#227)
- The Observer signs a request off once the release checks pass; before, it waited for a gate that needs every sign-off,
  so it only held or waited. Hold now comes only from failing checks. (#225)
- A command waiting for an OK ends with its session, and approving it after that is refused; asks live in hour folders
  under `<home>/approvals`, older than 7 days are pruned, and listing no longer reads every one. (#225)
- `t12 ui`: an unreadable mode file shows its error, the Observer panel closes when you follow a link, and Chat's Send
  stays clear of the bubble on phones. (#225)
- Red team squashes a lane whose gitleaks secret is gone from its tree into one commit with that tree, then rescans;
  an earlier lane commit's secret no longer blocks the request on a person. (#219)
- agy sessions run their caged shell commands: the allow rule is `command(regex:…)`, since agy never matches
  `unsandboxed`; every agy command was refused before. (#218)
- The Engineer step rewrites `e2e/t12/capture.ts` before each run: after a send-back QC refused an old copy. (#215)
- UI capture shoots until two shots match (up to 5 s): the starter's entrance animations blocked QC as unstable. (#214)
- The Analyzer's line estimate counts removed lines: rewriting the starter's pages went over the diff cap. (#214)
- A Context creator turn that chooses the product kind gets one more refused call, so the switch does not end a first
  turn that then has the usual refused answers (agy ends a session at its third). (#210)
- The agy guard hook unwraps a command the worker copied in its cage form before it cages it, like the omp guard;
  re-wrapped, it ran `docker` inside the cage and failed. (#209)
- `scripts/build-ui.sh` keeps `internal/ui/web/dist/.gitkeep`: the Vite build emptied the folder and deleted it. (#208)
- `t12 ask --type web-app` products can be confirmed: `.t12/product.json` accepted only `web-blog`, so an app was
  built from the blog catalogue (posts, feed, admin); its CI image is `node:26-bookworm`. (#207)
- An Engineer session out of turns no longer blocks the request: it is a fix attempt that resumes the Engineer on the
  uncommitted work it left in the worktree. (#206)
- A dependency install that times out runs again, up to twice, with double the time limit each run. (#206)
- Release QC measures its existing-test guard from staging before the first lane merge; `t12 run` reruns a finished
  release step that has no stored checks. (#204)
- Release QC accepts `e2e/t12/capture.ts` as the lanes' QC judged it when no commit changed it after the last lane
  merge: a factory upgrade between the lanes and the release no longer blocks the release.
- A later unpredicted screen change lapses only the sign-offs whose plans name that screen; findings carry `screen`.
  (#204)
- Sign-in links are throttled to one a minute per address in the access store, so it holds across processes. (#204)
- Deslop counts a hit once from a `deslop-counted` event; `deslop/counted-<request>.json` is unused and can go. (#204)
- UI: the logo goes to the home page when the sidebar is collapsed and on the sign-in page; long tooltip text wraps
  and scrolls inside its box. (#198)
- `scripts/setup.sh` runs in a git worktree instead of cloning over it.
- UI check's base render gets its own `node_modules` of links to the lane's packages, so Vite can write its config
  cache there; it failed with EROFS on every `web-react` product.
- QC clears `reports/ui-shots` before its E2E run: the Engineer's own runs left index lines whose hashes no longer
  matched, and QC blocked every shot they named.
- The omp guard unwraps a bash command the worker copied in its cage form before it cages it: re-wrapped, it ran
  `docker` inside the cage and failed, and Engineer sessions spent their 60 turns on retries.
- A task whose scenarios all keep existing behavior skips fails-on-base for its unit tests too: its guards pass on
  base by design, and the Engineer could only ask or invent a change to break them.
- Release and delivery (#187): promotion falls back to what the live tree replaced, a hold keeps the gate red, and a
  retried confirm keeps its change id.
- `t12 ui` (#187): text starting with a dash is no longer read as a `t12 ask` flag; sign-in is rate-limited; one broken
  request no longer gives everyone a 500.
- Lanes, QC and roles (#187): a rebased lane is measured from the staging it took in, shared writes are locked, and
  findings are repeatable.
- Setup, template and cleanup (#187): `setup.sh` writes the env file first and finishes the install when a unit test
  fails; dead code removed.
- omp sessions start on omp 19.1: they no longer ask for the removed `find` tool; `glob` covers it.
- A `npm ci` that does not finish is a blocked step naming the command, not a run on a half-written `node_modules`.
- A fixed Sev-1 or Sev-2 bug no longer holds the release gate once its fix lane merges into `staging`.
- The release's QC checks the feature files and screens of every confirmed change on `staging`, not only the triggering
  request.
- The web-blog starter scenario checks for one main heading, not the text "Blog", so other headings can build.
- A lane that merged a later `staging` is measured from the merge-base, so a person's answer on `staging` is not the
  lane's work.
- The web-blog template has no blog-only unit test: the existing-test guard held SproutDo to a post-titles test. The
  starter e2e scenario covers the home page.
- `t12 run --answer` also reaches a lane sent back for a fix; the Engineer's next pass gets the answer after the
  finding.
- A new test file must kill a mutant only if its tests reach one; an unreached file is should-fix (decision A23).
- Red team's scanners run as the cage's user (`sandbox.ContainerUser`): gitleaks can read its config on Linux; macOS
  keeps root.
- An agy session survives a denied command: the model is told it did not run and to use file tools, instead of ending
  with no plan.
- The cage probe plants its abstract socket only on Linux; on macOS it left socket files in the working directory.
- A diff over the size cap goes back to the Analyzer for a split without costing a retry token.

### Removed

- Observer from the Settings sidebar, and the people page's tabs.
- The conversation's GitHub card and its New issue endpoint (`POST /api/c/{id}/github/issues`); the board files
  issues.
- FactoryBench reporting, the `bench/` harness, `t12-bench`, `t12 ask --source` and `t12-cc bench-version` and
  `bench-turn` are gone; flows are compared by stored run metrics under `docs/evidence/`.
- The `/access` and `/teams` pages and `GET /api/teams` are gone; they redirect to the team's People and Overview tabs,
  which now hold access approvals, password and Tailscale reset and the Operator controls.
- Remove the Context creator's 4-session blind spec gate (Gate 4); readiness now relies on quotes, open points, and
  OpenSpec lint. (#464)
- Pruned 65 unreferenced Optics, effects, and helper files (~10,500 LOC) plus five CSS keyframes from
  `catalogue/templates/web-react`, and aligned Engineer skills and docs. (#458)

## 0.2.0 (2026-11-15)

### Breaking

- The test-writer, builder, QA and security roles and the `red`, `stage`, `replay` and `green` commands are gone; one
  TDD lane replaces them (analyzer, red, green, refactor, `final`, gates, reviewer, `check`).
- Run records are state version 3. Every command refuses a run prepared by an older version; supersede it.
- The runner drives omp workers only and has no `--model-cmd`.

### Added

- The TDD lane: green and refactor work in a blind worktree with no test files; `refactor_skip_max_lines` skips refactor
  after small greens.
- Parallel TDD lanes: the analyzer may split the list into units with disjoint files, merged one at a time by `t12
  tdd-step --unit`; new key `max_lanes`.
- Runner flags `--role-model`, `--role-thinking`, `--lane-cap`, `--backoff-base`, `--backoff-max`; a rate-limited omp
  session is retried after a backoff.
- Pinned third-party skills per role (`adapters/skills.py sync`), `T12_TOOLCHAIN_DIRS` for the Landlock cage and
  FactoryBench attempt reporting.
- Delivery from the runner: profile `delivery` (`github`, `gitlab` or `bitbucket`) pushes a `local-verified` run and
  opens the change request.
- Asana tasks intake (`adapters/asana-tasks.py`), and intake enforces `docs/spec-standard.md` (`adapters/common.py
  spec-check` checks a draft).
- `bin/t12-wizard` with `setup`, `take`, `status`, `run`, `answer`, `deliver` and `sync` for a factory clone plus a
  product clone.
- A worker's output for a superseded run is refused (`run_id`), and time in `paused` no longer counts against the time
  budget.
- A `final` refused after an unanswered changes-requested review pauses the run; a red refused for a non-assertion error
  says to add a stub.

### Changed

- README is an overview with the reference in `docs/reference.md`; added `CONTRIBUTING.md`, `SECURITY.md` and
  `CODE_OF_CONDUCT.md`.

## 0.1.0

### Added

- The first version: the deterministic core, safe execution, the hash-chained evidence log, budgets and calibration,
  separate role sessions, delivery adapters and issue intake (DESIGN.md roadmap phases 1 to 7).
