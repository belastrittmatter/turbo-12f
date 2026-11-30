-- Per-user factory connections (internal/connections): each person's own GitHub, agy, omp and Claude credentials.
-- nonce and cipher are the AES-256-GCM seal of the credential, as internal/projectenv writes it; the master key is
-- T12_PROJECT_ENV_KEY and is never stored here. label is the only readable part (the GitHub login), never a secret.
CREATE TABLE user_connections (
    email      text NOT NULL REFERENCES users (email) ON DELETE CASCADE ON UPDATE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('github', 'agy', 'omp', 'claude')),
    nonce      text NOT NULL,
    cipher     text NOT NULL,
    label      text NOT NULL DEFAULT '',
    expires_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (email, kind)
);

-- A run's reference to the person it runs for. The cloud worker gets only this reference (a workflow input, no secret):
-- it hashes it, finds the person here and opens that person's connections from user_connections. ref_hash is the
-- sha256 of the random reference; a row is useless after expires_at and is swept when the next one is made.
CREATE TABLE run_credentials (
    ref_hash   text PRIMARY KEY,
    email      text NOT NULL REFERENCES users (email) ON DELETE CASCADE ON UPDATE CASCADE,
    request_id text NOT NULL DEFAULT '',
    expires_at timestamptz NOT NULL
);
CREATE INDEX run_credentials_expires_idx ON run_credentials (expires_at);
