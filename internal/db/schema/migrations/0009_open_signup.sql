-- Open sign-up (internal/access): anyone can create an account; asking for access happens only per team.

-- A person asks one team for access with a short check code the team's admins see in the app. At most one live
-- request per person and team; a new request replaces the code. The rows go with the team or the account.
CREATE TABLE team_access_requests (
    slug       text NOT NULL REFERENCES workspaces (name) ON DELETE CASCADE ON UPDATE CASCADE,
    email      text NOT NULL REFERENCES users (email) ON DELETE CASCADE ON UPDATE CASCADE,
    code       text NOT NULL,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    PRIMARY KEY (slug, email)
);
CREATE INDEX team_access_requests_email_idx ON team_access_requests (email);
CREATE INDEX team_access_requests_expires_idx ON team_access_requests (expires_at);

-- The client role: a person who pays and asks the team to deliver, next to the factory roles.
ALTER TABLE workspace_members DROP CONSTRAINT workspace_members_role_check;
ALTER TABLE workspace_members
    ADD CONSTRAINT workspace_members_role_check CHECK (role IN ('owner', 'member', 'viewer', 'client'));

-- An email sign-up proves the address before the account exists: the one-time 'verify' link carries the password
-- hash the person chose (empty when they chose none), and the account is created when the link is used.
ALTER TABLE auth_tokens ADD COLUMN payload text NOT NULL DEFAULT '';

-- Requests for access to the whole factory are gone: nobody waits for an Operator to sign up.
DROP TABLE access_pending;
