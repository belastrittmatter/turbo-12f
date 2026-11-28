# Truth boundaries

Terms are defined in [`GLOSSARY.md`](GLOSSARY.md). The CLI is the
authority on what it enforces; this file states how far each term's
guarantee reaches and what the factory does *not* claim.
See [`llms.txt`](llms.txt) and `docs-site/` for the current architecture and CLI reference.

## What each term guarantees

- **Run**: one task, one run record (`runs/<id>.json`), one worktree,
  one append-only event log (`runs/<id>.events.jsonl`). A command that
  changes a run holds `runs/<id>.lock` for its duration; a concurrent
  command on the same run is refused as busy. A lane command
  (`--unit`) holds its lane's lock instead, and the integration green
  the integration lock; both take the run lock only around each event
  append. `status`, `context` and `tool-schema` take no lock. Different
  runs share nothing but the product repo's `.git` and, for a Go
  product, that product's build cache (see **Build cache**); they run
  in parallel.
- **Lane**: one unit of a run split by the analyzer, with its own
  record (`runs/<id>/lanes/<unit>.json`), lock, branch and worktree.
  Only `t12 tdd-step --unit` merges a lane into the run's branch.
- **Evidence**: a stored artifact with path, SHA-256, revision,
  provenance. All evidence lives under the state home, never inside
  the product repo.
- **Candidate**: the commit `t12 tdd-step` pinned at the end of the tdd
  phase. A new commit is a new candidate; verification bound to the
  old one does not carry over.
- **Pipeline** and **Engineer**: `prepare -> tdd [analyzer -> (red
  -> green -> refactor)* -> final] -> qc [static -> verification ->
  review] -> check -> local-verified`. Final runs the unit tier, lint
  and a mutation check; a surviving mutant goes back to red for one
  more test. In QC, `t12 qc` runs the profile's static checks and then
  the e2e tier on the candidate; a failure of either goes back to tdd
  (green, or the analyzer when a static failure names a test file) and
  counts as a repair; two reviewers (`reviewer-bugs`,
  `reviewer-quality`) then both must approve, and a review that
  requests changes goes to the analyzer; a spent repair cap pauses the
  run for a human. The older test-writer / builder lanes and the `red`,
  `stage`, `replay` and `green` commands were replaced by it (history).
- **Red test**: a test file created in this run, matching the
  `globs` of a profile tier, that the core saw fail for the stated
  reason and then locked by blob hash. Only red writes tests.
- **Blind worktree**: the scratch copy of the run worktree green and
  refactor work in, with every file matching a tier's `globs` removed.
  The runner builds it; the core applies the patch the worker
  exports.
- **Static check**: one ordered check from the task file or profile (a
  command, no tests). A later static check cannot run until the prior
  one passed on the same candidate. Static checks, the e2e tier and the
  final test run refuse a dirty worktree or a moved HEAD, then run in a
  fresh checkout of the candidate commit (`verify/<id>`, removed
  after), so ignored or untracked files in the worker's worktree
  cannot affect them. Red does the same on the commit that adds the
  test. Each static check records the commit it ran on. Declared
  `verify_deps` are the one exception: linked in read-only, and named
  in every observation.
- **Build cache**: a Go product's one shared build cache
  (`<state home>/go-cache/<product>`, 0700, a symlink or another
  user's directory refused), so the second task of a product does not
  compile the standard library again. Concurrent runs of one product
  share it (Go's cache is safe for concurrent writers); two products
  never do. Poisoning it needs write access, and only the core's
  untimed build step has that: `go list`, `go tool -n test2json` and
  `go test -c`, which compile and run none of the product's code, and
  the profile's `test_build_command` when it only compiles (`go
  build`, `go install`, `go vet`, `go list`, `go test -c`). No worker
  is given it (an uncaged worker has the operator's file rights
  anyway, as below). The timed test run, the static checks, the lint
  commands, the probes and a `test_build_command` that runs tests
  (`go test -run '^$'` runs `TestMain` and every `init`) can neither
  read nor write it and keep the per-task cache in the verify home,
  because Go cannot use a cache it cannot write (it refreshes the
  modification time of an entry older than an hour). Go does not check a
  cache entry's content, only its size, so a host that lets another
  process of the same user write the state home, or a compromised
  compiler or cgo toolchain, is outside the claim.
- **local-verified**: the configured evidence chain was observed and
  remains internally consistent (the static checks, the e2e tier when
  the profile has one, and both reviews included). It is not product
  acceptance, or permission to merge.
- **Worker**: an LLM invocation for one role on one task: one omp RPC
  session when `t12-runner` drives it. The worker
  is replaceable; the policy/evidence engine is the durable part.
- **Host adapter**: code that calls an external tracker, forge, or HTTP API.
  HTTP adapters live under `internal/adapters` and run in `t12-adapter NAME`
  (reporting back through `t12 deliver`). `cmd/t12`, `cmd/t12-cage`, and
  `cmd/t12-container` link no `net/http`. v2 `t12` commands (`ask`, `confirm`,
  `run`) invoke local model harnesses (`agy`, `omp`, `claude`) and subprocess
  adapters (`ghcli`, `ghissue`, `ghrepo`, `fbreport`).

## What this does not claim

- It is not a coding agent and not a sandbox. A worktree isolates
  files, not process privileges.
- Host declarations (model, sandbox, cost) are not verified facts.
  Spend is reported, estimated, or unknown.
- A same-user process can forge local files. This is an honesty and
  reproducibility layer, and offers no security boundary against a
  malicious local actor.
- Candidate binding holds against accidents (uncommitted, ignored,
  or later-written files in a worker's worktree). The core, not the
  worker, commits red's tests and the patches of green and refactor,
  and refuses a patch that touches a test or protected path. Against
  a worker that tampers on purpose it holds only as far as the guard
  and the blind worktree reach.
- Green's and refactor's blindness is a policy, and nothing proves it.
  It rests on their worktree having no test file. The guard extension
  (`adapters/omp/guard.ts`) keeps protected paths read-only, denies the
  shell and confines writes to the copy, all before a tool call runs; it
  does not hide test paths, and grep, find and glob stay allowed. The
  copy shares the run worktree's git object store, so the tests still
  exist there; they are reachable only through git commands, which those
  two roles cannot run. If the guard has a gap, or omp adds a tool the
  guard does not know, that claim fails.
  What green sees of a failure is the assertion lines
  with test paths and names removed; a message that spells out an
  expected value passes through.
- omp still adds its own footer to every session, even under
  `--system-prompt` and a fresh `--profile`: a `<project-context>`
  workstation block and a `<critical>` line telling the agent to
  verify by running tests. The role prompts override that line in
  words; for green and refactor the guard's shell block is what
  holds. The runner records the session's system prompt and tool list
  in the transcript so a reader can see what the worker was given.
- The core proves that a red test failed at the stated line for the
  stated reason and that the red tests and lint pass on the candidate.
  The mutation check in final adds that the tests notice changes to the
  Go lines the run wrote, but only for a `go test` unit tier, only up to
  30 mutants or 60 s of CPU, and it records a skip otherwise. It does
  not prove the tests are the right ones, and lint is only as strong as
  `lint_command` (`null` means none ran). The reviewers, models, judge
  the rest. The verifier drives only the features the diff touches plus
  a smoke feature, by the product's own verify skill: a pass says those
  worked once, not that the product works. A formal model covers what
  its coverage record names, within its bounds, when the product has one
  (`formal: none` in the run when it has not).
- Red and the reviewers have a shell. A shell is a process with the
  operator's file privileges, and the guard sees tool calls, not what
  a process does once started. `bin/t12-cage` is optional hardening
  for such a worker; the default flow does not use it and the run
  record does not say whether it was used. If you cage a worker, the
  cage denies every write to the shared `.git` and the state home, so
  it cannot plant a hook, a `git replace` ref, a smudge filter, an
  `info/attributes` line, or a `.pth` file in the verify home. The
  caveats below stay open.
  - Nothing forces the cage. `t12` cannot tell a caged worker from
    an uncaged one. Deferred to
    [#17](https://github.com/huyle-gradion/turbo-12f/issues/17).
  - The worktree's `.git` pointer file is writable inside the cage.
    Only `t12-cage commit` checks it. `t12 act`, `t12 tdd-step` and
    the static checks run git in the worktree without that check. Run
    `t12-cage commit` after `t12-cage` ends and before any `t12`
    command, and stop the run when it refuses. Deferred to
    [#17](https://github.com/huyle-gradion/turbo-12f/issues/17).
  - No caged process outlives `t12-cage`, so nothing caged is left
    to rewrite the pointer after the check. `t12-cage` runs the
    command in a new PID namespace, and the kernel kills every
    process in that namespace when `t12-cage` ends: when it returns,
    when a signal stops it, and when it is killed with `SIGKILL`.
    This does not depend on `t12-cage` running any cleanup. Inside
    the namespace no pid names a process outside it, so the worker
    cannot signal `t12-cage` or the operator's other processes or
    set a resource limit on them. It can kill the namespace's first
    process, which ends its own run. The namespace leaves three gaps:
    - After a `SIGKILL` the kernel kills the caged processes a
      moment after `t12-cage` is gone, not before. Wait for the
      worktree to go quiet before `t12-cage commit`. The private temp
      dir is left behind.
    - An unprivileged process gets a PID namespace only with a user
      namespace, so `t12-cage` refuses to start on a host that forbids
      unprivileged user namespaces. The user namespace maps only the
      operator's uid and gid, to themselves. The command holds no
      capability in it, and Landlock still denies every mount.
    - `/proc` is still the host's. The worker can list the
      operator's processes and read their command lines.
  - On a kernel older than Landlock ABI 9 the worker can connect to
    a unix socket outside the cage (the session bus, a container
    daemon) and ask its owner to write for it.
  - A path the operator adds with `--write` is outside the claim. A
    writable agent config directory lets the worker leave
    instructions for the next uncaged agent.
  - The cage limits writes to file contents and directory entries.
    It does not cover metadata: the worker can `chmod`, `utime`, or
    set an xattr on any file the operator owns, the shared `.git`
    included. That changes no content git reads, but it can make a
    file unreadable to the operator.
  - The cage does not stop data from leaving. It limits writes but
    not reads of what it is given, and Landlock restricts TCP only.
    UDP is open with or without `--network`, so the worker can send
    anything it can read to any host, for example in DNS queries.
- The redesigned roles' agent commands (Engineer, Code review; `t12 run`) run in the **lane cage**: one
  container per lane worktree with no network, every capability dropped, the worktree writable and the
  git common dir read-only. The agy guard hook and the omp guard rewrite every shell command into it
  (`docker exec`), and agy's settings allow nothing else to run, so a command the hook did not rewrite is
  refused. What it does not claim:
  - The harness itself (agy or omp) runs on the host with the operator's model credentials. Its
    in-process file tools are confined by the guard, after resolving symlinks, to the worktree; a
    caged command can still swap a symlink between the guard's check and the tool's open.
  - Linux has no `t12-cage` lane backend yet (network namespace, H1): the lane cage needs Docker there
    too, and `t12 run` refuses to start an agent session without it.
  - A run that is killed (not ended) leaves its `t12-lane-*` containers running until the next `t12 run`
    of that request removes them (they carry the label `t12.lane=<request>`).
- `cmd/t12`, `cmd/t12-cage`, and `cmd/t12-container` link no `net/http` (checked by
  `TestTheCoreAndTheCageProgramsLinkNoNetworkCode`). v1 core state commands (`prepare`,
  `act`, `tdd-step`, `qc`, `check`, `verify`) make no network or model calls; v2 `t12`
  commands (`ask`, `confirm`, `run`) invoke local model harnesses and local subprocess
  adapters (`ghcli`, `ghissue`, `ghrepo`, `fbreport`). Unit tests run offline against
  synthetic repos and fakes.
