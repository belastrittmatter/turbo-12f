# Classic and team flow on the same request (2026-12-01)

The proof behind making `team` the default flow (ADR 0006). Both runs took the same first message and the same
answers (`input.md`), on agy `gemini-4-hydrogen` at medium thinking, on the production cloud.

| | Classic | Team |
|---|---|---|
| Conversation | `r-20261130-094841-0342` | `r-20261201-044831-b2ed` |
| Parts merged | 7 of 7 | 6 of 6 |
| Release checks (full E2E and build, every screen, red team) | pass | pass |
| Model fees | $16.64 | $8.21 |
| Tokens | 31.0 M | 15.5 M |
| Agent session time | 2 h 57 min | 2 h 15 min |
| Extra tries | 8 | 1 |
| Agent sessions (role reports) | 103 | 50 |
| Problems the checks caught while building | 15 | 1 |

## Files

| File | What |
|---|---|
| `metrics.json` | The numbers above, by role, machine-readable |
| `classic-report.md`, `team-report.md` | The release pull request body of each run: plain and detailed report, cost per role and per part |
| `input.md` | The first message and the answers given to the interview |
| `team-agent-spans.tsv` | Every agent session of the team run (`agent_spans`): role, part, tool calls and failures, tokens, cost, seconds, exit |
| `team-failed-tool-calls.txt` | The 150 failed tool calls of the team run, by kind |

The classic run's spans are in the database that hit its free-plan quota; it opens again in January, and its
`agent_spans` can then be added here with the same query:

```sql
SELECT started_at, role, coalesce(lane, ''), harness, model, tool_calls, tool_failures, tokens_in, tokens_out,
       tokens_cache_read, round(cost_usd, 4), extract(epoch FROM ended_at - started_at)::int, exit
FROM agent_spans WHERE conversation_id = $1 ORDER BY started_at;
```

## How to read it

- One run each: evidence, not proof. A later comparison adds a folder like this one, for the same request and model.
- Six factory bugs stopped the team run and a person restarted it each time; they are fixed and were not the flow's
  doing. Elapsed time is therefore not compared; agent session time is.
- The team catches fewer problems during the build because it runs fewer checks per part; the release checks are the
  same in both flows and passed in both.
- 150 of the team run's 809 tool calls failed: 129 reads of files that do not exist (guessed names) and 19 commands the
  account's sandbox policy refused. Every session now gets the worktree's file list in its first message.
