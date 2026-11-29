-- Metrics: what the factory spent and where it waited (agent_spans, human_waits) and how sloppy its output
-- was (sloppiness_samples). Every row has a caller-chosen stable key, so recording is an idempotent upsert.

-- agent_spans: one agent invocation. ended_at is null while it runs.
CREATE TABLE agent_spans (
    span_id            text PRIMARY KEY,
    conversation_id    text NOT NULL DEFAULT '',
    project            text NOT NULL DEFAULT '',
    run_id             text NOT NULL DEFAULT '',
    lane               text NOT NULL DEFAULT '',
    role               text NOT NULL DEFAULT '',
    mode               text NOT NULL DEFAULT '',
    harness            text NOT NULL DEFAULT '',
    model              text NOT NULL DEFAULT '',
    started_at         timestamptz NOT NULL,
    ended_at           timestamptz,
    tokens_in          bigint NOT NULL DEFAULT 0,
    tokens_out         bigint NOT NULL DEFAULT 0,
    tokens_cache_read  bigint NOT NULL DEFAULT 0,
    tokens_cache_write bigint NOT NULL DEFAULT 0,
    cost_usd           numeric(14, 6) NOT NULL DEFAULT 0,
    tool_calls         int NOT NULL DEFAULT 0,
    tool_failures      int NOT NULL DEFAULT 0,
    exit               text NOT NULL DEFAULT '',
    error              text NOT NULL DEFAULT '',
    attrs              jsonb NOT NULL DEFAULT '{}',
    CHECK (ended_at IS NULL OR ended_at >= started_at)
);
CREATE INDEX agent_spans_conversation_idx ON agent_spans (conversation_id, started_at);
CREATE INDEX agent_spans_run_idx ON agent_spans (run_id, lane, started_at);
CREATE INDEX agent_spans_project_idx ON agent_spans (project, started_at);

-- human_waits: time the factory spent waiting on a person (an answer, an approval, a review).
CREATE TABLE human_waits (
    wait_id         text PRIMARY KEY,
    conversation_id text NOT NULL DEFAULT '',
    project         text NOT NULL DEFAULT '',
    run_id          text NOT NULL DEFAULT '',
    lane            text NOT NULL DEFAULT '',
    kind            text NOT NULL DEFAULT '',
    waiting_on      text NOT NULL DEFAULT '',
    asked_at        timestamptz NOT NULL,
    answered_at     timestamptz,
    attrs           jsonb NOT NULL DEFAULT '{}',
    CHECK (answered_at IS NULL OR answered_at >= asked_at)
);
CREATE INDEX human_waits_conversation_idx ON human_waits (conversation_id, asked_at);
CREATE INDEX human_waits_project_idx ON human_waits (project, asked_at);

-- sloppiness_samples: one measurement of UI, code or question quality.
CREATE TABLE sloppiness_samples (
    id              bigserial PRIMARY KEY,
    sample_key      text UNIQUE,
    scope           text NOT NULL CHECK (scope IN ('ui', 'code', 'questions')),
    metric          text NOT NULL,
    value           double precision NOT NULL,
    unit            text NOT NULL DEFAULT '',
    project         text NOT NULL DEFAULT '',
    conversation_id text NOT NULL DEFAULT '',
    run_id          text NOT NULL DEFAULT '',
    observed_at     timestamptz NOT NULL DEFAULT now(),
    source          text NOT NULL DEFAULT '',
    dims            jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX sloppiness_metric_idx ON sloppiness_samples (scope, metric, observed_at);
CREATE INDEX sloppiness_project_idx ON sloppiness_samples (project, observed_at);
