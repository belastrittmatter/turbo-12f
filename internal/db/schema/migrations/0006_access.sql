-- Access (internal/access): optimistic-concurrency head, normalized team workspaces, tester requests.

-- access_head is one row. Every writer that changes several identity rows at once bumps it with a compare-and-swap:
--   UPDATE access_head SET rev = CASE WHEN rev = $read THEN $read + 1 ELSE -1 END
-- A writer that read a stale revision sets -1, the CHECK fails and the whole transaction rolls back; the writer
-- re-reads and tries again. This replaces the flock on access/lock.
CREATE TABLE access_head (
    id  boolean PRIMARY KEY DEFAULT true CHECK (id),
    rev bigint NOT NULL CONSTRAINT access_head_rev_check CHECK (rev >= 0)
);
INSERT INTO access_head (id, rev) VALUES (true, 0);

-- testers.project held a request id.
ALTER TABLE testers RENAME COLUMN project TO request_id;

-- workspaces.name is the team slug; workspaces.doc holds {name, description, created, created_by}.
-- A team member with invited_at set was invited by invited_by and has not signed in yet.
CREATE TABLE workspace_members (
    slug       text NOT NULL REFERENCES workspaces (name) ON DELETE CASCADE ON UPDATE CASCADE,
    email      text NOT NULL,
    role       text NOT NULL CHECK (role IN ('owner', 'member', 'viewer')),
    invited_by text NOT NULL DEFAULT '',
    invited_at timestamptz,
    PRIMARY KEY (slug, email)
);
CREATE INDEX workspace_members_email_idx ON workspace_members (email);

-- A project belongs to at most one team.
CREATE TABLE workspace_projects (
    project text PRIMARY KEY,
    slug    text NOT NULL REFERENCES workspaces (name) ON DELETE CASCADE ON UPDATE CASCADE
);
CREATE INDEX workspace_projects_slug_idx ON workspace_projects (slug);
