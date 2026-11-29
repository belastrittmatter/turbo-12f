-- Accounts and access (internal/access State): users, one-time tokens, sessions, pending access requests,
-- team memberships, workspaces, testers.

CREATE TABLE users (
    email            text PRIMARY KEY,
    operator         boolean NOT NULL DEFAULT false,
    password_hash    text NOT NULL DEFAULT '',
    tailscale        text NOT NULL DEFAULT '',
    needs_onboarding boolean NOT NULL DEFAULT false,
    handle           text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_tailscale_idx ON users (tailscale) WHERE tailscale <> '';
CREATE UNIQUE INDEX users_handle_idx ON users (lower(handle)) WHERE handle <> '';

CREATE TABLE auth_tokens (
    token      text PRIMARY KEY,
    email      text NOT NULL DEFAULT '',
    purpose    text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX auth_tokens_expires_idx ON auth_tokens (expires_at);

CREATE TABLE sessions (
    id         text PRIMARY KEY,
    email      text NOT NULL REFERENCES users (email) ON DELETE CASCADE ON UPDATE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);
CREATE INDEX sessions_email_idx ON sessions (email);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

CREATE TABLE access_pending (
    email         text PRIMARY KEY,
    session       text NOT NULL,
    password_hash text NOT NULL DEFAULT '',
    tailscale     text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL,
    expires_at    timestamptz NOT NULL
);

CREATE TABLE team_members (
    team  text NOT NULL,
    email text NOT NULL,
    level text NOT NULL CHECK (level IN ('viewer', 'editor')),
    PRIMARY KEY (team, email)
);
CREATE INDEX team_members_email_idx ON team_members (email);

CREATE TABLE workspaces (
    name text PRIMARY KEY,
    doc  jsonb NOT NULL
);

CREATE TABLE testers (
    project text NOT NULL,
    email   text NOT NULL,
    PRIMARY KEY (project, email)
);
