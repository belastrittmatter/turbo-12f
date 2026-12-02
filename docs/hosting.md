# Hosting `t12 ui`

`t12 ui` is one process on the factory host. It reads the state home, binds to `127.0.0.1:8790` and asks
everyone to sign in, even on localhost: the network is never trusted. Nothing else of the factory listens on
the network.

## Solo: your own machine

A laptop is enough when you are the only person using the factory.

```bash
bin/t12 ui
```

By default `t12 ui` and the new-flow `t12` commands store state in `~/t12/home` (override with `--home` or `T12_HOME`),
with project repositories, logs, and caches unified under `~/t12/`.

Open `http://127.0.0.1:8790` on the same machine and sign up: the first person to sign up becomes the Operator, but
only when the page is opened on the machine itself (`127.0.0.1` or `localhost`), never through a tunnel or another
address. The first start also prints a one-time link that does the same. Everyone after that can sign up on the same
page and gets their own account and workspace: on your own machine an email and a password are enough. Users can sign
in with email and password (set at sign-up, in the account menu, when inviting, or via
`bin/t12 access set-password`). Without SMTP, sign-in links for anyone you invite are printed in the same
terminal, for you to pass on.

### Who can sign up

Anyone can sign up; nobody waits for an Operator. How the address is proved depends on where the factory runs:

| Where | Email sign-up | GitHub sign-up |
| --- | --- | --- |
| SMTP is set up | The person gets a one-time link; the account is created only when the link is used, so nobody can claim an address they cannot read. Asking again for an existing address changes nothing and mails a sign-in link, so the page never reveals who has an account. | Creates the account from the primary *verified* GitHub email. |
| No SMTP, page opened on the machine itself (`127.0.0.1`, `localhost`) or over a trusted Tailscale connection | Created at once, on trust; a password is required, because there is no mail to sign in with later. | As above. |
| No SMTP, any other address | Refused: the sign-in page hides the email form and says so. Use GitHub, or an Operator or team admin invites the address. | As above. |

The first sign-up on a loopback address with no Operator yet becomes the Operator. Requests for access exist only for
teams: a person who opens a team they are not on asks to join it, and that team's admins answer
(see [Teams and roles](#teams-and-roles)).

### Projects of your own

Nobody needs an Operator to start work. A person who signed up starts a new-project conversation, creates a project,
or connects a repository from the New conversation page; the project joins their team (a personal "<name>'s
workspace" team is made when they have none), so the whole team can work in it. Browsing and connecting repositories
uses the person's own GitHub connection (Settings → Connections), never the Operator's login, so each person sees only
what their own account sees. Only an Operator with no connection of their own falls back to the factory's login, and
only while `T12_SHARED_CREDENTIALS=1` is set (see [Your connections](#your-connections)); nobody else ever does.

### Handles, pictures and team icons

A handle is `@name`: 2-30 lowercase letters, digits, hyphens or underscores, unique across the factory (the page
checks it as you type and suggests `name-2` when it is taken); a few names that would pass for the factory itself
(`@admin`, `@operator`, `@everyone`…) are reserved. A picture is either one of twelve generated avatars or an
upload: PNG, JPEG or GIF under 4 MB, cropped to a square and stored as a 256x256 PNG in the database's blob store, so
the original and its metadata are never kept or served. Team owners rename the team and choose its icon the same way.
Pictures show in the sidebar account menu, the team switcher, people lists and board comments; a person's picture
and handle are visible only to people they share a team with.

### Profiles and the activity heat map

`/u/<handle>` is a person's page (`/u/me` is yours): picture, name, bio (160 characters), the teams they are on, up to
six pinned projects and an activity heat map of the last 52 weeks (or a calendar year) with a feed of recent work by
month. Anyone signed in can open it, but it shows only what the viewer may see anyway: teams they can see, pinned
projects they can open, and activity in projects they can open (your own page counts everything you did; an Operator
sees all). Activity is read from the records the factory already keeps, with no table of its own: conversations
opened, answers, plans confirmed, approvals and sign-offs, releases, tickets filed and comments, bucketed by UTC day by
`GET /api/people/{handle}/activity?year=` (`year` omitted or `0` is the last 52 weeks). People match records by email,
handle, GitHub login or the part of the email before the `@`, and only while no other account answers to the same name.
Bio and pins are saved with `POST /api/account/public-profile`; `GET /api/t/{team}/activity` is the team's heat map
over its own projects, shown on the team page. `@me` cannot be claimed as a handle.

### Teams and roles

A new account lands in its own workspace and onboarding; it sees only what it creates until a team lets it in. A person
who opens `/t/<team>` without being on it sees a request page with a six-character check code (letters and digits
without look-alikes). The team's owners and Operators see the request with the same code on the team's People page, in
the notification bell and, when SMTP is set up, by mail. The admin compares the code with the person, chooses a role
and approves, or denies. A request expires after 7 days, a person can have 5 waiting and a team 50.

Each person has one role per team: **owner** (admin of the team), **member** and **viewer** are the factory's people
(they run, work in, or read the team's projects); **client** pays and asks the team to deliver. The view of a project is
the viewer's role in the team that owns it, never a switch: a client sees the client view (decisions to take, plain
numbers, sign-off), everyone else the factory view. A client can open requests in the team's projects and file and
comment on board tickets. On their own requests they confirm the plan, approve the mock UI and parked lanes, change
recorded decisions and sign off; the questions in the conversation itself are answered by the team's owners and
members, and a client never runs builds. The Operator keeps the factory-wide role.

## Shared: an always-on Linux host

Other people (the acceptor, team members, bug-bash testers) need the factory reachable when you are not at your
laptop. Use an always-on Linux host: a small VM or a box with 4 vCPUs, 8 GB of memory and 60 GB of disk, with a
Docker daemon for the cage, set up with `scripts/setup.sh`. When the host is down, every link to the
factory fails, so a laptop that sleeps is not a shared host. Shared use also needs SMTP for sign-in links: see
[smtp.md](smtp.md).

**agy over SSH.** agy keeps its sign-in in the desktop keyring, but in a session it detects as SSH it uses a
separate token file instead, so a host signed in at its desktop looks signed out over SSH. Either sign in once
inside an SSH session (`ssh -t host agy`), or start the factory without the SSH markers:
`env -u SSH_CONNECTION -u SSH_CLIENT -u SSH_TTY t12 run ...` (the keyring needs the user's session bus, which a
login over SSH has).

## A stable HTTPS address: the tunnel

People reach the factory through a tunnel you set up; `t12 ui` itself stays on localhost. Always give it the public
address with `--url <public url>`: links in emails start with it, the app accepts form posts only from that origin,
and cookies are marked `Secure` when it is `https://`. With a public `--url`, signing up first never makes anyone
the Operator; use the one-time link from the first start.

### Cloudflare Tunnel (the recipe)

You need a Cloudflare account with a domain on it, and `cloudflared` on the factory host.

```bash
cloudflared tunnel login                         # once, in a browser
cloudflared tunnel create t12                    # prints the tunnel id
cloudflared tunnel route dns t12 factory.example.com
cat > ~/.cloudflared/config.yml <<'EOF'
tunnel: t12
credentials-file: /home/factory/.cloudflared/<tunnel-id>.json
ingress:
  - hostname: factory.example.com
    service: http://127.0.0.1:8790
  - service: http_status:404
EOF
cloudflared tunnel run t12 &
bin/t12 ui --url https://factory.example.com
```

To try it without a domain, `cloudflared tunnel --url http://127.0.0.1:8790` prints a random
`trycloudflare.com` address; start `t12 ui --url <that address>`. It changes on every start, so it is not for
shared use.

### Other ways

- **Tailscale Serve / Funnel:** `tailscale serve --bg http://127.0.0.1:8790` (tailnet-only) or `tailscale funnel 8790`
  (public), then `--url` with the `https://<host>.<tailnet>.ts.net` address. When `--url` ends with `.ts.net` (or
  `--trust-tailscale` is passed), `t12 ui` trusts the `Tailscale-User-Login` header from loopback and signs in matching
  factory accounts automatically (link an alias with `t12 access set-tailscale`). Never expose loopback `:8790` through
  another proxy that does not strip `Tailscale-User-Login` when Tailscale trust is enabled.
- **Your own reverse proxy:** terminate TLS, forward to `127.0.0.1:8790`, and keep the `Host` header.

## The evaluation profile

For an evaluation, one project runs the way a reviewer needs to see it:

```sh
scripts/evaluation-profile.sh ~/t12/home ~/t12/bakery-blog
```

- **`merge_policy.mode` is `auto`:** a rule match is recorded and never blocks. It is a safety key; the Operator's
  own `config set` applies it directly and records it as a decision, so `t12 config list` shows no proposal.
- **`qc.explorer` is `true`:** the explorer runs at every release.
- **`t12 ui` runs at a public `https://*.trycloudflare.com` address** for as long as the script runs. It needs no
  Cloudflare account, and sign-in links and the `Secure` session cookie use that address. Every page still needs a
  sign-in link. Ctrl-C ends the tunnel.

The script is idempotent: a setting already in place on `staging` is left alone.

## A demo: from one sentence to the blog in a browser

All in the app, on the machine that runs the factory (the blog opens at `127.0.0.1`).

1. **Once:** `~/.config/t12/env` names the agents' model:
   - `T12_HARNESS=omp`, `T12_MODEL=anthropic/claude-sonnet-5-5`;
   - `T12_OMP_PROFILE=default` when the Anthropic sign-in is in omp's own profile.
2. **Start the app:** `bin/t12 ui --home ~/t12-demo/live/home`. Open the link it prints to become the
   Operator.
3. **Ask:** on the home page, type "Create a web blog for my bakery", plus what matters ("customers read it, I
   write posts with a photo, no online orders"). Choose a new project and press Start.
4. **Answer:** in the conversation, answer the questions. "You decide" is a fine answer.
5. **Confirm:** when the plan is ready, read the plain view, name the project (`bakery-blog`) and confirm.
6. **Build:** press Build it on the Request tab. The page refreshes while the factory works (about 1–2 hours on
   a laptop). A part that touches sign-in or data waits for an OK on the Sign-off page.
7. **Release:** on the Sign-off page, when the gate is green, sign off, then Release to everyone.
8. **See it:** press Open the blog on the Request tab and open the address it shows (`http://127.0.0.1:8800`).

**Warm start:** to show the result without waiting, open an already built project's request and press Open
the blog. On this Mac that is run6's bakery blog: `t12 ui --home ~/t12-demo/run6/home`.

## Keep it running (Linux)

A systemd unit restarts the app with the host:

```ini
# /etc/systemd/system/t12-ui.service
[Unit]
Description=t12 ui
After=network-online.target docker.service

[Service]
User=factory
ExecStart=/home/factory/.local/bin/mise exec -C /home/factory/t12/current -- /home/factory/t12/current/bin/t12-ui --home /home/factory/t12/home --url https://factory.example.com
Restart=always

[Install]
WantedBy=multi-user.target
```

`systemctl enable --now t12-ui`. A service does not read `~/.bashrc`, so the unit starts the app through `mise exec`:
go, node, bun, gh, agy and omp (installed by `setup.sh` with mise) are then on its PATH. The app loads
`~/.config/t12/env` of its user at start, so credentials stay in that file (mode 600) and out of the unit.

## Idle-safe automatic updates (no CI cost)

Instead of pushing builds from GitHub Actions, the host pulls `origin/main` periodically, builds and tests a
versioned release under `~/t12/releases/<sha>`, and swaps `~/t12/current` only when the factory is idle:

- `t12-ui` opens a local-only Unix socket at `<home>/admin.sock` (`chmod 600`), or a per-user hashed path under
  `$XDG_RUNTIME_DIR` or `/tmp/t12-<uid>/` when `<home>/admin.sock` exceeds the OS Unix socket length limit.
- `t12-ui --home <dir> --status` reports `idle`, running UI jobs, `previewRunning`, `externalBusy`, and `commit`.
- `t12-ui --home <dir> --drain --hold 45s` refuses (`exit 3`) if any UI job (`ask`, `run`, `confirm`, `release`),
  Observer decision turn, or CLI command holding `<home>/active.lock` is active. When idle, it rejects new job starts
  and holds an exclusive lock until `t12-ui --shutdown` restarts the process under `launchd` or `systemd`.
- On Linux, `autoupdate.sh` triggers `systemctl restart t12-ui` only if `--shutdown` fails (use `--user` units or grant
  the `factory` user polkit/sudo permission for `systemctl restart t12-ui` if fallback restarts are needed).
- A running `t12 preview` on port `8800` does not block updates by default; pass `--wait-preview` (or set
  `T12_WAIT_PREVIEW=1`) to defer updates during a demo.
- `T12_UPDATE_DOCS` defaults to `0` on Linux unless a `t12-docs` systemd unit exists, and `--stage-only` leaves an
  existing `current` symlink untouched unless `--link-current` is also passed.

### macOS (`launchd`)

Seed the first release from your checkout and install `com.t12.ui`, `com.t12.docs` (`t12-ui --serve-dir`), and `com.t12.updater`:

```sh
scripts/autoupdate.sh --seed-from /path/to/turbo-12f --stage-only --link-current --force
scripts/install-launchagents.sh --url https://<host>.<tailnet>.ts.net
```

`com.t12.updater` runs `~/t12/current/scripts/autoupdate.sh` every 3 minutes, logs to `~/t12/updater.log`, skips
downgrades when `~/t12/current` is ahead of `origin/main`, and rolls back automatically if `/signin` or `--status`
fails after restart.

### Self-hosted GitHub Actions runner (optional PR CI at $0)

If a repository admin wants PR checks from `.github/workflows/factory.yml` without GitHub-hosted runner billing
(note that workflow jobs default to `runs-on: ubuntu-latest` and must target `[self-hosted, t12-host]` to use it, and
the runner executes workflows as the installing OS user so only use it for private/trusted repos or under a separate
OS user):

```sh
GH_RUNNER_TOKEN=<REGISTRATION_TOKEN> scripts/setup-gh-runner.sh
```

## `t12-container`: running `t12` with no network

`t12-container ARGS...` runs `bin/t12 ARGS...` in a Docker container with `--network none`, a read-only root and no
capabilities. All factory state is in Postgres, which the container cannot reach, so the host side does the database
work for it:

1. `t12-container` reads `DATABASE_URL` (the pooled Neon endpoint) from its own environment (`~/.config/t12/env`),
   starts a **database broker** (`internal/db/broker.go`) on a unix socket `db.sock` inside a fresh private folder
   (`$TMPDIR/t12-broker-*`, mode 0700), and runs `docker run ...` as a child process.
2. The folder is mounted into the container at the same path and `T12_DB_BROKER=<folder>/db.sock` is set. `DATABASE_URL`
   is **not** passed. Inside, `db.FromEnv` sees `T12_DB_BROKER` and sends every SQL request to the socket.
3. The broker forwards `POST /sql` only (other paths are 404), adds the `Neon-Connection-String` header itself (a
   client-supplied one is dropped) and relays Neon's answer. Statements are the same ones `t12` runs on the host:
   inputs go in as flags and mounted scratch paths, outputs come back as the container's exit status and as rows the
   broker wrote.
4. When docker exits the broker stops, the folder is removed and `t12-container` exits with docker's status.

What this does and does not give: the credentials never enter the container and the container still has no network
interface, but while it runs the `t12` inside has the same read and write access to the database as the host's `t12`
(the broker does not parse SQL). Treat it as the factory itself, not as a sandbox for untrusted code; untrusted project
code runs in the lane cage and the verification containers, which get no broker. A bind-mounted unix socket works on a
Linux Docker engine; Docker Desktop and Colima on macOS cannot share a unix socket with the VM, so there run `t12`
directly on the host (it needs no container to reach the database).

## Portable container stack (Docker Compose + Tailscale sidecar)

Run the full factory (`t12-ui`, `t12`, `mise` toolchains, `docs-site`, and Tailscale Serve HTTPS + auto-login) inside
containers on any Linux or macOS Docker host with `docker-compose.yml` (project `t12`):

1. **Keep `T12_ROOT` identical on host and container, and place `compose.env` outside the checkout.** Sibling
   verification and red-team containers mount worktrees, `verify-home`, `TMPDIR`, and `OSVCache` directly from the
   host Docker daemon. Recommend `T12_ROOT=/var/lib/t12` on Linux (since the container runs as `root:root`; recover or
   bootstrap via `docker compose exec factory t12 ...` rather than host CLI calls) and `T12_ROOT=$HOME/t12` on macOS
   Colima `t12`. Copy `.env.compose.example` to `"$T12_ROOT/compose.env"` with mode `0600` so secrets never enter
   the Docker build context or updater `git clean`.
2. **Bootstrap sibling cage images and the offline OSV database:**

   ```sh
   scripts/bootstrap-cages.sh --root "$T12_ROOT" --user 0:0
   ```

3. **Start the stack** (`docker-compose.local.yml` uses `!reset` and requires Docker Compose v2.24.4+):

   ```sh
   docker compose -f docker-compose.yml --env-file "$T12_ROOT/compose.env" up -d --build
   ```

   For local access without Tailscale (`http://127.0.0.1:18790` and `http://127.0.0.1:18791`):

   ```sh
   docker compose -f docker-compose.yml -f docker-compose.local.yml --env-file "$T12_ROOT/compose.env" up -d --build
   ```

4. **Sign in to your harness and `gh` inside the container** (`t12-omp`, `t12-gh`, `t12-agy-config`, and
   `t12-agy-gemini` persist credentials across rebuilds and `autoupdate-docker.sh`, `entrypoint.sh` re-runs
   `gh auth setup-git` on startup, and `t12 preview` binds host `127.0.0.1:8800`):

   - **`omp` (default in `docker-compose.yml`):**

     ```sh
     docker compose -f docker-compose.yml --env-file "$T12_ROOT/compose.env" exec -it factory omp
     ```

   - **`agy` with a personal Antigravity plan (interactive OAuth code flow, persisted across container recreates):**

     Set `T12_HARNESS=agy`, `T12_MODEL=gemini-4-neon`, and `T12_THINKING=medium` in `"$T12_ROOT/compose.env"`, recreate
     the container, run `agy` once inside it, open the printed Google OAuth URL in any browser, and paste back the
     authorization code (credentials persist in `/root/.gemini/antigravity-cli/antigravity-oauth-token` and
     `/root/.config/antigravity/credential-user-scope` across rebuilds and work with `SSH_*` stripped):

     ```sh
     docker compose -f docker-compose.yml --env-file "$T12_ROOT/compose.env" exec -it factory agy
     ```

     Recreate the container and verify credentials survive without re-authenticating:

     ```sh
     docker compose -f docker-compose.yml --env-file "$T12_ROOT/compose.env" up -d --force-recreate factory
     docker compose -f docker-compose.yml --env-file "$T12_ROOT/compose.env" exec -T factory agy --model gemini-4-neon --effort medium -p "Reply with the single word: ready"
     ```

   - **`agy` with headless `GEMINI_API_KEY` or `AGY_ADC_AUTH`:** set `{"modelProvider": "gemini"}` in
     `/root/.gemini/antigravity-cli/settings.json` inside the container and add `GEMINI_API_KEY` (plus optional
     `GOOGLE_GEMINI_BASE_URL`) to `"$T12_ROOT/compose.env"`. For ADC, set `AGY_ADC_AUTH=true` (plus optional
     `GOOGLE_CLOUD_QUOTA_PROJECT` and `GOOGLE_CLOUD_LOCATION`) with `GOOGLE_APPLICATION_CREDENTIALS` pointing at a
     service account JSON file placed under `"$T12_ROOT"` (mode `0600`, already mounted) or in an extra read-only
     mount.

   - **Known limit (`#293`, `#303`):** image attachments in Context creator still require `omp` or `claude` (`agy`
     rejects images).

5. **Idle-safe container updates:** point `autoupdate-docker.sh` at `"$T12_ROOT/compose.env"` to pull `origin/main`, run
   the `go-test` stage, drain `t12-ui` and `active.lock`, recreate `factory` and `docs` cleanly, and roll back on failed
   health checks:

   ```sh
   T12_COMPOSE_ENV_FILE="$T12_ROOT/compose.env" scripts/autoupdate-docker.sh
   ```

### macOS with Colima

When running the container stack on macOS with Colima (with or without Docker Desktop), set `T12_ROOT` to an
absolute path under your home directory (shared via VirtioFS; replace `<you>` with your macOS username), keep
`DOCKER_SOCK=/var/run/docker.sock` (the daemon socket inside the Colima VM), and select Colima in
`"$T12_ROOT/compose.env"`:

```sh
T12_ROOT=/Users/<you>/t12
T12_CONTAINER_ENGINE=colima
T12_COLIMA_PROFILE=t12
```

`bootstrap-cages.sh` and `autoupdate-docker.sh` automatically discover `~/.colima/<profile>/docker.sock` (or start
the `t12` profile with `--runtime docker --vm-type vz --mount-type virtiofs` when stopped). To run background container
auto-updates on macOS via `launchd`, seed once (which also stages `autoupdate-docker.sh` and `container-engine.sh`
into `"$T12_ROOT/scripts/"`) and install the container updater LaunchAgent:

```sh
T12_COMPOSE_ENV_FILE="$T12_ROOT/compose.env" scripts/autoupdate-docker.sh --stage-only --link-current
scripts/install-launchagents.sh --container --root "$T12_ROOT" --env-file "$T12_ROOT/compose.env" --engine colima --colima-profile t12
```

## Sign in with GitHub

People can sign in with their GitHub account (the sign-in page shows "Continue with GitHub", and Settings → Security
has "Connect GitHub" and "Disconnect"). One GitHub App owned by the organisation serves production, staging and a
local `t12 ui` at once, because a GitHub App takes several callback URLs. Account matching rests on the numeric GitHub
user id (the login is only displayed).

The same sign-in is also each person's **GitHub connection** (see [Your connections](#your-connections)): the App's
user-to-server token is sealed per person and used for runs they start. It expires after eight hours and the factory
refreshes it with its refresh token before a run, so a person only signs in again when the refresh token lapses (about
six months).

Set both variables where the factory runs (the shell or env file of `t12 ui`, the Vercel project for the cloud). With
either missing, the button and both flows stay off:

```sh
T12_GITHUB_CLIENT_ID=Iv23...      # the GitHub App's Client ID
T12_GITHUB_CLIENT_SECRET=...      # a client secret generated on the App's page
T12_GITHUB_APP_SLUG=turbo-12f     # optional: the App's slug, for its install link when a person sees no installation
```

A person's GitHub sign-in creates a repository only in an account where the App is installed on **All repositories**
(a repository that does not exist yet cannot be on a selected list). The repository card and the Connections page
say so, with the App's install link, when the person's own account has no such installation.

The callback address is `<public address>/api/signin/github/callback`. The public address is `T12_PUBLIC_URL`, else
the Vercel URLs, else `--url`. GitHub accepts only a callback URL registered on the App, so set `T12_PUBLIC_URL` on
each Vercel environment to the address people open (`https://app.turbo-12f.ggff.net` in production,
`https://staging.turbo-12f.ggff.net` in staging).

Create the App at github.com/organizations/cone-labs/settings/apps/new with these settings and nothing else:

| Setting | Value |
| --- | --- |
| GitHub App name | any, for example `Turbo 12F Sign-in` |
| Homepage URL | `https://app.turbo-12f.ggff.net` |
| Callback URL (add all three) | `https://app.turbo-12f.ggff.net/api/signin/github/callback`<br>`https://staging.turbo-12f.ggff.net/api/signin/github/callback`<br>`http://127.0.0.1:8790/api/signin/github/callback` (a local `t12 ui`; add the exact address and port of yours) |
| Expire user authorization tokens | **on** (the default); the factory stores the refresh token sealed and renews the token itself |
| Request user authorization (OAuth) during installation | off |
| Webhook → Active | off (no webhook is needed) |
| Permissions | Account permissions → **Email addresses: Read-only**.<br>Repository permissions (so runs act as the person): **Contents: Read and write**, **Pull requests: Read and write**, **Issues: Read and write**, **Administration: Read and write** and **Repository creation: Read and write** (both needed to create a repository; GitHub otherwise answers "Resource not accessible by integration"), **Workflows: Read and write** (pushing `.github/workflows`), **Metadata: Read-only** (always on). |
| Where can this GitHub App be installed? | Any account: people sign in with it and **install it on their own account** (see below) |

Then generate a client secret on the App's page and copy the Client ID and the secret into the two variables. On the
cloud, add the same pair as GitHub Actions secrets `T12_GITHUB_CLIENT_ID` and `T12_GITHUB_CLIENT_SECRET` on
`T12_WORKFLOW_REPO`, so the worker can refresh a token during a long run.

A GitHub App user token can only reach repositories where the App is installed *and* the person has access. Each
person installs the App once on their own account (github.com/apps/<app-name>, "All repositories" so repositories the
factory creates for them are covered). When you add permissions to an App that people already authorised, GitHub asks
each of them to accept the new permissions the next time they sign in.

## Your connections

Connections are per person (the sidebar's **Connections** page, "Your connections"). A run uses the credentials of the
person who asked for it, end to end: locally and on the cloud worker.

| Connection | How a person connects it | What it is used for |
| --- | --- | --- |
| GitHub | Signing in or "Connect GitHub" (the App's user token, refreshed automatically) | Their repositories: create, push branches, pull requests, issues |
| agy | A Gemini API key (recommended), or their Google sign-in file chosen from disk, on their personal Google account or under a Google Cloud project's Gemini Enterprise licence (project ID and optional location) | Runs on the agy agent |
| omp | An Anthropic key and/or an OpenAI key, or omp's own sign-in file (`~/.omp/profiles/t12-worker/auth.json`) | Runs on the omp agent, direct conversation turns |

**Where the agy sign-in file is.** agy writes `~/.gemini/antigravity-cli/antigravity-oauth-token` only when it cannot
reach the system keyring; on a desktop it keeps the sign-in in the keyring and there is no file. Sign in once with
`DBUS_SESSION_BUS_ADDRESS=unix:path=/nonexistent agy` (then `/login`) to have agy write the file; the keyring sign-in
is untouched.

**agy and Google Cloud licences.** A Google sign-in alone uses the person's personal entitlement. Choosing *Google Cloud
project* on the agy connection adds the project ID and an optional location (default `global`); each run then gets
`{"gcp": {"project": …, "location": …}}` in the agy `settings.json` of its credential home, the setting agy reads to find
the Gemini Enterprise licence of that project, locally and on the cloud worker alike. Runs on a key or a personal
sign-in have that setting removed, so the host's own `gcp` project is never inherited, and the host's `AGY_ADC_AUTH` is
dropped so application default credentials never outrank a person's own licence. Manual step for the person: their
Google account must hold a Gemini Enterprise licence seat on that project (agy otherwise stops with "no Gemini
Enterprise license found for this account"), and the sign-in file must come from that account. *Test connection* checks
the ID and location format only; a run proves the rest. Not supported per person: Vertex AI on a service account or ADC
(`AGY_ADC_AUTH`); that stays an Operator setting of the host (below).

There is no separate Claude connection: Claude models run through omp on an Anthropic key. Each connection shows when a
run last used it and has a *Test connection* that asks the provider without running anything. How credentials are
protected: [connections-security.md](connections-security.md).

A credential is sealed with AES-256-GCM under `T12_PROJECT_ENV_KEY` (the key project variables use), bound to its owner
and kind, never logged and never sent back to a browser. Saving needs that key; without it the page says so.

How a run gets them: the local factory opens the person's connections when it starts a job and writes their sign-in
files into a private credential home (`T12_CREDENTIALS_HOME`, removed when the job ends). The cloud factory puts only a
random per-run reference (`credentials` workflow input, no secret) in the dispatch; the worker resolves it from the
database. A run whose person has not connected what it needs fails at once with "Connect … under Your connections
first" and never borrows another person's credential or the factory's.

**Factory-wide fallback is off, and is for Operators only.** The Operator can turn it on with `T12_SHARED_CREDENTIALS=1` (where `t12 ui` or the
Vercel function runs, and as the repository variable `T12_SHARED_CREDENTIALS` = `1` on `T12_WORKFLOW_REPO`, which also
releases `T12_GH_TOKEN`/`GITHUB_TOKEN` to the worker). Then **an Operator** with no GitHub connection of their own uses the
factory's GitHub account; a regular user never does, whatever the flag says. **agy and omp are never shared:** a run uses only the
agy and omp connections of the person who started its conversation (a retry or resume by someone else keeps using the
starter's), never another member's and never the factory's own. The factory's own `GITHUB_TOKEN` still dispatches the worker workflow either way.

**What needs a connection.** Starting or continuing a conversation (composer, board Start, answer, build, retry, resume)
needs an AI: agy, or omp with an Anthropic key, an OpenAI key or omp's sign-in. Creating a project, which creates its repository
(confirming the plan of a new project, creating or connecting a project), needs the person's own GitHub. The server answers
409 with "Connect agy or omp under Your connections to start a conversation." / "Connect GitHub under Your connections to
create the project."; the session says it up front (`can`), so pages disable the button and offer the connection. Reading
conversations and confirming a change in an existing project's conversation (given an AI) stay allowed.

How an account is matched: a GitHub account already linked (by its numeric id, never its login, which can be renamed)
signs in; otherwise a person whose address equals a *verified* GitHub email is linked and signed in; otherwise a new
account is created for the primary verified GitHub email, linked to the GitHub id, and signed in (GitHub proves the
address, so no mail is needed). An account with no verified, non-placeholder address is refused. "Disconnect" is refused while GitHub is the account's only way in (no password, no Tailscale
login, and no SMTP to send a sign-in link).

## Recovery

Shell access to the host outranks the app: `bin/t12 ui --bootstrap --url <address>` prints a one-time Operator
link even when every Operator account is lost, and `bin/t12 access set-password --email <email> --operator`
sets or resets an Operator password directly from the shell.
