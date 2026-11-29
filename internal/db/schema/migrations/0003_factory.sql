-- The factory's own records: projects, conversations (requests), runs and lanes, decisions, role reports,
-- approvals, project secrets and cloud jobs.

CREATE TABLE projects (
    name           text PRIMARY KEY,
    team           text NOT NULL DEFAULT '',
    repo_dir       text NOT NULL DEFAULT '',
    repository     text NOT NULL DEFAULT '',
    default_branch text NOT NULL DEFAULT '',
    staging_branch text NOT NULL DEFAULT '',
    connected_at   timestamptz NOT NULL DEFAULT now(),
    connected_by   text NOT NULL DEFAULT '',
    archived       boolean NOT NULL DEFAULT false,
    archived_at    timestamptz,
    archived_by    text NOT NULL DEFAULT ''
);

-- Cached copies of a project's .t12/project.json and .t12/preferences.json as read from GitHub.
CREATE TABLE project_snapshots (
    project      text PRIMARY KEY,
    config       jsonb,
    preferences  jsonb,
    staging_tree text NOT NULL DEFAULT '',
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- Encrypted project environment variables; nonce and cipher are as projectenv writes them. The master key is
-- never stored here: it comes from T12_PROJECT_ENV_KEY.
CREATE TABLE project_env_vars (
    project      text NOT NULL,
    name         text NOT NULL,
    environments jsonb NOT NULL DEFAULT '[]',
    nonce        text NOT NULL,
    cipher       text NOT NULL,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    updated_by   text NOT NULL DEFAULT '',
    PRIMARY KEY (project, name)
);

-- conversations: one row per request (conversation). Its events are in events (stream "request:<id>"),
-- its files in files (scope "request:<id>"), its intake/context state in documents (kind "context-state").
CREATE TABLE conversations (
    request_id    text PRIMARY KEY,
    project       text NOT NULL DEFAULT '',
    team          text NOT NULL DEFAULT '',
    created_by    text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    title         text NOT NULL DEFAULT '',
    pinned        boolean NOT NULL DEFAULT false,
    archived      boolean NOT NULL DEFAULT false,
    phase         text NOT NULL DEFAULT '',
    last_seq      bigint NOT NULL DEFAULT 0,
    last_event_at timestamptz,
    doc           jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX conversations_project_idx ON conversations (project, created_at DESC);

-- runs: the run record (internal/model Run, open-ended JSON) with a revision for compare-and-swap, replacing
-- runs/<id>.json and runs/<id>.lock. Its event chain is events stream "run:<id>".
CREATE TABLE runs (
    id         text PRIMARY KEY,
    version    int NOT NULL DEFAULT 0,
    phase      text NOT NULL DEFAULT '',
    project    text NOT NULL DEFAULT '',
    doc        jsonb NOT NULL,
    rev        bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- lanes: a lane record of a run or a request (owner is the run or request id).
CREATE TABLE lanes (
    owner      text NOT NULL,
    unit       text NOT NULL,
    doc        jsonb NOT NULL,
    rev        bigint NOT NULL DEFAULT 1,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (owner, unit)
);

-- decisions: write-once. scope is the request id, or '' for a decision outside any request.
CREATE TABLE decisions (
    scope      text NOT NULL DEFAULT '',
    id         text NOT NULL,
    lane       text NOT NULL DEFAULT '',
    kind       text NOT NULL DEFAULT '',
    question   text NOT NULL DEFAULT '',
    choice     text NOT NULL DEFAULT '',
    reason     text NOT NULL DEFAULT '',
    decided_by text NOT NULL DEFAULT '',
    observer   boolean NOT NULL DEFAULT false,
    decided_at timestamptz NOT NULL DEFAULT now(),
    doc        jsonb NOT NULL,
    PRIMARY KEY (scope, id)
);
CREATE INDEX decisions_when_idx ON decisions (decided_at DESC);

-- role_reports: write-once, one per role and step of a request.
CREATE TABLE role_reports (
    request_id text NOT NULL,
    name       text NOT NULL,
    role       text NOT NULL DEFAULT '',
    lane       text NOT NULL DEFAULT '',
    step       text NOT NULL DEFAULT '',
    verdict    text NOT NULL DEFAULT '',
    doc        jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (request_id, name)
);

-- approvals: a command that waits for a person, and the decision on it.
CREATE TABLE approvals (
    id         text PRIMARY KEY,
    request_id text NOT NULL DEFAULT '',
    lane       text NOT NULL DEFAULT '',
    role       text NOT NULL DEFAULT '',
    state      text NOT NULL DEFAULT 'asked',
    doc        jsonb NOT NULL,
    decision   jsonb,
    asked_at   timestamptz NOT NULL DEFAULT now(),
    decided_at timestamptz
);
CREATE INDEX approvals_open_idx ON approvals (asked_at) WHERE decided_at IS NULL;

-- cloud_jobs: workflow-backed jobs (replaces cloud/jobs/<key>.json and the GitHub-repo state store). doc is the
-- full JobRecord; the columns are what lists and filters read.
CREATE TABLE cloud_jobs (
    key        text PRIMARY KEY,
    request_id text NOT NULL DEFAULT '',
    project    text NOT NULL DEFAULT '',
    action     text NOT NULL DEFAULT '',
    status     text NOT NULL DEFAULT '',
    run_id     bigint NOT NULL DEFAULT 0,
    started_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now(),
    ended_at   timestamptz,
    doc        jsonb NOT NULL
);
CREATE INDEX cloud_jobs_project_idx ON cloud_jobs (project, updated_at DESC);
CREATE INDEX cloud_jobs_request_idx ON cloud_jobs (request_id);

CREATE TABLE cloud_tasks (
    path       text PRIMARY KEY,
    doc        jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
