# turbo-12f

A local software factory that turns a task into a reviewed, test-driven candidate commit and keeps the evidence for every step. What each term does *not* guarantee is in [`CONTEXT.md`](CONTEXT.md).

## Pipeline

**Planner**:
The people and agents who turn a client spec into approved tasks before a run exists. Not part of the pipeline.
_Avoid_: analyzer (which plans tests inside a run)

**Task**:
A piece of requested work with acceptance criteria, admitted from a task file or a tracker issue.
_Avoid_: ticket, job

**Project**:
The thing the factory builds and keeps: one repo with its committed config (`.t12/config.json`) and its state under the state home (`projects.json`, `projects/<name>/`, requests, runs). A person describes a project in a Request; every run and conversation belongs to one.
_Avoid_: product

**Profile**:
`.t12/project.json` in the project's repo: the rules every task of the project shares (static checks, tiers and their globs, budgets, intake, skills, delivery). A task may tighten it, never loosen it. It is not the Project config, which describes the project itself.
_Avoid_: policy (the old name, `.t12/policy.json`), project file, config

**Run**:
One pass of the pipeline over one task, with its own record and event log.
_Avoid_: session, job

**Pipeline**:
The whole path of a run, from admission to local-verified.
_Avoid_: TDD lane, flow

**Phase**:
Where a run stands in the pipeline.

**Engineer**:
The stage of the pipeline that produces the candidate, in one of two modes set by the key `engineer`. In `tdd` mode (the default) it runs from the analyzer's test list, through every cycle, to final. In `deep` mode one worker session, the engineer role, writes the code and its tests in the run's worktree and runs the tests itself; final follows its `engineer_done`. Everything after the Engineer is the same in both modes.
_Avoid_: TDD phase, TDD lane, TDD loop

**Test list**:
The analyzer's ordered list of behaviours to test; each entry is an **item**.

**Cycle**:
One red, green and refactor pass over one item.
_Avoid_: TDD loop, iteration

**Final**:
The step that closes Engineer: the whole unit tier and the mutation check on the tip, then the candidate is pinned.

**Candidate**:
The commit pinned at final. Verification belongs to one candidate; a new commit is a new candidate.

**Tier**:
A named group of tests with its own time limit: unit or e2e.
_Avoid_: integration tier (dropped)

**Build cache**:
The one cache of compiled Go packages that every run of a Go project shares, so a task does not compile the standard library again.

**Mutation check**:
The part of final that changes the candidate's new lines on purpose and expects a test to fail for each change.
_Avoid_: mutation gate, devil's advocate

**QC**:
The quality-control stage of a candidate after final, ordered from cheapest to most costly trust: static, then verification, then review.
_Avoid_: QC phase (QC is a stage of three steps), gates, e2e gate

**Static**:
The first QC step: the project's build and static analysis on the candidate, without running tests.
_Avoid_: build gate, lint, vet (as step names)

**Verification**:
The second QC step: proof that the candidate behaves as intended, by running it: first the e2e tier, then the verifier, which drives the features the diff touches (plus a smoke feature) through the project's verify skill and checks the project's formal skill when the diff touches code it covers.
_Avoid_: e2e (as the step name), QA

**Verifier**:
The worker of the verification step that follows the e2e tier. It runs in a scratch worktree of the candidate with every file visible and ends with `verification_done`: `pass` moves QC to review, `fail` is a repair for green, `blocked` pauses the run. Its fixes to the skill folders are kept as an evidence patch, never committed into the candidate.
_Avoid_: tester, QA agent

**Verify skill**:
The skill `.claude/skills/verify/` that a project commits (under its root) and `prepare` requires. It tells the verifier how to launch, drive and observe the project, with one feature file per feature. A formal verification skill is optional: a sibling skill that holds a `model/` folder, recorded in the run as `formal` (`none` without one).

**Review**:
The last QC step: two independent reviewers' verdicts on a verified candidate, one for bugs and security (`reviewer-bugs`) and one for code quality (`reviewer-quality`). Both must approve; either may request changes.

**Lesson**:
A review finding that recurs across runs and is turned into a static check or a design fix, so no later review has to find it again.
_Avoid_: rule, guideline (a lesson ends as code, not prose)

**Check**:
The final audit that the run's recorded evidence is complete and unaltered for the candidate; it runs no tests.
_Avoid_: certify, verify (as a step name)

**Repair**:
A return to the Engineer stage (green, red or the analyzer) after a QC step fails or a mutant survives, counted against a cap.

**Escalation**:
A pause in which a run waits for a human to answer a question.
_Avoid_: block, hold

**local-verified**:
The last phase: the evidence chain was observed and is internally consistent. It is not acceptance and not permission to merge.
_Avoid_: done, accepted, approved

## Roles

**Worker**:
One model session doing one role on one run. Replaceable; the factory is the durable part.
_Avoid_: agent

**Role**:
The job a worker does: analyzer, red, green, refactor (tdd mode), engineer (deep mode), verifier, reviewer-bugs or reviewer-quality.

**Red test**:
A test created in this run that the factory saw fail for the stated reason before any implementation existed.

**Devil pass**:
Red's last search for a wrong implementation that the current tests would still accept.

**Blind worktree**:
The copy of the code, with every test removed, that green and refactor work in.

**Reviewer**:
One of the two review roles: `reviewer-bugs` judges a candidate's bugs and security, `reviewer-quality` its code quality, test value and scope.
_Avoid_: review (as a role name), security reviewer

**Flow**:
The steps every part of a conversation runs, chosen once per conversation from the project's `flow` preference: `classic` (a separate session for each check) or `team`. Recorded as a `flow-chosen` event, so a later preference change never moves a running conversation.
_Avoid_: pipeline (the older tdd/deep path of a run), lane plan

**Team**:
The `team` flow, named like a small development team. The Product Owner (the Context creator) talks with the person; the Tech Lead splits the work into parts, files a GitHub issue for each and plans each part; the Developer builds it; QA runs the tests, takes the screens and reviews it in one step; DevOps runs the merge policy, the merge and the deploy dry run. A QA finding goes straight back to the Developer.
_Avoid_: squad, crew

## Context

**Context creator**:
The part of the factory that talks with a person, in turns of one omp session each, and turns what they want into a change folder the rest of the factory can build without asking anyone. It is the only role that talks to people and the only way a request starts delivery, and only the person who opened the conversation confirms. It is a conversation agent (the moves capture, mirror, ask and confirm, one answer a turn through `contact_person`), a spec writer and the builders, run by code that owns the state; the program is `t12-cc`.
_Avoid_: planner (which turns a client spec into tasks before a run), intake (which takes issues from a tracker), chatbot

**Change folder**:
What the Context creator hands over for one request: `proposal.md`, a spec delta per capability, `map.md`, `decisions.md` and, on a first run, `project.md`. The spec writer builds it after the person accepts a confirm (the factory writes `map.md` from the map); it must pass four gates, and gates 1 to 3 run on the spec writer's folder. After `confirm` it lives at `<root>/changes/<id>/` on the branch `changes/<id>`, and after `archive` at `<root>/changes/archive/<date>-<id>/`.
_Avoid_: spec, brief, ticket

**Spec writer**:
The separate omp session that writes the change folder after an accepted confirm (or on the last turn), from the map, the gaps and the whole conversation as evidence. It has one host tool, `change`, and repairs a folder that gates 1 to 3 refuse in the same session; the conversation agent no longer writes the folder.
_Avoid_: author, conversation agent (which talks with the person)

**Map**:
The conversation's project map in `state.json`: bullets in the sections Actors, Journeys, Data, Rules, Screens, Failures and Limits, each tagged `said`, `accepted`, `assumed` or `open`. A `said` bullet keeps the person's own quote and the turn it was said in, and the factory refuses it when the quote is not in the brief, the attachments or the replies. The conversation agent changes it with `map_delta`.
_Avoid_: plan, notes

**Gap**:
One thing the conversation has not settled, with a tier (`must-settle`, `default-offered`, `never-raise`) and a status (`open`, `settled`). A `default-offered` gap carries the default used when the person skips it; a settled one carries how it was settled. An open `must-settle` gap blocks the `confirm` move. Not a builder gap, which is a requirement the builders disagreed on in gate 4.
_Avoid_: question, todo

**Retry token**:
One of the `--retry-tokens` (default 3) a conversation may spend. A hand-over that gates 1 to 3 refuse after the repairs, and a gate 4 send-back, each cost one; a rate limit costs none. When the last is spent the factory files a problem and pauses the conversation.
_Avoid_: attempt, retry budget (as a name for one token)

**Problem**:
What the Context creator could not solve alone, written for the person in plain language. It is filed when the last retry token is spent (`paused_for: problem`) and told in front of the first message of the next run.
_Avoid_: error (which is a failed check or refused call in `errors`)

**Channel**:
Where a person's words come from: `terminal`, `github` (comments on an issue) or `bench`. A **contact** is what the Context creator says on any channel: a message, the answer it recommends and up to five options; the terminal numbers them, GitHub and the benchmark list them.
_Avoid_: transport, medium

**Step**:
`Engine.Step(ctx, id, Event)`: the one entry point that applies an event (`start`, `person_reply` with a channel and author, or `resume`) to a conversation and runs a turn, the spec writer or gate 4 until the conversation waits, is ready or is paused. The CLI, the GitHub poll and the benchmark adapter all use it.
_Avoid_: turn (which is one conversation agent session and its answer)

**Living spec**:
`<root>/specs/<capability>/spec.md`: one capability as built, a list of requirements with WHEN/THEN scenarios. It changes only when an archived change folds into it, so work that was never merged cannot become context.
_Avoid_: spec (alone), docs

**Project frame**:
`<root>/specs/project.md`: the goal, users, platforms, integrations, data and privacy rules, acceptance and hard limits of a project, written on its first run. A conversation with no frame is a first run.

**Builders**:
The sessions of gate 4: each sees only the change folder and the living specs and writes the scenarios it would test; a comparison session marks each requirement agree or disagree. A disagreement is a builder gap the Context creator takes back to the person, and costs a retry token.
_Avoid_: engineers, test writers (as a role name)

## Evidence

**Evidence**:
A stored artifact with its hash, revision and provenance.
_Avoid_: log, proof

**Event log**:
The append-only, hash-chained record of everything that happened to a run.

**Host adapter**:
Code that reaches a model, a tracker or a forge on the factory's behalf.

## Measurement

**Attempt**:
One runner invocation on one issue-sourced run, as reported to FactoryBench.
_Avoid_: run (when talking about benchmark data)

**Baseline factory**:
One deep model session per task with the whole pstack loaded, followed by the same checks and reviewers; every factory feature must beat it to stay.

## Frozen

**Lane**:
One part of a split test list run beside the others. Frozen: not developed further and switched off in comparisons.
_Avoid_: unit (for the running part), TDD lane

## Redesign (agreed 2026-11-21, not built)

Terms settled for the redesigned factory. Where a name below is also defined above, the definition here replaces it once the redesign is built; until then the entry above describes the code.

**Strategist**:
The role that decides which lanes a request needs and, whenever a later role finds a problem, which roles handle it next.
_Avoid_: planner, router

**Routing rule**:
One row of the Strategist's table that sends a finding of a given kind, from a given role, on a given task type, to a route; a base rule ships with the factory, a project rule was approved for one project, and the most specific matching rule wins.
_Avoid_: policy, merge policy (which decides waits before `staging`), route (what a rule chooses)

**Rule proposal**:
A draft routing rule the factory raises from its own evidence, either because the Strategist agent made the same choice twice or because an existing rule keeps scoring badly; it changes nothing until an Operator approves it.
_Avoid_: rule change (the approved commit), suggestion

**Request**:
Everything one person confirmed in one Context creator conversation: one SRS with its change folder and one retry-token budget.
_Avoid_: ticket, job, order

**Finding**:
A typed problem a role reports about a candidate, a running build or a deploy: kind, severity (`blocking`, `should-fix`, `note`), evidence and the reporting role. A blocking finding without evidence a script can confirm counts as should-fix.
_Avoid_: issue, bug report (what a person brings to the Context creator), error

**Replay recipe**:
The recorded requests and expected evidence string a blocking Red team finding must carry, which a script replays against a fresh copy of the app to confirm the exploit before the finding may block.
_Avoid_: repro (the Analyzer's failing-on-base bug test), proof of concept, exploit

**Slop rule**:
One versioned Deslop check for a known AI-code failure pattern, run on changed lines only, that either fixes the code without changing behaviour or raises a finding; it starts advisory and becomes blocking only after its hits prove mostly right.
_Avoid_: lint rule (any linter's), rule pack (Code review's), routing rule

**Fix attempt**:
One unit of a lane's own budget, spent when a mechanical QC or CI failure goes straight back to the same Engineer session; it never involves the Strategist or a retry token.
_Avoid_: retry token (the request's budget), repair

**Lane**:
The route of roles that carries one task or one blocking finding from the Analyzer to the merge into `staging`; lanes run in parallel unless one depends on another.
_Avoid_: pipeline (the whole path), split unit (the frozen part of a split test list)

**Task type**:
The one kind every task carries, from a closed list: `feature`, `change`, `bug`, `security`, `devops` (set by the Context creator), `incident` and `chore` (created by the factory).
_Avoid_: label, category

**Analyzer**:
The role that collects evidence about a problem and works out in detail how it should be handled.
_Avoid_: test planner (the TDD role that writes the test list)

**Orchestrator**:
The deterministic core that runs lanes, assigns work items to roles and enforces verification gates; it never calls a model.
_Avoid_: Strategist (which decides; the Orchestrator executes)

**QC**:
The checks that run the project: static (build, vet, unit, mutation and integration tests), E2E, and UI check.
_Avoid_: review (a separate role)

**Code review**:
The role that comments line by line on a candidate, deterministic rule packs first, then a model pass.
_Avoid_: reviewer-bugs, reviewer-quality (the two reviewers it replaces)

**Retry token**:
One unit of a request's pooled, configurable budget (by default 2 per task), spent once for each lane started through the Strategist to rethink a blocking finding.
_Avoid_: repair (the old per-run cap), attempt, fix attempt (the lane's own budget)

**Problem**:
A task the factory stopped working on because the request's retry pool was empty or the same root cause came back a third time, written for the person in plain language; the Context creator raises it first in their next conversation.
_Avoid_: error, finding (which the factory still handles itself)

**Decided for you**:
The source of a decision the Context creator made because the person skipped or refused the question; it is recorded with its reason and listed in the SRS, and the person can change it later through a new Request.
_Avoid_: assumption, default (the catalogue value it usually comes from)

**Default catalogue**:
The versioned list of conservative choices for one project type (web blog, web app, desktop app) that the Context creator uses when it decides for the person.
_Avoid_: template, preset

**Readiness gate**:
One of the three checks before code is written: the spec gate (Context creator, before confirm), the project gate (DevOps, at bootstrap) and the task gate (Strategist, before a lane starts).
_Avoid_: prepare (the old single admission step it replaces)

**Role report**:
What one role writes each time it runs: fixed fields (pass rule result, findings, model, tokens, cost, wall time), then Did, Done, Not done and Next with its owner.
_Avoid_: log, summary

**Decision record**:
One choice with alternatives made by an agent, the Context creator or a person: the question, the options considered, the choice, the reason, how to change it, and an outcome filled in later from what happened.
_Avoid_: event (what a rule match or check produces), note

**Request report**:
The script-rendered account of one request at its release PR, in a plain view for the person and a detailed view for engineers.
_Avoid_: delivery report, manifest

**Factory scorecard**:
The rolling view of how the factory itself performs: per-role pass rates and escaped findings, cost and time per merged task, escalations by cause, and overturned decisions by kind.
_Avoid_: dashboard, metrics

**Merge queue**:
The single, script-run line in which lane candidates merge into `staging` one at a time, each rebased onto the current tip and rechecked on the merged tree inside the lock.
_Avoid_: integrate, merge gate

**Merge policy**:
The deterministic rules that decide whether a lane candidate merges into `staging` by itself or waits for a named person, such as a destructive migration waiting for the acceptor or an auth change waiting for an Operator.
_Avoid_: release gate (which guards `main`), review, approval rules

**Approval request**:
The wait a merge-policy match creates: the lane parks without holding a slot until its named approver approves the exact patch or sends it back with a reason.
_Avoid_: Needs your OK (choices made for the person, approved at the release), Problem, blocked

**Release PR**:
The one open pull request per project from `staging` to `main`, opened when the first request finishes and updated as later requests finish; a person merges it.
_Avoid_: delivery, release branch

**Release gate**:
The script-set check a release PR must pass before anyone can merge it: release checks green on the current `staging` tree, project CI green, every carried request signed off by its acceptor or held, and no open Sev-1 or Sev-2 bug from the bug bash.
_Avoid_: merge policy (which governs merges into `staging`), approval

**Held request**:
A request whose acceptor or an Operator chose to keep it out of the current release; its merges are reverted on `staging` and it lands in a later release PR when someone releases it.
_Avoid_: paused (a task stopped as a Problem), blocked, deferred

**Promotion**:
Deploying to production the exact artifact that already ran on `staging`, chosen by the tree hash of the merged release PR, instead of building it again; a `main` tree that never ran on `staging` is not deployed.
_Avoid_: release build, prod deploy

**Environment drift**:
A project CI run on a clean machine failing on a tree the factory's own checks already passed; it is a finding for the Strategist, never a fix attempt.
_Avoid_: flaky CI, CI failure

**Cutover**:
The single change that deletes the old run flow and everything only it used, made once the redesigned factory delivers the bakery proof scenario end to end and does not lose to the baseline factory.
_Avoid_: migration, switch-over

**Walking skeleton**:
The first build of the redesigned factory: one bakery request carried through every role end to end, with Strategist, Code review, Red team, Deslop and SRE as stubs that still write their role reports, and no UI check or `t12 ui`.
_Avoid_: MVP, prototype, thin slice

**Build plan**:
The ordered list of build issues that ends the target design: the walking skeleton, one deepening slice per stub or missing role, then the cutover.
_Avoid_: roadmap, backlog, milestones

**Project config**:
`.t12/config.json`: the facts about one project the factory works on (its type, paths, build, lint and test commands, UI check, delivery and SRE watch targets), written by DevOps at bootstrap and corrected by a person. Older projects keep it as `.t12/product.json`, which is still read. It is not the Profile (`.t12/project.json`, the rules every task shares).
_Avoid_: project profile, product profile, preferences

**Preference**:
A factory design choice a person may change for one project or for themselves, within the range the factory allows; each change is a versioned change with a decision record, and a request runs under the preferences it was confirmed with.
_Avoid_: setting, option, config

**Derived state**:
A value the factory sets from its own evidence (the Context creator's trust status, calibrated limits, scorecard results) that no person edits directly; it can only produce a proposal a person approves.
_Avoid_: preference, cache

**Fixed rule**:
A factory rule that no preference can change, such as script pass rules, the event hash chain, the cage, a person merging to `main`, and read-only mirrors.
_Avoid_: default, policy

**Cage**:
The factory-owned boundary every command of an agent session runs inside: it may write only its lane's worktree and private temp space, read only what the lane needs, and reach no network; the harness itself stays outside it.
_Avoid_: sandbox (the harness's own, which is not the boundary), container

**Bug severity**:
How badly a bug reported by a person hurts the project, in the Intern Evaluation Guide's words: Sev-1 blocks the main use or loses or corrupts data, Sev-2 breaks a major feature that has a workaround, Sev-3 is everything else; the Context creator proposes it and the reporter confirms it.
_Avoid_: severity alone (a finding's `blocking` / `should-fix` / `note`), priority

**Cause class**:
Why a bug a user found got through: a code defect, a QC miss, or a requirement gap (the SRS was silent or ambiguous); the Analyzer sets it from evidence as a decision record that a person can overturn.
_Avoid_: root cause (the hash that dedupes findings), bug type

**Escaped bug**:
A distinct bug first found by a user after a release rather than by the factory.
_Avoid_: incident (the task type SRE creates), regression

**Catch rate**:
Bugs the factory found divided by those plus escaped bugs, where a found bug is a distinct root-cause hash of a blocking finding raised after the Engineer's pass rule; mechanical fix-loop failures are not bugs.
_Avoid_: pass rate, detection rate

**Fingerprint**:
SRE's identity for one recurring failure on a deployed project, used to deduplicate alerts; several fingerprints can later turn out to share one root-cause hash.
_Avoid_: root-cause hash (the Analyzer's, which dedupes findings), error group, alert

**Screen**:
One named view of a project that UI check captures, identified by a screen id from the spec glossary, the scenario state that reaches it and a viewport.
_Avoid_: page (a route can show several screens), screenshot (one capture of a screen)

**Screen baseline**:
The capture of a screen from the current `staging` tip, rendered by the factory in the same render environment, that a lane's capture is compared against; nobody edits it, it only changes when `staging` changes.
_Avoid_: baseline factory (the one-session comparison), golden image, snapshot

**Blocking question**:
A requirement gap the factory hits after confirm, an Analyzer requirement-gap finding or an Engineer "plan can't be built" finding traced to the spec, counted once per root-cause hash per request even when the Strategist decides it without waiting.
_Avoid_: open question (asked before confirm), clarification

**Bug bash**:
The session at a release PR in which the acceptor and invited people run the generated UAT script on the `staging` deploy and then explore freely; every bug they report is an escaped bug.
_Avoid_: UAT (the script they follow), smoke test

**Operator**:
A person with every right on one factory host: all projects, teams, settings and the factory-wide views; Operators are equal, can make or demote others, and a host always has at least one.
_Avoid_: admin, owner, user

**Member**:
A person signed in to the factory who is not an Operator; they see only the projects whose team they belong to.
_Avoid_: user (the project's end users), client (the browser side), customer

**Team**:
The Members an Operator has given access to one project, each at one access level for the whole project.
_Avoid_: group, workspace

**Access level**:
What a Member may do on a team's project: a Viewer reads every request; an Editor also opens requests, writes in Conversations and reports bugs.
_Avoid_: role (one of the factory's 11), permission

**Acceptor**:
Whoever may take a request's binding actions (confirm, approve "Needs your OK", "change this", sign off the UAT, invite bug-bash testers). Not a granted role: on a team project, its owners, members and Operators, and a client only on requests they opened; on a request with no project, its opener (or an Operator when no person opened it).
_Avoid_: owner, approver

**Bug-bash tester**:
A person an acceptor invites by email to one request's bug bash; they see only its UAT script, the `staging` link and their own reports, are not Members, and lose access when the release PR merges.
_Avoid_: guest, tester alone, Member
