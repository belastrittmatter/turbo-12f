# Neon Postgres is the only source of truth

Status: accepted. Applies to every store listed in the inventory below.

## Context

The factory keeps its state in a directory (the state home, `$T12_HOME`, default `~/t12/home`, plus sibling project
directories) guarded by `flock` files, and in the cloud build it mirrors that directory into a GitHub repository
(`internal/cloud/ghstate`). That ties a conversation to one machine, makes the cloud worker and the Vercel function
disagree about what exists, and gives us no way to ask "how long did the engineer lane take across the last 50
conversations?".

## Decision

1. **Neon Postgres is the only durable store.** Accounts, sessions, teams, projects, conversations, context and intake
   state, run records, hash-chained event logs, evidence blobs, decisions, notifications, observer state, preferences,
   project variables (still encrypted), cloud jobs, board issues and metrics all live in Postgres. There is no local
   file-store fallback and no local mode: a process without `DATABASE_URL` stops at startup with a clear error
   (`db.ErrNoDatabaseURL`).
2. **Local disk is disposable compute scratch only**: git worktrees and checkouts, build and dependency caches, cages,
   merge scratch, temp files. Everything on it can be rebuilt from GitHub plus the database.
3. **File locks become database leases or constraints** (`leases` table, optimistic revisions, unique constraints).
4. **Access is the standard library**: Neon's HTTPS SQL API (`POST https://<host>/sql`, header
   `Neon-Connection-String`; a body `{"queries":[...]}` is one transaction). No Postgres driver. Package `internal/db`.
5. **One schema, versioned migrations**, embedded in the binary (`internal/db/schema`), applied idempotently at start-up
   under an advisory lock.
6. **Old homes are imported once**, byte-exact for the hash chains: `t12 db import --home DIR`.

### Connection

* `DATABASE_URL` is the **pooled** endpoint and is what every process uses (app traffic, migrations, import). The HTTP API
  is stateless per request, so session features that need a direct connection are not available and not needed.
  `DATABASE_URL_UNPOOLED` is not used by the factory.
* Tests use `T12_TEST_DATABASE_URL` (database `t12_test`). `dbtest.New(t)` gives each test its own freshly migrated
  schema, dropped at the end; it skips with a message when the variable is unset and refuses a URL whose database name
  does not contain `test`. Tests never touch `neondb` and never read `DATABASE_URL` (`dbtest` refuses a test URL equal
  to it).
* The test database may be a local Postgres behind `cmd/t12-neon-local`, a standard-library shim that answers Neon's
  `POST /sql` protocol over `internal/db/pgwire` (`scripts/test-db.sh`). `T12_DB_ENDPOINT` redirects `internal/db` to
  it; the override is honoured only when set and only for https, unix or loopback http. Production stays Neon-only.

### Neon HTTP limits the design stays inside

From the Neon serverless driver documentation ("Use the driver over HTTP"): request and response bodies over HTTP are
limited to **64 MB** each; earlier limits of 1 MB / 10 MB were raised, and the 15 s proxy timeout was removed
(changelog 2023-08-16, 2023-10-11, 2024-04-05). `bytea` parameters and results travel as hex in JSON, so they cost 2x.
Therefore:

* evidence blobs are chunked at **1 MiB** (`db.BlobChunkSize`); a request carries at most ~4 MiB of raw chunk data
  (about 8 MiB on the wire) and a read fetches at most 16 MiB raw per response, so a blob of any size moves in several
  requests and no request nears 64 MB;
* `ReadEvents` pages 500 rows per request;
* a client attempt times out at 30 s (`Config.Timeout`) because a Vercel function has its own deadline;
* a `Batch` is one transaction, so keep a batch under ~8 MiB of parameters.

## Inventory of persisted state

"Owner" is the Go package that reads and writes it today. Concurrency: **flock** = exclusive `flock` on a `.lock` file;
**atomic** = temp file + rename, no lock; **mutex** = in-process only. Immutability: **append-only**, **write-once**,
**mutable** (rewritten in place). `H` is the state home, `P` a sibling project directory.

### Event logs and request folders (internal/record, internal/model)

| # | Path pattern | Owner | Concurrency / locking | Immutability | Neon target |
|---|---|---|---|---|---|
| 1 | `H/requests/<req>/events.jsonl` | `record` (`appendLocked`, `readEvents`, `Verify`) | flock `events.lock` (try for 10 s); torn last line truncated before append | append-only, hash-chained (genesis `t12-request-genesis:<req>`) | `events`, stream `request:<req>` |
| 2 | `H/requests/<req>/events.lock` | `record` (`withFlock`) | the lock itself | - | gone; `AppendChained` is atomic (seq + prev checked in one INSERT) |
| 3 | `H/requests/<req>/**` blobs: `evidence/NNNN-<name>`, `reports/<role>-<step>.json`, `decisions/<id>.json`, `lanes/<unit>.json`, `context/state.json`, `context/draft/*` | `record` (`Blob`, `Evidence`, `ReadBlob`, `VerifyRef`), `roles/context` | under `events.lock`; blob name picked from the event count | write-once, except `context/state.json` and `context/draft/*` (mutable) | `blobs` + `files` scope `request:<req>` (byte-exact, so `Ref{path,sha256,bytes}` still verifies); structured copies below |
| 4 | `H/requests/<req>/ui-meta.json` (`convMeta`: title, pinned, archived) | `ui` (`updateConvMeta`) | process mutex, tmp + rename | mutable, deleted when empty | `conversations` columns `pinned`, `archived`; the person's own title is `conversations.doc.ui_title` because `conversations.title` is the title the request was opened with (`uistate.SetTitle`/`SetPinned`/`SetArchived`) |
| 5 | `H/requests/<req>/context/state.json` (role-context state: turns, pending, questions, draft, `mock_ui`, mock comments, confirmed, issues) | `roles/context` (`saveState`/`loadState`) | request locks `confirm` -> `context` -> `ask` (flock, try) | mutable | `documents` kind `context-state`, key `<req>` (CAS on `rev`) |
| 6 | `H/requests/<req>/reports/<role>-<step>.json` (`RoleReport`) | `record` (`WriteReport`/`Reports`) | `events.lock` | write-once | `role_reports` |
| 7 | `H/requests/<req>/decisions/<id>.json` (`Decision`) | `record` (`WriteDecision`/`Decisions`) | `events.lock` | write-once | `decisions` scope `<req>` |
| 8 | `H/requests/<req>/lanes/<unit>.json` | `record` | `events.lock` | write-once | `files` (byte-exact); lane tables are derived from events |
| 9 | `H/runs/<id>.json` (`model.Run`, open JSON) | `model` (`SaveRun`/`ReadRun`) | flock `runs/<id>.lock` (try 2 s) | mutable | `runs` (CAS on `rev`) |
| 10 | `H/runs/<id>.events.jsonl` (genesis `t12-genesis:<task>`, also archived/superseded logs) | `model` (`AppendEventTo`) | `runs/<id>.lock` | append-only, hash-chained | `events`, stream `run:<name>` |
| 11 | `H/runs/<id>/lanes/<unit>.json` | `model` (`SaveLane`/`LoadLane`) | flock `runs/<id>/lanes/<unit>.lock` (try 2 s) | mutable | `lanes` owner `<id>` |
| 12 | `H/runs/<id>.lock`, `H/runs/<id>/lanes/<unit>.lock`, `H/runs/<id>/integration.lock` | `model` (`WithRunLock`, `WithLaneLock`, `WithIntegrationLock`) | fixed order lane -> integration -> run; try 2 s | - | leases `run:<id>`, `lane:<id>:<unit>`, `integration:<id>` |
| 13 | `H/evidence/<task>/**` | `model.EvidenceDir`, `evidence` | atomic | write-once | `blobs` + `files` scope `run:<task>` |
| 14 | `H/config.json` (repo, trunk binding of a home) | `cli init` | `active.lock` shared | mutable | `documents` kind `home-config` |
| 15 | `H/active.lock` | `record` (`AcquireActivity`, `TryExclusiveActivity`); `t12-ui --drain` | shared flock for every CLI command, exclusive try-lock to drain | - | leases `activity:<owner>` (many holders); drain = no live `activity:` lease |
| 16 | `H/<name>.lock`, `H/requests/<req>/<kind>-<req>.lock` (`context`, `ask`, `confirm`, `run`, `run-merge`, `release`) | `record` (`Lock`, `LockWait`, `LockRequest`) | exclusive; `Lock` tries 10 s, `LockWait` blocks | - | leases `home:<name>`, `req:<kind>:<req>` |

### Accounts and access (internal/access, internal/ui)

| # | Path pattern | Owner | Concurrency / locking | Immutability | Neon target |
|---|---|---|---|---|---|
| 17 | `H/access/access.json` (`State`: users, teams, workspaces, tokens, sessions, testers, asking) | `access` (`Store.update`) | flock `access/lock`, blocking, held for the whole read-modify-write | mutable (full rewrite) | `users`, `auth_tokens`, `sessions`, `access_pending`, `team_members`, `workspaces`, `testers` (row operations; no lock) |
| 18 | `H/access/log.jsonl` | `access` (`appendLog`) | `access/lock` | append-only | `log_entries` stream `access` |
| 19 | `H/access/notifications/<hash(email)>.json` (`NotificationState`: read, dismissed) | `access` (`UpdateNotifications`) | flock `<file>.lock`, blocking | mutable | `documents` kind `notifications`, key `<email>` (`UpdateDoc`) |
| 20 | `H/access/profiles/<hash(email)>.json` (`UserProfile`) | `access` (`SaveProfile`) | atomic only | mutable | `documents` kind `user-profile`, key `<email>` |
| 21 | `H/access/inbox-sent.json` | `ui` (`MailInbox`), `uistate` | none (atomic) | mutable | `documents` kind `inbox-sent` |
| 22 | `H/access/agent.json` | `ui` (`agentSetting`), `uistate` | none (atomic) | mutable | `documents` kind `ui-agent` |
| 23 | `H/access/mode.json` (approval mode) | `approvals` (`ReadMode`) | atomic | mutable | `documents` kind `approval-mode` |
| 24 | `H/access/commands/*` staged action and image files | `ui` (`stageCommandJSON`, `stageCommandBytes`, image upload) | atomic | write-once | scratch for staging; uploaded images -> `files` scope `request:<req>` |
| 24a | audience view (client or factory), kept by the browser in localStorage `t12-audience:<email>` | `ui` (`saveAudience`, session `audienceView`), `uistate` | browser only | mutable | `documents` kind `user-prefs`, key `<email>`; localStorage stays as an optimistic cache and the server value wins on sign-in |

### Factory records (record, cloud, projectenv, observer, approvals)

| # | Path pattern | Owner | Concurrency / locking | Immutability | Neon target |
|---|---|---|---|---|---|
| 25 | `H/projects.json` (`[]ConnectedProject`) | `record` (`ConnectedProjects`, `writeProjectsLocked`) | flock `projects.lock` (blocking) | mutable | `projects` |
| 26 | `H/projects/<slug>/{config,preferences,meta}.json` (GitHub project snapshot cache) | `cloud/backend` | atomic | mutable (cache of GitHub) | `project_snapshots` |
| 27 | `H/project-env/<project>.json` (`sealed` vars: name, environments, nonce, cipher) | `projectenv` | flock `project-env.lock` | mutable | `project_env_vars` |
| 28 | `H/project-env/key` (32-byte master key, `O_EXCL`) | `projectenv` (`aead`) | `project-env.lock` | write-once | **not stored in the database**: env var `T12_PROJECT_ENV_KEY` (a Vercel secret). The importer step for projectenv re-encrypts nothing; it verifies the key decrypts every imported variable |
| 29 | `H/cloud/jobs/<key>.json` (`JobRecord`) | `cloud/backend` (`SaveJob`/`LoadJob`) | none (atomic) | mutable | `cloud_jobs` |
| 30 | `H/jobs/<id>.json`, `H/tasks/**`, `H/jobs/<id>/**` artifacts | `cloud/backend` | none (atomic) | mutable / write-once | `cloud_tasks`; job artifacts -> `files` scope `job:<id>` |
| 31 | `<stateDir>/requests/**`, `<stateDir>/access/**` mirrored into a GitHub repo | `cloud/ghstate` (`Store`, `writeRel`) | mutex | mutable | **deleted**: the same entities live in the tables above |
| 32 | `H/observer.json` is `H/access/observer.json` (`Setting`) | `observer` (`WriteSetting`) | none (atomic) | mutable | `documents` kind `observer-setting` |
| 33 | `H/observer/log.jsonl` (`Entry`) | `observer` (`Loop.finish`) | none (append) | append-only | `log_entries` stream `observer` |
| 34 | `H/observer/inflight.json` | `observer` (`Loop.mark`) | none (atomic) | mutable | `documents` kind `observer-inflight` |
| 35 | `H/approvals/<hour>/<id>.json` and `<id>.decision.json` | `approvals` (`Ask`, decision) | atomic | ask write-once, decision write-once | `approvals` (`doc`, `decision`) |
| 36 | `H/decisions/<id>.json` (`record.Decision` written by `cli config`) | `cli` | atomic | write-once | `decisions` scope `''` |

### Role and rollup state

| # | Path pattern | Owner | Concurrency / locking | Immutability | Neon target |
|---|---|---|---|---|---|
| 37 | `H/context/<id>/{state.json,transcript.jsonl,events.jsonl,inputs/*,work/*}` | `contextcreator` | flock `context/<id>/lock` (try 2 s) | state mutable, logs append-only | `documents` kind `context-creator`; `log_entries` streams `context:<id>:transcript`, `context:<id>:events`; inputs -> `files` scope `context:<id>`; `work/` is scratch |
| 38 | `H/release/<project>/{signoffs.jsonl,holds.jsonl,checks/<tree>.json}` | `roles/release` (`Ledger`) | none | logs append-only; checks write-once | `log_entries` streams `release:<project>:signoffs` / `:holds`; `documents` kind `release-checks`, key `<project>/<tree>` |
| 39 | `H/artifacts/<project>/<tree>/{artifact.json,dist/**}`, `promotions.jsonl` | `roles/devops` (`KeepArtifact`, `Promotions`) | atomic dir rename | write-once; log append-only | `documents` kind `artifact`; `log_entries` stream `promotions:<project>`; `dist/` is a rebuildable cache of the tree (rebuild from GitHub) |
| 40 | `H/sre/<project>/fingerprints.json` | `roles/sre` | none | mutable | `documents` kind `sre-fingerprints` |
| 41 | `H/deslop/stats.json` + `H/deslop-stats.lock`; `H/proposals/<name>.json` | `roles/deslop`, `roles/strategist`, `rollup` | flock `deslop-stats.lock`; proposals atomic | mutable | `documents` kinds `deslop-stats`, `proposal` (CAS replaces the lock) |
| 42 | `H/limits.json` (calibrated defaults) | `limits` | atomic | mutable | `documents` kind `limits` |
| 43 | `H/merge-queue.lock`, `H/queue.lock`, `H/runner.lock`, `H/deps-cache-<key>.lock`, `H/ui-baseline-<hash>.lock` | `mergequeue`, `queue`, `drive`, `roles/devops`, `roles/uicheck` | exclusive; some blocking forever, `queue.lock` and `runner.lock` try once | - | leases `home:merge-queue`, `queue:admission`, `runner:<host-or-home-id>`, `home:deps-cache-<key>`, `home:ui-baseline-<hash>` |
| 44 | `H/state-layout.json`, `H/migrate.lock` | `migrate` | flock `migrate.lock` | write-once | obsolete: `schema_migrations` plus the importer replace the layout migrations; delete package `migrate` after cutover |
| 45 | in-memory FactoryBench report queue (`fbreport.Sender`, shells out to `factorybench emit`) | `adapters/fbreport` | mutex | mutable | `outbox` topic `factorybench`, `dedupe_key` = event identity, so a crashed process loses nothing |
| 46 | `cloud/llm` `transcript.jsonl`, UI job logs `<jobDir>/<slot>.log`, `adapters/docs` log | `cloud/llm`, `ui`, `adapters/docs` | none / mutex | append-only | `log_entries` streams `llm:<session>`, `job-log:<key>`, `docs:<project>` |

### Stays local (compute scratch, rebuilt from GitHub + database)

Git worktrees and checkouts (`worktrees/`, `checkouts/`, project directories `P`), `merge-scratch/`, `verify/`,
`verify-home/`, `deps-cache/`, `qc-cache/`, `cache/`, agent scratch homes (`agyrpc`, `ccrpc`, `drive` omp/agy dirs,
cage scratch), `runs/runner.log` and worker logs (diagnostics; the process log is the record), mutation and runner
temp files, `/tmp/t12-timed-run.lock` (serialises CPU-timed test runs on one host; a host-local resource, so it stays
an `flock`), `.t12/project.json` and `.t12/preferences.json` (these live in the project's git repository, not in the home).

`internal/store` keeps its pure helpers (`SHA256`, `Canonical`, `Decode`, path checks) because hashing and scratch files
still need them. Its durable-write helpers (`SaveJSON`, `AtomicWrite` for state, `AppendJSONLine`) must have no state
callers left at cutover.

## Schema

Embedded migrations in `internal/db/schema/migrations`: `0001_infra`, `0002_identity`, `0003_factory`, `0004_board`,
`0005_metrics`, `0006_access`. Once merged a migration is never edited (its checksum is recorded; an edited file is refused); change
the schema with a new numbered file.

**Infrastructure (0001)**

| Table | Purpose |
|---|---|
| `leases(name pk, owner, generation, acquired_at, renewed_at, expires_at)` | locks with a TTL, DB clock |
| `events(stream, seq) pk, prev_hash, hash, line bytea, doc jsonb, created_at` | hash-chained logs; `line` is the verbatim line; a trigger refuses UPDATE, DELETE and TRUNCATE (only `PurgeEvents` deletes a whole stream) |
| `blobs(sha256 pk, size, chunks)`, `blob_chunks(sha256, idx) pk, data bytea` | content-addressed evidence, 1 MiB chunks |
| `files(scope, path) pk, sha256 -> blobs, bytes, rev` | named files in a scope (`request:<id>`, `run:<id>`, `job:<id>`, `context:<id>`) |
| `documents(kind, key) pk, doc jsonb, rev` | small mutable JSON with optimistic concurrency |
| `log_entries(id, stream, at, line jsonb)` | plain append-only JSON-lines logs |
| `outbox(id, topic, dedupe_key, payload, attempts, run_after, locked_by, locked_until, done_at, last_error)` | deferred delivery |

**Identity (0002)**: `users`, `auth_tokens`, `sessions`, `access_pending`, `team_members` (project access levels),
`workspaces`, `testers`. Tokens and sessions hold `hash(secret)` only.

**Access (0006)**: `access_head(rev)`, one row bumped by every multi-row access write (see below); `workspace_members`
(team role, plus `invited_by`/`invited_at` while an invite is pending), `workspace_projects` (a project belongs to at most
one team); `testers.project` is renamed `request_id`; `workspaces.doc` holds name, description, creator.

`internal/access` reads one consistent snapshot of the identity tables (a single statement), lets the operation change it in
memory, and writes only the rows that differ in one `Batch` whose first statement is
`UPDATE access_head SET rev = CASE WHEN rev = $read THEN $read + 1 ELSE -1 END`. A writer with a stale snapshot violates
`access_head_rev_check`, the transaction rolls back (log line included) and the operation runs again on fresh data, so there is
no lock. Sign-out and single-row reads bypass it. Notifications and profiles are `documents`; the access log is
`log_entries` stream `access`, written in the same transaction as the change.

**Factory (0003)**: `projects`, `project_snapshots`, `project_env_vars`, `conversations` (request id, project, team,
created_by, title, pinned, archived, phase, last_seq, last_event_at, doc), `runs`, `lanes`, `decisions`, `role_reports`,
`approvals`, `cloud_jobs`, `cloud_tasks`.

**Board (0004)**: `board_issues(id, project, number, title, body, col in backlog|implement|verify|done, position,
confidence 0..5, assignee, labels, request_id, pr_url, gh_repository, gh_number, gh_url, gh_node_id, gh_updated_at,
gh_etag, gh_synced_at, sync_error, ...)` unique on `(project, number)` and on `(gh_repository, gh_number)`;
`board_sync(project pk, next_number, cursor, since, etag, last_synced_at, last_error)`.

**Metrics (0005)** (every row has a caller-chosen stable key, so recording is an idempotent upsert):

* `agent_spans(span_id pk, conversation_id, project, run_id, lane, role, mode, harness, model, started_at, ended_at,
  tokens_in, tokens_out, tokens_cache_read, tokens_cache_write, cost_usd, tool_calls, tool_failures, exit, error, attrs)`
* `human_waits(wait_id pk, conversation_id, project, run_id, lane, kind, waiting_on, asked_at, answered_at, attrs)`
* `sloppiness_samples(id, sample_key unique, scope in ui|code|questions, metric, value, unit, project, conversation_id,
  run_id, observed_at, source, dims)`

JSON documents (`documents`, `runs.doc`, ...) are `jsonb`: key order, whitespace and `1.0` vs `1` are not preserved.
Anything whose bytes are hashed must not live there: use `events` (verbatim `line`) or `blobs`.

## Store contract (what a migration slice must do)

1. **Take a `*db.Client`, never a path.** A store's constructor receives the client (from `schema.Open(ctx)` at process
   start, `dbtest.New(t)` in tests). `schema.Open` reads `DATABASE_URL`, migrates, and returns `ErrNoDatabaseURL` when it
   is unset; call it once in `main`, fail fast, and pass the client down. No global client, no package-level fallback.
2. **Delete the file store in the same change.** No dual write, no read-through, no `if file exists`. Remove the flock
   code, the `.lock` files, the mutexes that only guarded a file, and the callers of `store.SaveJSON`/`AppendJSONLine`
   for that state. The importer is the only code that reads the old layout.
3. **Concurrency without locks.**
   * Read-modify-write of one small record: `UpdateDoc` (documents), or a `rev` compare-and-swap you write for your own
     table (`UPDATE ... WHERE rev = $n`, zero rows means retry). Never read then blindly write.
   * Append to a hash chain: `AppendChained(ctx, stream, genesis, build)`. `build(seq, prev)` must be pure (it can run
     again after a lost race) and returns the finished `EventRow` whose `Line` is the exact JSON line your verifier
     hashes; you hash with the same code you use today. A name derived from `seq` (an evidence file) belongs inside
     `build`. Write the blob first (`PutBlob` is idempotent, orphans are harmless), append the event second.
   * Several rows that must change together: `Batch` (one transaction). Statements in a batch cannot read each other's
     results in Go; put the guard in SQL (`INSERT ... SELECT ... WHERE`, `UPDATE ... WHERE rev = $n`).
   * Mutual exclusion over long work or across hosts (one runner, one merge, one lane): a lease. Use
     `WithLease(ctx, name, ttl, wait, fn)`; `fn`'s context is cancelled if the lease is lost. Hold nothing across a
     user prompt. Short critical sections should use CAS instead of a lease.
4. **Idempotency decides retries.** `Query`/`QueryRow` and `Idem`/`ExecIdem` statements are retried on transient 5xx and
   network errors; `Exec` is never retried. Mark a write `Idem` only if repeating it leaves the same state (an upsert, a
   delete by key, `ON CONFLICT DO NOTHING`). An INSERT that mints an id is not idempotent unless the caller supplies the id.
5. **Errors are typed.** `errors.Is(err, db.ErrUnique | ErrForeignKey | ErrSerialization | ErrNotFound | ErrTransient |
   ErrChainConflict | ErrRevMismatch | ErrLeaseHeld | ErrLeaseLost)`; `db.IsUnique(err, constraint)`; `errors.As(err,
   &*db.Error)` for SQLSTATE and constraint. Map them to your package's existing errors at the boundary; do not leak
   SQL text to users. Parameters are never logged and the connection string never appears in an error.
6. **Time is the database's** for leases; elsewhere store `timestamptz` (UTC). Old files hold unix seconds as floats
   (`created`, `ts`, `at`): convert in the importer, not in readers. Event lines keep their float `ts` untouched because it is
   inside the hashed bytes.
7. **Keep documents small.** `documents.doc` is for records of a few KB. Anything that grows without bound is a table or a
   `log_entries` stream; anything binary or hashed is a blob; anything over a few MB goes through `PutBlob`.
8. **Secrets.** Project variables stay encrypted by `projectenv` with a key from `T12_PROJECT_ENV_KEY`; the database never
   holds the key. Password hashes and tokens are columns; never log them.
9. **Stateless processes.** The Vercel function and the cloud worker keep no state between requests: caches may exist but a
   cache miss must be correct. `last_seq`/`last_event_at` on `conversations` (updated in the same batch as the append, see
   below) replace the `stat(events.jsonl)` cache keys in `ui/homecache.go`.
    **Round trips are the cost.** A request over Neon's HTTP API costs a network round trip (about 40 ms from the
    same region, more from far away), so a page must make a bounded number of them however many conversations there are.
    Two process-local caches make that possible; both live in the `db.Client` (`Client.Memo`) and a cache miss is always
    correct: the event cache (`record.Home.WithEventCache`, `eventcache.go`) keeps the verified prefix of each request's
    append-only log and fetches only newer events (`PrimeEvents` fills many logs with one query, and a result stamped
    with `last_seq` N is never built from fewer than N events); the blob cache keeps blobs by sha256, which never
    change. The home page also stores what it derives (`documents` kind `ui-home-summary`: one summary per conversation,
    one per release gate) with the stamp it was derived for (`last_seq`, `last_event_at` and the context state's revision;
    for a gate, the ledger, every conversation and the repository's staging refs) and the build that wrote it. A
    summary is used only while its stamp is the current one, so deleting all of that kind (`uistate.DropSummaries`) is
    always safe; `T12_UI_SUMMARY_STORE=off` turns them off.
10. **Tests.** Use `dbtest.New(t)` (own schema, parallel-safe, dropped on cleanup). Do not use `public` or `neondb`. A test
    that needs the database must skip, not fail, when `T12_TEST_DATABASE_URL` is unset (`dbtest` does this).
11. **Metrics are written where the work happens**, with a stable key (`span_id`, `wait_id`, `sample_key`), so a retried or
    replayed event upserts instead of duplicating. A conversation's events stay the audit trail; the metric tables are
    derived views that may be rebuilt from them.

### Appending an event and touching the conversation

`AppendChained` appends to `events` only. A store that also maintains `conversations.last_seq/last_event_at/phase`
does it in a second idempotent statement keyed on `seq` (`UPDATE conversations SET last_seq = $1, last_event_at = now()
WHERE request_id = $2 AND last_seq < $1`), so a crash between the two statements is repaired by the next append.

### Leases: lock name catalogue

| Old lock | Lease name | TTL / wait |
|---|---|---|
| `runs/<id>.lock` | `run:<id>` (or CAS on `runs.rev` for a short update) | 60 s, renewed; fail fast |
| `runs/<id>/lanes/<unit>.lock` | `lane:<id>:<unit>` | 120 s, renewed; fail fast |
| `runs/<id>/integration.lock` | `integration:<id>` | 120 s, renewed; fail fast |
| `requests/<req>/<kind>-<req>.lock` | `req:<kind>:<req>` | 60 s; `confirm` -> `context` -> `ask` order kept |
| `requests/<req>/events.lock` | none (atomic append) | - |
| `active.lock` shared | `activity:<owner>` per process; drain checks `LeasesWithPrefix("activity:")` | 30 s, renewed |
| `merge-queue.lock` | `home:merge-queue` | 300 s, renewed; wait |
| `queue.lock` | `queue:admission` | 30 s; try once |
| `runner.lock` | `runner:<id>` | 60 s, renewed; try once |
| `deps-cache-<key>.lock`, `ui-baseline-<hash>.lock` | `home:deps-cache-<key>`, `home:ui-baseline-<hash>` | 600 s, renewed; wait |
| `context/<id>/lock` | `context:<id>` | 60 s; try 2 s |
| `projects.lock`, `project-env.lock`, `access/lock`, `deslop-stats.lock`, notification locks | none: row operations / CAS | - |
| `migrate.lock` | none: schema migrations hold an advisory lock; the importer takes `db-import` | - |

A lease expires on its own if its holder dies, which replaces "stale lock file" handling. TTL must exceed the longest
gap between renewals; `WithLease` renews every TTL/3.

## Import: `t12 db import --home DIR`

`t12 db migrate` applies the schema, `t12 db status` prints the version, `t12 db import --home DIR [--dry-run] [--only a,b]`
loads an existing home. `schema.Open` does the migrate automatically for every other command.

The import runs registered **steps** in `Order`. The core steps live in `internal/db/importer`:

* `events` (order 10): every `requests/<req>/events.jsonl` and `runs/<name>.events.jsonl`. Each log is verified first
  (`db.VerifyChain`: seq, prev links, recomputed hashes, line members agree with the row); a log that fails is not
  imported and the step reports it, the others still import. A torn last line is dropped with a warning. Lines are copied
  byte-exact into `events.line`. Re-running imports only events the database does not have; a database that disagrees with
  the file, or is ahead of it, is refused.
* `files` (20): every regular file under `requests/<req>/` (except `events.jsonl` and `*.lock`) and `evidence/<name>/` into
  `blobs` + `files`, hashes unchanged, so every `Ref` still verifies. Symlinks are skipped with a warning.
* `runs` (30): `runs/<id>.json` -> `runs`, `runs/<id>/lanes/<unit>.json` -> `lanes`, `config.json` -> `documents`.

Re-running is idempotent: rows are upserted by natural key and a revision only grows when content changed. Only one real
import runs at a time (lease `db-import`). `--dry-run` reads and verifies everything and writes nothing. Stop the factory
before importing and do not re-import after cutover (it would overwrite newer rows with the old file's content).

### Hook API (what a domain slice adds)

```go
import "github.com/huyle-gradion/turbo-12f/internal/db/importer"

func init() { importer.Register("access", importer.OrderIdentity, importAccess) }

func importAccess(ctx context.Context, e *importer.Env) error {
    var st State
    found, err := e.ReadJSON("access/access.json", &st)      // refuses symlinks; found=false if the file is absent
    if err != nil || !found { return err }
    var stmts []db.Stmt
    for _, u := range st.Users {
        stmts = append(stmts, db.Idem(`INSERT INTO users (email, operator, ...) VALUES ($1, $2, ...)
                                       ON CONFLICT (email) DO UPDATE SET operator = EXCLUDED.operator, ...`, u.Email, u.Operator))
    }
    e.Count("users", len(st.Users))
    return e.Exec(ctx, stmts...)                              // one transaction; a no-op on --dry-run
}
```

`Env` offers: `Home`, `DB`, `DryRun`, `Path(rel...)`, `ProjectDir(slug)`, `ReadFile`, `ReadJSON`, `ReadDir`, `ReadLines`
(complete lines, torn tail dropped), `Exec` (the only way to write; honours `--dry-run`), `Count`, `Warnf`,
`PutDoc(kind, key, v)`, `ImportLog(stream, rel)` (JSON-lines -> `log_entries`, idempotent via a marker document),
`ImportEvents(stream, genesis, rel)`, `ImportTree(scope, dir, skip)`, `ImportFile(scope, path, data)`.
Rules: write only through `e.Exec`/the `Env` helpers; use `db.Idem`; convert old float timestamps with
`to_timestamp` or in Go; return an error only for things the operator must fix (a failed step does not stop the others,
and `Report.Failed` makes the command exit 1). Order bands are the `Order*` constants (`OrderIdentity` 100 ... `OrderBoard`
800); a step may assume lower bands have run.

### Two processes that cannot reach the database

Two consumers of persisted state run where Postgres is not reachable; each has a host-side broker and the database stays
the only store.

* **Sandboxed guard hooks (approvals, rows 23 and 35).** The hook that gates an agent's shell commands runs inside the
  harness's sandbox and talks to the host through a **spool directory** (`approvals.Dir(h)`, scratch): it writes
  `<hour>/<id>.json`, polls `<id>.decision.json` and reads the approval mode from `mode.json` there. `approvals.GuardFor`
  starts a bridge goroutine per session and `approvals.EndSession` stops it. The bridge inserts each ask of its session
  into `approvals`, writes decisions made in the table (UI, observer) into the spool exclusively (a decision the hook
  already wrote, its timeout, wins for the hook and is recorded in the table), mirrors the mode document into `mode.json`
  and removes its spool files at the end. The table is the record; a decision is written once (`UPDATE ... WHERE
  decided_at IS NULL`).
* **`t12-container` (`--network none`).** The host runs `db.Broker` on a unix socket and mounts its folder into the
  container (`T12_DB_BROKER`). `db.FromEnv` inside sends `POST /sql` there; the broker adds the connection string and
  forwards to Neon, so `DATABASE_URL` never enters the container. The broker does not parse SQL, so the container has
  the host's database access for the life of the run (see `docs/hosting.md`).

Slice S4 inventory rows: `context-state` (5), `approval-mode` and `approvals` (23, 35), `observer-setting`,
`observer-inflight` and log stream `observer` (32-34), `context-creator` plus streams `context:<id>:transcript|events`
and files scope `context:<id>` (37), `release-checks` and streams `release:<project>:signoffs|holds` (38), `artifact`
and stream `promotions:<project>` (39, `dist/` stays a host-local cache: `LoadArtifact` returns `Dir == ""` where it is
missing and promote refuses with `promote.no-build`), `sre-fingerprints` (40), `deslop-stats` and `proposal` (41),
`limits` (42). The leases `home:merge-queue`, `queue:admission`, `home:deps-cache-<key>`, `home:ui-baseline-<hash>` and
`context:<id>` replace row 43's and 37's lock files; `deslop-stats` has no lock (compare-and-swap through `UpdateDoc`).
The observer stages the evidence of the item it decides (events, reports, evidence, draft, release ledger) as files in a
scratch folder for its read-only session and removes it afterwards.

## Migration plan for the integrator

Each slice replaces one set of packages' file stores with `*db.Client`, registers its import step, deletes the file code,
and ships tests on `dbtest.New`. Order matters only where a slice depends on another's API:

| Slice | Packages | Replaces (inventory rows) | Import step (order) | Depends on |
|---|---|---|---|---|
| **S1 record core** | `internal/record` (Home gets a `*db.Client`; `Dir` becomes the scratch root), `internal/model`, `internal/evidence`, `internal/store` callers, `cli` lock helpers (`withHomeActivity`, `withRunActivity`, `withLaneActivity`), `internal/migrate` removal | 1-3, 6-16, 25, 36 | `projects` (110), `conversations` (200: one row per request, `last_seq` from the log; reports 6, decisions 7 from the imported files) | DBCore. **First**: every other slice reads through `record.Home` |
| **S2 access** | `internal/access` (State, notifications, profile, log) | 17-21 | `identity` (100) | S1 only for `record.Home` shape |
| **S3 UI state** | `internal/ui` (convmeta, inbox-sent, agent, staged commands, job logs, `homecache`), `cmd/t12-ui` | 4, 21, 22, 24, 46 | `ui` (300) | S1, S2 |
| **S4 roles and approvals** | `roles/context` (context state, mock comments), `contextcreator`, `roles/release`, `roles/devops`, `roles/sre`, `roles/deslop`, `roles/strategist`, `rollup`, `limits`, `approvals`, `observer`, `mergequeue`, `queue`, `drive` locks | 5, 23, 32-35, 37-43 | `observer` (400), `release` (600) | S1 |
| **S5 cloud** | `cloud/backend`, delete `cloud/ghstate`, `cmd/t12-cloud-worker`, `api/index.go`, `projectenv` (key from `T12_PROJECT_ENV_KEY`), `adapters/fbreport` (outbox) | 26-31, 45 | `cloud` (500), `projectenv` (120) | S1 |
| **S6 metrics** | recording hooks in `orchestrator`, `drive`, `runner`, `adapters/fbreport`; `rollup` queries; Gantt/overview endpoints | new tables | `metrics` (700, only if old reports carry cost/duration) | none after DBCore (tables are independent); wires into S1's event append |
| **S7 board** | `cloud/kanban`, GitHub issue sync, board API and UI | new tables | none | none after DBCore |

S6 and S7 can start immediately. S2, S4 and S5 can run in parallel once S1 fixes the `record.Home`/lease surface. S1's
change that every slice feels: **`Home` carries the client**, request/run locks become leases, and `Home.Dir` is only a
scratch root; keep method names so call sites change little.
