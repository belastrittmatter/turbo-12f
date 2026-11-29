# Contributing to turbo-12f

turbo-12f follows [12-Factor Agents](https://github.com/humanlayer/12-factor-agents)
strictly. Read [`llms.txt`](llms.txt) and the docs site (`docs-site/`) for how
the factory is built, and [`CONTEXT.md`](CONTEXT.md) for what the factory does
not claim before you change either.

By taking part you agree to the [code of conduct](CODE_OF_CONDUCT.md).
Report security problems privately, as [`SECURITY.md`](SECURITY.md)
describes.

## Rules for the code

- The code and the tests use only the Go standard library.
- Two kinds of command, two forms of name:
  - `t12 <verb>` (`t12 ask`, `t12 confirm`, `t12 run`, `t12 ui`, `t12 prepare`,
    `t12 act`, `t12 board`, `t12 retro`...) is the main CLI. It links no
    `net/http` package (direct or transitive). v1 state verbs perform
    deterministic local steps on the state home, while v2 commands invoke local
    model harnesses (`agy`, `omp`, `claude`), subprocess adapters (`gh` and
    `factorybench` via `internal/adapters/{ghcli,ghissue,ghrepo,fbreport}`), or
    `t12-ui`.
  - `t12-<name>` is a separate program, built from `cmd/t12-<name>`. A
    command is its own program when it links `net/http` directly (`t12-adapter`,
    `t12-ui`) or transitively via HTTP adapters and skills (`t12-cc`,
    `t12-runner`, `t12-queue`, `t12-job`), runs in or around the cage
    (`t12-cage`, `t12-container`), or acts as a standalone tool (`t12-wizard`,
    `t12-mutate`). Remote work reports back through `t12 deliver`.
  - `tests/e2e/system/naming_test.go` fails if `t12`, `t12-cage`, or
    `t12-container` ever links `net/http`.
- The module has no dependency (`go.mod` has no `require`, and there is no
  `go.sum` or `vendor/`), so the factory builds with no network and no
  module cache, as it must in its own cage.
- The model never decides the phase. Control flow lives in
  `internal/model`; a worker ends its step with a tool call that
  `internal/tools` validates.
- Prefer a check to more prompt text: a static check, a probe, a refusal in the
  core or a stricter field in `internal/tools`. A worker can ignore a
  prompt; it cannot ignore a check.
- Prompts in `prompts/` are owned and versioned. A prompt change is a
  reviewed change like any other.
- Replace an API cleanly: migrate every caller and delete the old one.
  Do not leave aliases, shims or re-exports behind.
- A change to the state shape bumps `Version` in `internal/model`. Older
  runs are then refused and must be superseded.
- `gofmt -l .` prints nothing and `go vet ./...` passes.

## Tests

Run these from the repository root:

```sh
go -C factory vet ./...
go -C factory test ./tests/unit/... ./internal/...   # about 100 ms a test, under 10 s: every red, green, refactor and final
go -C factory test -p 2 ./tests/e2e/...              # slow tests: once before the change request
bun test factory/adapters
```

Tests run against synthetic git repos, fake HTTP servers, a fake `docker`
and a fake omp, never the network or a model. Write tests for behaviour a
user of the factory could see, keep them deterministic, and use exported
behaviour only.

### Database tests

Tests that need Postgres (`dbtest.New(t)`, `recordtest`) read `T12_TEST_DATABASE_URL` and **skip** when it is unset. They
never read `DATABASE_URL`: that is the production Neon database, `dbtest` refuses a test URL equal to it, and tests
that start `t12` as a child process hand it the test URL as its `DATABASE_URL`. Keep `DATABASE_URL` out of the
environment you test in (`unset DATABASE_URL`), and never put `T12_TEST_DATABASE_URL` or `T12_DB_ENDPOINT` in
`.env.vercel`, `.env.staging`, `compose.env` or `~/.config/t12/env`: they belong to a developer shell only.

Run them on your own machine, with no Neon account: `scripts/test-db.sh` keeps a throwaway PostgreSQL in
`${XDG_DATA_HOME:-~/.local/share}/t12/pg` (needs the `postgresql` package: `initdb`, `pg_ctl`, `psql`) and a small
shim, `cmd/t12-neon-local`, that answers Neon's SQL-over-HTTP protocol (`POST /sql`) from it. `internal/db` itself
is unchanged; only its endpoint is redirected.

```sh
scripts/test-db.sh start                  # first run: initdb, create database t12_test, build and start the shim
eval "$(scripts/test-db.sh env)"          # exports T12_TEST_DATABASE_URL and T12_DB_ENDPOINT
go test ./internal/db/... ./internal/ui/... ./tests/unit/record/...
scripts/test-db.sh status                 # what runs where
scripts/test-db.sh stop                   # stop the shim and Postgres; `destroy` also deletes the data
```

`T12_DB_ENDPOINT` (for example `http://127.0.0.1:54329/sql`) points `internal/db` at the shim instead of
`https://<host>/sql`. It is honoured only when set, and only for `https://`, `unix://` or `http://` to a loopback
host, so a password is never sent in the clear to another machine; production never sets it. Ports are
`T12_TEST_PG_PORT` (54328) and `T12_TEST_SHIM_PORT` (54329). The cluster runs with `fsync` off: it is disposable.

The shim is a test double, not Neon. The packages it adds (`internal/db/pgwire`, `internal/db/neonlocal`) are
standard library only, are linked by no production binary, and have their own unit tests that need no Postgres
(`go test ./internal/db/pgwire ./internal/db/neonlocal`). What it cannot reproduce: Neon's compute autosuspend and
cold starts, the pooler (PgBouncer) restrictions on session features, `neon:retryable` and 5xx behaviour under real
load, per-request limits other than the 64 MB body (and Neon's own error texts), and Neon's Postgres build and
version. A change to `internal/db` still needs one run against a real Neon test branch before release.

### Where a test goes

- **unit** (`tests/unit/`): every test takes about 100 ms or less on your
  machine and calls `t.Parallel()`; the whole tier stays under 10 s. Most
  put git, the test runner, omp and Docker behind Go interfaces with
  in-memory fakes. A test may cross one real boundary (git, the sandbox,
  an HTTP fake, a file lock) when it still fits the budget; those live in
  their own packages (`tests/unit/system` and the package of their
  subject) so they run beside the rest.
- **e2e** (`tests/e2e/`): everything slower: full command-line runs of
  the built binaries with the fake omp, Docker and model, flows that drive
  several `t12` commands on one run, the slow sandbox and git checks
  (`tests/e2e/system`), and the checks against the installed omp
  (`tests/e2e/omprpc`). Run it on a quiet machine: each run measures its
  toy repo's own unit tier at `prepare`, and a loaded machine makes
  `prepare` refuse that profile. Use `-p 2`: with one package per core the
  tests load the machine themselves, and on 12 cores four packages were
  refused that way. Aim for 60 s or less per package.

There is no integration tier (ADR 0002). The budgets are Seemann's: they
are about the machine you run the tests on, so they are a report on that
machine, not a CI gate (ADR 0004). To see where the time goes, run both
tiers and keep the package lines; `go test` prints each package's time:

```sh
go -C factory test -count=1 -p 2 ./tests/unit/... ./internal/... ./tests/e2e/... 2>&1 | grep -E '^(ok|FAIL|---)'
```

### Rules for every new test

- See it fail first. A test that never failed is not merged: break the
  code it guards and check that the test fails, then put the code back.
- When a higher tier finds a bug that no lower tier caught, write the
  lower-tier test first.
- A test that breaks its tier's per-test budget is rewritten or moved
  down a tier, never left where it is.
- The factory runs this repo's unit tier in its own
  Landlock cage: no network (loopback included), no module cache, an
  empty `HOME`, and a checkout whose `.git` lies outside it. A test that
  connects to a loopback listener, or needs a control run outside any
  cage, calls `cagehost.SkipInside`. A test that builds a binary or runs
  `go list` on a main package passes `-buildvcs=false`. A test that makes
  commits sets the repo's own `user.name` and `user.email`.
- The cage's `TMPDIR` is a per-task directory under the host's temp dir,
  not under the state home. A test package that prepares or steps a run
  in a temporary state home ends its `TestMain` with
  `os.Exit(privatetmp.Run(m))` (`tests/support/privatetmp`), so those
  directories do not pile up in `/tmp`. When the host's temp dir is a
  disk and `XDG_RUNTIME_DIR` is tmpfs with 2 GiB free, `privatetmp.Run` puts that folder
  there, in memory: the factory fsyncs every record it writes, and a unit
  package took 5 to 9 s on a btrfs `/tmp` and 1.1 to 1.7 s in memory. It is
  not `/dev/shm`: the cage lets a command read `/dev`, so a state home
  there is not hidden from it. A `TestMain` that builds files before the
  tests and hard links them into the tests' folders calls
  `privatetmp.Setup` first, because a hard link does not cross file
  systems.
- A fixture that is a Go module (`toyrepo.New`, `runnerfix.New`) starts
  its task from a build cache that already holds the standard library
  (`tests/support/gocacheseed`: one cache per user and Go version, its
  object files hard linked into the task's cache). Without it each
  fixture compiled the standard library again, about 38 CPU seconds. A new
  fixture that builds Go code in a task's verify-home calls
  `gocacheseed.Seed` after `t12 init`.
- An e2e test calls `t.Parallel()` unless it measures time or must not
  share the machine with another test.
- A test writes an executable it will run (a fake `docker`, a copied
  binary, a hook) with `exefile.Write`, not `os.WriteFile`. A parallel
  test that forks while the file is open for writing leaves its child
  holding it, and the exec of the file fails with `ETXTBSY` (text file
  busy). `exefile.Write` holds `syscall.ForkLock` for the write, so no
  fork overlaps it.

A change to how workers behave also needs a live run on a project repo.
See [`docs/hosting.md`](docs/hosting.md) and [`llms.txt`](llms.txt) for setup.

### Mutation testing and pruning (local, on demand)

`t12-mutate` changes the code one small step at a time (flipped `==`/`!=`,
`<`/`<=`, `&&`/`||`, a negated `if`, `return err` turned into `return nil`,
a deleted call, a constant 0/1 swap) in a private copy of the module and
runs the unit tier against each change (`-tests` adds later tiers). A change
no test notices is a *survivor*: a gap in the tests. It is the same idea as
the mutation check inside `final` (which runs on the lines a run changed, as
part of a run), but on demand and over whole packages.

```sh
go -C factory run ./cmd/t12-mutate -pkg ./internal/store -report mutation-report.json
go -C factory run ./cmd/t12-mutate prune -report mutation-report.json   # candidate list only
```

- The report is local (`mutation-report.json`, not committed). Entries are
  keyed by a fingerprint of file, function, kind and the hash of the original
  line, so a rerun updates them; an entry killed on a rerun gets `killed_at`.
  No issues are opened.
- `-retest` runs only the mutants the report does not show as killed: use it
  after adding a test, to see the survivor turn into a kill.
- The unmutated tests must pass first. A kill counts only when the failing
  package fails again on a second run (a slow machine breaks timing tests).
- `prune` lists tests whose coverage and kills are all provided by other
  tests. It never lists a test whose name or failure message mentions
  refuse/reject/deny, one that uses `internal/sandbox`, `cage`, `evidence`,
  `store`, `model` or `profile`, or one outside the first tier. It deletes
  nothing: a person decides.
- Work from a quiet tree: a mutation run copies the module as it is.
- `t12-mutate new-tests -base REF` is the CI check on pull requests (job
  `new-tests-kill`): every Test function the change adds under
  `tests/unit` must be named by at least one killed mutant, or the check
  fails and lists the tests that kill nothing. It mutates the production
  packages the change touched and the packages the new tests refer to
  (through an import of the module), against the unit tier with
  `-jobs` mutants at once. It counts kills and times nothing, so a slow
  runner cannot fail it. A test that kills nothing either asserts too
  little or tests code with no mutable operator; fix the assertion, or
  say in the pull request why the test stays. A test that reaches
  production code only through a helper in another package needs that
  package named by the test (`-base` compares the working tree with the
  merge base of REF and HEAD; e2e tests are not measured).

## Commits and pull requests

Commits use [Conventional Commits](https://www.conventionalcommits.org/):
`feat(runner): ...`, `fix: ...`, `docs: ...`, with `!` and a
`BREAKING CHANGE:` footer for a change that refuses older runs or
removes a command.

`main` is protected: every change lands through a pull request with
one approving review, stale approvals are dismissed by a new push,
review threads must be resolved, and force pushes and deletion are
refused. Merge with a merge commit. `t12-queue` counts a run as
merged only when its candidate commit is in the base branch's history,
and a squash or rebase merge creates new commits.

The pull request template asks what changed, why, and how you verified
it. Update `README.md`, `docs-site/`, and `llms.txt` (`bun run sync:llms` in
`docs-site/`) in the same pull request when behaviour changes. A human merges;
the factory stops at `local-verified`, including when it works on itself.

## Issues and discussions

Open a bug with the bug report form. A change the factory should
build uses the "Factory task" template and must follow
[`docs/spec-standard.md`](docs/spec-standard.md): a "given X, when Y,
then Z" criterion per behaviour, a `Touches:` line, decisions instead
of open questions, and no HTML comments. Write it with the
`factory-spec` skill and run `t12-adapter spec-check` before filing. On GitHub,
order between issues lives in native sub-issues and "blocked by" links,
never in a `Depends on:` line. A maintainer adds the `factory` label
when the text is approved. Questions go to the Q&A discussions and
design proposals to Ideas.

## Releases

A release is a git tag. It follows [Semantic Versioning](https://semver.org/);
before 1.0, a breaking change bumps the minor number. The `t12` binary
carries no version string: the run record's `Version` in `internal/model`
is the state shape. Record each release in [`CHANGELOG.md`](CHANGELOG.md).
