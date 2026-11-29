-- The per-project board: issues in columns, synced both ways with GitHub issues.

CREATE TABLE board_issues (
    id               text PRIMARY KEY,
    project          text NOT NULL,
    number           int NOT NULL,
    title            text NOT NULL,
    body             text NOT NULL DEFAULT '',
    col              text NOT NULL DEFAULT 'backlog' CHECK (col IN ('backlog', 'implement', 'verify', 'done')),
    position         double precision NOT NULL DEFAULT 0,
    confidence       smallint NOT NULL DEFAULT 0 CHECK (confidence BETWEEN 0 AND 5),
    assignee         text NOT NULL DEFAULT '',
    labels           jsonb NOT NULL DEFAULT '[]',
    request_id       text NOT NULL DEFAULT '',
    pr_url           text NOT NULL DEFAULT '',
    created_by       text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    closed_at        timestamptz,
    -- GitHub link and the per-issue sync cursor
    gh_repository    text NOT NULL DEFAULT '',
    gh_number        int,
    gh_url           text NOT NULL DEFAULT '',
    gh_node_id       text NOT NULL DEFAULT '',
    gh_updated_at    timestamptz,
    gh_etag          text NOT NULL DEFAULT '',
    gh_synced_at     timestamptz,
    sync_error       text NOT NULL DEFAULT '',
    UNIQUE (project, number)
);
CREATE UNIQUE INDEX board_issues_gh_idx ON board_issues (gh_repository, gh_number) WHERE gh_number IS NOT NULL;
CREATE INDEX board_issues_col_idx ON board_issues (project, col, position);
CREATE INDEX board_issues_assignee_idx ON board_issues (project, assignee);

-- board_sync: the project-level cursor of the GitHub issue listener, and the next issue number.
CREATE TABLE board_sync (
    project        text PRIMARY KEY,
    next_number    int NOT NULL DEFAULT 1,
    cursor         text NOT NULL DEFAULT '',
    since          timestamptz,
    etag           text NOT NULL DEFAULT '',
    last_synced_at timestamptz,
    last_error     text NOT NULL DEFAULT ''
);
