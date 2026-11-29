# Metrics

The factory records what each agent invocation cost, where it waited on people, and how sloppy its output was. The
rows live in Neon (`agent_spans`, `human_waits`, `sloppiness_samples`, migration `0005_metrics`) and are written by
`internal/metrics`. The conversation's event log stays the audit trail; these tables are derived from it and can be
rebuilt.

## How rows are written

- Writes are best effort. A bounded queue (512 rows) feeds two writer goroutines; a transient failure is retried three
  times, then the row is dropped and counted (`Recorder.Stats().Dropped`, one warning for the first drop and one for
  every hundredth). Recording never blocks a run and never fails one.
- Every row has a stable key, so a replay upserts: `span_id` = `s:<conversation>:<session id>`, `wait_id` =
  `w:<conversation>:<seq of the opening event>:<kind>`, `sample_key` = `<q|c|u>:<conversation>[:<lane>]:<metric>`.
- A process turns recording on with `metrics.StartFromEnv()` (or `metrics.SetDefault(metrics.New(client, ...))`) and
  flushes with the function it returns before it exits. Without that nothing is recorded, which is what tests get.
- Spans come from the `session` event of every role session (`record.Home.SessionDone`) and from the runner's worker
  step. Waits and the question and code samples are derived from a conversation's events and role reports each time
  an event that changes them is appended. UI samples are written by the UI check when it finishes a lane.

## Agent spans

One row per agent invocation: conversation, run, lane, role, mode (the step a role ran in, e.g. `fix-attempt`, or the
run's engineer mode), harness, model, start and end, tokens (input, output, cache read, cache write), cost, tool calls
and failures, exit status and error.

**Cost** is the harness's reported cost when it reports one. Otherwise it is priced from tokens with the table in force
on the day the session started (`internal/metrics/prices/<date>.json`, USD per million tokens, copied from FactoryBench's
`internal/pricing`; a published table is never edited, a new dated file is added). `attrs.cost_source` says which:
`reported`, `estimated:<table date>`, `partial` or `unpriced` (a model with no price costs 0 and is flagged, never
guessed). agy reports no cost, so its sessions are always estimated.

## Human waits

Time the factory spent waiting on a person: `question` (a question or batch asked, until the next answer or message),
`blocked` (a lane blocked until its answer), `plan-confirm` (the plan is written, until it is confirmed or a change is
requested) and `approval` (a command waiting for an approval decision). An open wait has no `answered_at`.

## Sloppiness metrics

A *limit* is where the monitor starts to flag a value. "Good" is the direction that is better. Per-conversation values
add up over lanes for counts and average for ratios and seconds; the trend lines average those per day.

### UI

| Metric | Definition | Unit | Good | Limit |
|---|---|---|---|---|
| `ui.axe_serious` | Elements axe-core reports with critical or serious impact on the screens a lane captured, summed over viewports. | count | lower | 0 |
| `ui.axe_violations` | Elements axe-core reports with any impact (the by-impact split is in the sample's dims). | count | lower | 5 |
| `ui.visual_diff_ratio` | Mean share of pixels that differ from the baseline on screens the plan did not say would change. | ratio | lower | 0.01 |
| `ui.unpredicted_shots` | Screenshots that differ from the baseline on a screen the plan did not name. | count | lower | 0 |
| `ui.design_violations` | Inline styles, hard-coded colours and Tailwind arbitrary values the change added to UI source (lines that define a design token are not counted). | count | lower | 3 |
| `ui.unstyled_screens` | Captured screens that render with no stylesheet. | count | lower | 0 |
| `ui.overflowing_screens` | Captured screens wider than the viewport. | count | lower | 0 |

Axe results are collected by the capture script only when the project has `axe-core` installed; a lane without them
records no axe samples, which is different from zero violations.

### Code

| Metric | Definition | Unit | Good | Limit |
|---|---|---|---|---|
| `code.mutation_score` | Share of mutants of the changed lines the tests kill, pooled over the latest QC run of each lane. | ratio | higher | 0.8 |
| `code.surviving_mutants` | Mutants of the changed lines no test caught. | count | lower | 3 |
| `code.lint_findings` | Times the lint step failed across the conversation's QC runs. | count | lower | 3 |
| `code.review_change_rounds` | Code reviews that asked for changes. | count | lower | 2 |
| `code.repair_loops` | Times a lane was sent back to an earlier step to be fixed (the split by kind is in the dims). | count | lower | 3 |
| `code.file_churn` | Share of the files the conversation touched that another conversation of the same project touched in the 7 days before. | ratio | lower | 0.3 |
| `code.escaped_defects` | Bugs people reported after the factory delivered. | count | lower | 0 |
| `code.files_touched` | Distinct files the conversation's lanes changed. Recorded for file churn and not drawn. | count | lower | - |

### Questions

| Metric | Definition | Unit | Good | Limit |
|---|---|---|---|---|
| `questions.asked` | Questions the factory asked the person, in all rounds and lanes. | count | lower | 8 |
| `questions.rounds` | Times the factory stopped to wait for an answer. | count | lower | 3 |
| `questions.custom_answer_rate` | Share of questions that offered options and were answered in the person's own words instead. | ratio | lower | 0.4 |
| `questions.default_rate` | Share of questions answered with the factory's own suggestion, with "Not sure", or decided by the factory ("Decide for me"). The interface does not tell tapping the suggestion from "Not sure", so both count. | ratio | lower | 0.5 |
| `questions.reasked_topics` | Topics (a must-have, or the same question text) asked in more than one round. | count | lower | 0 |
| `questions.plan_change_rate` | Plan changes requested divided by plans shown. | ratio | lower | 0.5 |
| `questions.time_to_confirm` | Seconds from the person's first message to confirming the plan; the seconds spent waiting on the person are in the dims. | seconds | lower | 7200 |

## Endpoints

- `GET /api/c/{id}/timeline` is the conversation's spans and waits for the Gantt chart.
- `GET /api/p/{project}/metrics?range=7d|30d|90d` is totals, grouping by role, harness, model and mode, time per phase
  and the sloppiness trends of the project.
- `GET /api/metrics/sloppiness?scope=ui|code|questions&project=&range=` is the trend lines and the worst conversations;
  without `project` it covers the whole factory and is for operators.
