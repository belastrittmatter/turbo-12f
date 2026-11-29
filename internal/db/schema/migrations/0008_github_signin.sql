-- Sign in with GitHub (internal/access, internal/ui): a person links their account to a numeric GitHub user id.
-- The id is the link; the login is only shown, because logins can be renamed. No GitHub token is stored.
ALTER TABLE users
    ADD COLUMN github_id        bigint,
    ADD COLUMN github_login     text NOT NULL DEFAULT '',
    ADD COLUMN github_linked_at timestamptz;
CREATE UNIQUE INDEX users_github_id_idx ON users (github_id) WHERE github_id IS NOT NULL;

-- One row per GitHub authorization in flight: state_hash is sha256 of the random `state` the browser carries, so
-- the callback finds the row only with the state that went out. A row is spent on first use or after 10 minutes.
-- intent is 'signin' or 'link'; email is the signed-in account a 'link' started from; verifier is the PKCE secret.
CREATE TABLE github_oauth_states (
    state_hash text PRIMARY KEY,
    intent     text NOT NULL CHECK (intent IN ('signin', 'link')),
    email      text NOT NULL DEFAULT '',
    verifier   text NOT NULL,
    expires_at timestamptz NOT NULL
);
CREATE INDEX github_oauth_states_expires_idx ON github_oauth_states (expires_at);
