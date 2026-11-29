# Hosting `t12 ui`

`t12 ui` is one process on the factory host. It reads the state home, binds to `127.0.0.1:8790` and asks
everyone to sign in, even on localhost: the network is never trusted. Nothing else of the factory listens on
the network.

## Solo: your own machine

A laptop is enough when you are the only person using the factory.

```bash
factory/bin/t12 ui
```

By default `t12 ui` and the new-flow `t12` commands store state in `~/t12/home` (override with `--home` or `T12_HOME`),
with project repositories, logs, and caches unified under `~/t12/`.

Open `http://127.0.0.1:8790` on the same machine and sign up: the first person to sign up becomes the Operator, but
only when the page is opened on the machine itself (`127.0.0.1` or `localhost`), never through a tunnel or another
address. The first start also prints a one-time link that does the same. Users can sign in with email and password
(set in the account menu, when asking for access or inviting, or via `factory/bin/t12 access set-password`), or ask for
access on the sign-in page for an Operator to approve on the People page. Without SMTP, sign-in links for anyone you
invite are printed in the same terminal, for you to pass on.

## Shared: an always-on Linux host

Other people (the acceptor, team members, bug-bash testers) need the factory reachable when you are not at your
laptop. Use an always-on Linux host: a small VM or a box with 4 vCPUs, 8 GB of memory and 60 GB of disk, with a
Docker daemon for the cage, set up with `factory/scripts/setup.sh`. When the host is down, every link to the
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
factory/bin/t12 ui --url https://factory.example.com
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
factory/scripts/evaluation-profile.sh ~/t12/home ~/t12/bakery-blog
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
2. **Start the app:** `factory/bin/t12 ui --home ~/t12-demo/live/home`. Open the link it prints to become the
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
factory/scripts/autoupdate.sh --seed-from /path/to/ConvoRelay --stage-only --link-current --force
factory/scripts/install-launchagents.sh --url https://<host>.<tailnet>.ts.net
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
GH_RUNNER_TOKEN=<REGISTRATION_TOKEN> factory/scripts/setup-gh-runner.sh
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
containers on any Linux or macOS Docker host with `factory/docker-compose.yml` (project `t12`):

1. **Keep `T12_ROOT` identical on host and container, and place `compose.env` outside the checkout.** Sibling
   verification and red-team containers mount worktrees, `verify-home`, `TMPDIR`, and `OSVCache` directly from the
   host Docker daemon. Recommend `T12_ROOT=/var/lib/t12` on Linux (since the container runs as `root:root`; recover or
   bootstrap via `docker compose exec factory t12 ...` rather than host CLI calls) and `T12_ROOT=$HOME/t12` on macOS
   Colima `t12`. Copy `factory/.env.compose.example` to `"$T12_ROOT/compose.env"` with mode `0600` so secrets never enter
   the Docker build context or updater `git clean`.
2. **Bootstrap sibling cage images and the offline OSV database:**

   ```sh
   factory/scripts/bootstrap-cages.sh --root "$T12_ROOT" --user 0:0
   ```

3. **Start the stack** (`docker-compose.local.yml` uses `!reset` and requires Docker Compose v2.24.4+):

   ```sh
   docker compose -f factory/docker-compose.yml --env-file "$T12_ROOT/compose.env" up -d --build
   ```

   For local access without Tailscale (`http://127.0.0.1:18790` and `http://127.0.0.1:18791`):

   ```sh
   docker compose -f factory/docker-compose.yml -f factory/docker-compose.local.yml --env-file "$T12_ROOT/compose.env" up -d --build
   ```

4. **Sign in to your harness and `gh` inside the container** (`t12-omp`, `t12-gh`, `t12-agy-config`, and
   `t12-agy-gemini` persist credentials across rebuilds and `autoupdate-docker.sh`, `entrypoint.sh` re-runs
   `gh auth setup-git` on startup, and `t12 preview` binds host `127.0.0.1:8800`):

   - **`omp` (default in `docker-compose.yml`):**

     ```sh
     docker compose -f factory/docker-compose.yml --env-file "$T12_ROOT/compose.env" exec -it factory omp
     ```

   - **`agy` with a personal Antigravity plan (interactive OAuth code flow, persisted across container recreates):**

     Set `T12_HARNESS=agy`, `T12_MODEL=gemini-4-neon`, and `T12_THINKING=medium` in `"$T12_ROOT/compose.env"`, recreate
     the container, run `agy` once inside it, open the printed Google OAuth URL in any browser, and paste back the
     authorization code (credentials persist in `/root/.gemini/antigravity-cli/antigravity-oauth-token` and
     `/root/.config/antigravity/credential-user-scope` across rebuilds and work with `SSH_*` stripped):

     ```sh
     docker compose -f factory/docker-compose.yml --env-file "$T12_ROOT/compose.env" exec -it factory agy
     ```

     Recreate the container and verify credentials survive without re-authenticating:

     ```sh
     docker compose -f factory/docker-compose.yml --env-file "$T12_ROOT/compose.env" up -d --force-recreate factory
     docker compose -f factory/docker-compose.yml --env-file "$T12_ROOT/compose.env" exec -T factory agy --model gemini-4-neon --effort medium -p "Reply with the single word: ready"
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
   T12_COMPOSE_ENV_FILE="$T12_ROOT/compose.env" factory/scripts/autoupdate-docker.sh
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
T12_COMPOSE_ENV_FILE="$T12_ROOT/compose.env" factory/scripts/autoupdate-docker.sh --stage-only --link-current
factory/scripts/install-launchagents.sh --container --root "$T12_ROOT" --env-file "$T12_ROOT/compose.env" --engine colima --colima-profile t12
```

## Sign in with GitHub

People can sign in with their GitHub account (the sign-in page shows "Continue with GitHub", and Settings → Security
has "Connect GitHub" and "Disconnect"). One GitHub App owned by the organisation serves production, staging and a
local `t12 ui` at once, because a GitHub App takes several callback URLs. The factory stores only the numeric GitHub
user id and the login (for display); it never keeps a GitHub token.

Set both variables where the factory runs (the shell or env file of `t12 ui`, the Vercel project for the cloud). With
either missing, the button and both flows stay off:

```sh
T12_GITHUB_CLIENT_ID=Iv23...      # the GitHub App's Client ID
T12_GITHUB_CLIENT_SECRET=...      # a client secret generated on the App's page
```

The callback address is `<public address>/api/signin/github/callback`. The public address is `T12_PUBLIC_URL`, else
the Vercel URLs, else `--url`. GitHub accepts only a callback URL registered on the App, so set `T12_PUBLIC_URL` on
each Vercel environment to the address people open (`https://app.cone-orgs.ggff.net` in production,
`https://staging.cone-orgs.ggff.net` in staging).

Create the App at github.com/organizations/cone-labs/settings/apps/new with these settings and nothing else:

| Setting | Value |
| --- | --- |
| GitHub App name | any, for example `Turbo 12F Sign-in` |
| Homepage URL | `https://app.cone-orgs.ggff.net` |
| Callback URL (add all three) | `https://app.cone-orgs.ggff.net/api/signin/github/callback`<br>`https://staging.cone-orgs.ggff.net/api/signin/github/callback`<br>`http://127.0.0.1:8790/api/signin/github/callback` (a local `t12 ui`; add the exact address and port of yours) |
| Expire user authorization tokens | on (the default); the factory uses a token once |
| Request user authorization (OAuth) during installation | off |
| Webhook → Active | off (no webhook is needed) |
| Permissions | Account permissions → **Email addresses: Read-only**. No repository, organisation or other account permission. |
| Where can this GitHub App be installed? | Any account (people authorize it to sign in; it is never installed) |

Then generate a client secret on the App's page and copy the Client ID and the secret into the two variables.

How an account is matched: a GitHub account already linked (by its numeric id, never its login, which can be renamed)
signs in; otherwise a person whose address equals a *verified* GitHub email is linked and signed in; otherwise the
person asks for access like any new email sign-up and waits for an Operator to approve, so GitHub never creates an
account by itself. "Disconnect" is refused while GitHub is the account's only way in (no password, no Tailscale
login, and no SMTP to send a sign-in link).

## Recovery

Shell access to the host outranks the app: `factory/bin/t12 ui --bootstrap --url <address>` prints a one-time Operator
link even when every Operator account is lost, and `factory/bin/t12 access set-password --email <email> --operator`
sets or resets an Operator password directly from the shell.
